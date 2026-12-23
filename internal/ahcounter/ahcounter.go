// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package ahcounter counts the ampere-hours in a battery that has no BMS
// link, from the battery current the inverters report, against a configured
// capacity. A device that ends a charge in the float stage resets the count
// to full. The count survives a restart; after an unclean stop, a long gap
// in the readings, or a start without a saved count, it is approximate until
// the next full charge.
package ahcounter

import (
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	// MaxGap is the longest time between two current readings that is
	// counted; a longer gap leaves the charge it held uncounted and makes
	// the count approximate.
	MaxGap = 2 * time.Minute
	// saveEvery is how often the count is written while it runs.
	saveEvery = time.Minute
)

// State is the persisted count.
type State struct {
	Version int `yaml:"version"`
	// Ah is the charge in the battery.
	Ah float64 `yaml:"ah"`
	// CapacityAh is the capacity the count was made against.
	CapacityAh float64 `yaml:"capacity_ah"`
	// Approximate is set until the next full charge after an unclean stop,
	// a gap or a start from the inverter's state of charge.
	Approximate bool `yaml:"approximate"`
	// Clean is set by an orderly stop and cleared while the counter runs.
	Clean bool `yaml:"clean"`
	// UpdatedAt is when the last current reading was taken, and Current
	// that reading, which holds until the next one.
	UpdatedAt time.Time `yaml:"updated_at"`
	Current   float64   `yaml:"current"`
	// FullAt is when a device last reported a full battery.
	FullAt time.Time `yaml:"full_at,omitempty"`
}

// Reading is what the counter takes at each step.
type Reading struct {
	// Current is the battery current, positive while discharging, and
	// CurrentAt when it was read; zero when there is none.
	Current   float64
	CurrentAt time.Time
	// SOC is the inverters' state of charge, for a start without a count.
	SOC    float64
	HasSOC bool
	// Full is set while a device reports a finished charge.
	Full bool
}

// Status is the count as the system view shows it.
type Status struct {
	Ah, CapacityAh, SOC float64
	Approximate         bool
	UpdatedAt           time.Time
}

// Counter is the ampere-hour count of one battery.
type Counter struct {
	mu        sync.Mutex
	path      string
	state     State
	started   bool
	wasFull   bool
	savedAt   time.Time
	lastError string
}

// Path returns the counter's file next to a configuration file.
func Path(configPath string) string {
	return configPath + ".battery-counter.yaml"
}

// Open loads the count saved at path, if any. A count that was not stopped
// cleanly is approximate.
func Open(path string) (*Counter, error) {
	c := &Counter{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read battery counter: %w", err)
	}
	if err := yaml.Unmarshal(data, &c.state); err != nil {
		return nil, fmt.Errorf("parse battery counter %s: %w", path, err)
	}
	if c.state.Version != 1 {
		return nil, fmt.Errorf("battery counter %s: unsupported version %d", path, c.state.Version)
	}
	if !c.state.Clean {
		c.state.Approximate = true
	}
	c.started = c.state.CapacityAh > 0
	return c, nil
}

// Saved returns the count as it was loaded or last stepped, against the
// capacity, so that a restart shows it before the first reading; false
// without a count.
func (c *Counter) Saved(capacityAh float64) (Status, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.started || capacityAh <= 0 {
		return Status{}, false
	}
	s := c.state
	soc := math.Min(math.Max(s.Ah/s.CapacityAh, 0), 1)
	return Status{
		Ah: soc * capacityAh, CapacityAh: capacityAh, SOC: soc * 100,
		Approximate: s.Approximate || s.CapacityAh != capacityAh, UpdatedAt: s.UpdatedAt,
	}, true
}

// Step moves the count by one reading against the capacity, and saves it
// now and then. It returns the status once the count has started.
func (c *Counter) Step(now time.Time, capacityAh float64, r Reading) (Status, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if capacityAh <= 0 {
		return Status{}, false
	}
	s := &c.state

	if c.started && s.CapacityAh != capacityAh {
		// A new capacity keeps the state of charge.
		s.Ah = s.Ah / s.CapacityAh * capacityAh
		s.CapacityAh = capacityAh
		s.Approximate = true
	}
	if !c.started {
		if !r.HasSOC && !r.Full {
			return Status{}, false
		}
		*s = State{Version: 1, CapacityAh: capacityAh, Approximate: true, UpdatedAt: r.CurrentAt, Current: r.Current}
		s.Ah = capacityAh * math.Min(math.Max(r.SOC, 0), 100) / 100
		c.started = true
	}

	if !r.CurrentAt.IsZero() && r.CurrentAt.After(s.UpdatedAt) {
		gap := r.CurrentAt.Sub(s.UpdatedAt)
		if s.UpdatedAt.IsZero() || gap > MaxGap {
			if !s.UpdatedAt.IsZero() {
				s.Approximate = true
			}
		} else {
			// The last current held until this reading.
			s.Ah -= s.Current * gap.Hours()
		}
		s.UpdatedAt = r.CurrentAt
		s.Current = r.Current
	}
	// The float stage holds the battery full, so the count stays at full
	// while a device reports it.
	if r.Full {
		if !c.wasFull {
			log.Printf("battery counter: a device reports a full battery, count reset to %.0f Ah", capacityAh)
		}
		s.Ah = capacityAh
		s.Approximate = false
		s.FullAt = now
	}
	c.wasFull = r.Full
	s.Ah = math.Min(math.Max(s.Ah, 0), capacityAh)
	s.Clean = false

	if now.Sub(c.savedAt) >= saveEvery {
		c.saveLocked(now)
	}
	return Status{
		Ah: s.Ah, CapacityAh: capacityAh, SOC: s.Ah / capacityAh * 100,
		Approximate: s.Approximate, UpdatedAt: s.UpdatedAt,
	}, true
}

// Close saves the count as cleanly stopped.
func (c *Counter) Close(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.started {
		return
	}
	c.state.Clean = true
	c.saveLocked(now)
}

func (c *Counter) saveLocked(now time.Time) {
	c.savedAt = now
	err := c.writeLocked()
	if err == nil {
		c.lastError = ""
		return
	}
	if err.Error() != c.lastError {
		c.lastError = err.Error()
		// The count goes on in memory; the next save tries again.
		log.Printf("battery counter: %v", err)
	}
}

func (c *Counter) writeLocked() error {
	data, err := yaml.Marshal(&c.state)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}
