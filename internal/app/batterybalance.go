// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"math"
	"regexp"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/batterybalance"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/state"
)

// balanceMinStale is the least age at which a battery's values count as gone:
// a Bluetooth link loses a read now and then.
const balanceMinStale = 5 * time.Minute

// batteryBalances follows how evenly the batteries of each group work. The
// zero value is ready.
type batteryBalances struct {
	mu     sync.Mutex
	since  time.Time // when it began, as nothing has answered then
	last   time.Time
	groups map[string]*batterybalance.Group
}

// balanceStaleAfter is the age at which a battery's values count as gone.
func balanceStaleAfter(cfg config.Config) time.Duration {
	return max(3*cfg.Polling.SlowInterval.Duration, 3*cfg.Polling.FastInterval.Duration, balanceMinStale)
}

// observeBalance samples the groups whose batteries are read on their own,
// once a minute.
func (a *App) observeBalance(now time.Time, cfg config.Config) {
	b := &a.balances
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.since.IsZero() {
		b.since = now
	}
	if now.Sub(b.last) < batterybalance.SampleInterval {
		return
	}
	b.last = now

	staleAfter := balanceStaleAfter(cfg)
	groups := map[string][]batterybalance.Reading{}
	for _, dev := range cfg.Devices {
		if reading, ok := a.firstBatteryReading(now, cfg, dev.ID, staleAfter); ok {
			groups[dev.ID] = append(groups[dev.ID], reading)
		}
	}
	for _, dev := range cfg.Devices {
		if dev.PartOf == "" {
			continue
		}
		snapshot, _ := a.DeviceSnapshot(dev.ID)
		groups[dev.PartOf] = append(groups[dev.PartOf], balanceReading(now, dev.ID, snapshot, staleAfter))
	}

	kept := map[string]*batterybalance.Group{}
	for id, readings := range groups {
		if len(readings) < 2 {
			continue
		}
		group := b.groups[id]
		if group == nil {
			group = &batterybalance.Group{}
		}
		kept[id] = group
		// After a start the batteries get their time to answer first.
		if now.Sub(b.since) < staleAfter && !allAnswer(readings) {
			continue
		}
		group.Observe(now, readings)
	}
	b.groups = kept
}

func allAnswer(readings []batterybalance.Reading) bool {
	for _, r := range readings {
		if !r.Answers {
			return false
		}
	}
	return true
}

// balanceReading takes the values of a battery that are not older than
// staleAfter. It answers while its charge or its current is among them.
func balanceReading(now time.Time, id string, snapshot state.Snapshot, staleAfter time.Duration) batterybalance.Reading {
	read := func(metric string) float64 {
		value, ok := snapshot.Canonical(metric)
		if !ok || now.Sub(value.UpdatedAt) > staleAfter {
			return math.NaN()
		}
		number, ok := value.Float()
		if !ok {
			return math.NaN()
		}
		return number
	}
	reading := batterybalance.Reading{
		ID:          id,
		SOC:         read(metrics.BatterySOC),
		Current:     read(metrics.BatteryCurrent),
		CapacityAh:  read(metrics.BatteryFullCapacity),
		CellMin:     read(metrics.BatteryCellVoltageMin),
		CellMax:     read(metrics.BatteryCellVoltageMax),
		Temperature: read(metrics.BatteryTemperature),
	}
	if math.IsNaN(reading.CellMin) || math.IsNaN(reading.CellMax) {
		reading.CellMin, reading.CellMax = cellRange(now, snapshot, staleAfter)
	}
	reading.Answers = !math.IsNaN(reading.SOC) || !math.IsNaN(reading.Current)
	return reading
}

var cellVoltagePoint = regexp.MustCompile(`^cell_\d+_voltage$`)

// cellRange returns the lowest and the highest of the cells' voltages, for a
// BMS that does not name them itself; NaN without any.
func cellRange(now time.Time, snapshot state.Snapshot, staleAfter time.Duration) (low, high float64) {
	low, high = math.NaN(), math.NaN()
	for _, value := range snapshot.Telemetry {
		volts, ok := value.Float()
		// A cell that is not there reads 0.
		if !ok || volts <= 0 || !cellVoltagePoint.MatchString(value.ID) || now.Sub(value.UpdatedAt) > staleAfter {
			continue
		}
		if math.IsNaN(low) || volts < low {
			low = volts
		}
		if math.IsNaN(high) || volts > high {
			high = volts
		}
	}
	return low, high
}

// BatteryBalance returns how evenly the batteries of a group work, or false
// for a device that is no group or has fewer than two batteries added.
func (a *App) BatteryBalance(groupID string) (batterybalance.Verdict, bool) {
	b := &a.balances
	b.mu.Lock()
	defer b.mu.Unlock()
	group := b.groups[groupID]
	if group == nil {
		return batterybalance.Verdict{}, false
	}
	return group.Verdict(time.Now()), true
}
