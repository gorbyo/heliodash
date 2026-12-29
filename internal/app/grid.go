// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// Whether the grid is there is read from the inverters' grid input voltage:
// the power from the grid says nothing, as an inverter running on battery
// first takes none while the grid is there.
const (
	// gridOnVolts and above on any inverter means the grid is there;
	// gridOffVolts and below on all of them means it is gone. In between
	// the last state stays.
	gridOnVolts  = 170
	gridOffVolts = 100
	// gridSettle is how long a new state must hold before it counts, so a
	// dip or a missed read does not make an outage.
	gridSettle = 20 * time.Second
	// gridStaleAfter is how old a voltage may be and still count.
	gridStaleAfter = 2 * time.Minute
)

// The states of the grid.
const (
	gridOn      = "on"
	gridOff     = "off"
	gridUnknown = "unknown"
)

func gridStatePath(configPath string) string {
	return configPath + ".grid.yaml"
}

// gridSaved is the last change of the grid, kept across restarts.
type gridSaved struct {
	State string    `yaml:"state"`
	Since time.Time `yaml:"since"`
	// Seen says that the grid was there once.
	Seen bool `yaml:"seen,omitempty"`
}

// gridPresence follows whether the grid is there and since when. The file
// is written on a change only.
type gridPresence struct {
	path string

	mu sync.Mutex
	// state is gridOn or gridOff once seen, and since when it holds; since
	// is zero when the change was not seen, as across a restart.
	state string
	since time.Time
	// approx says that the change to state was not seen as it came.
	approx bool
	// fresh is false while no inverter's voltage is current.
	fresh bool
	// candidate is a new state seen since candidateAt, not yet settled.
	candidate   string
	candidateAt time.Time
	// seen says that the grid was there once. Until then its absence is no
	// outage: an inverter without a grid connection never reads one.
	seen bool
	// saved is what the file holds.
	saved gridSaved
	// lookup finds when a state began from the history, for a state whose
	// change was not seen; nil without a history.
	lookup func(state string, now time.Time) (time.Time, bool)
	// inHistory looks through all of the history for the grid, for a file
	// that does not tell whether it was seen; nil without a history.
	inHistory func(now time.Time) bool
}

func openGridPresence(path string) *gridPresence {
	g := &gridPresence{path: path}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := yaml.Unmarshal(data, &g.saved); err != nil {
			log.Printf("grid: ignoring %s: %v", path, err)
			g.saved = gridSaved{}
		}
	case !errors.Is(err, os.ErrNotExist):
		log.Printf("grid: %v", err)
	}
	// Files from before Seen: a known change to off came from on.
	g.seen = g.saved.Seen || g.saved.State == gridOn || !g.saved.Since.IsZero()
	return g
}

// gridReading is what the inverters show now: gridOn, gridOff, "" between
// the thresholds, or gridUnknown without a current voltage.
func gridReading(now time.Time, devices [][]registers.DecodedValue) string {
	seen, on := false, false
	for _, telemetry := range devices {
		for _, value := range telemetry {
			if !isGridVoltage(value.Canonical) || now.Sub(value.UpdatedAt) > gridStaleAfter {
				continue
			}
			volts, ok := value.Float()
			if !ok || math.IsNaN(volts) {
				continue
			}
			seen = true
			switch {
			case volts >= gridOnVolts:
				on = true
			case volts > gridOffVolts:
				// Between the thresholds: not a sign either way.
				return ""
			}
		}
	}
	switch {
	case !seen:
		return gridUnknown
	case on:
		return gridOn
	default:
		return gridOff
	}
}

func isGridVoltage(metric string) bool {
	if metric == metrics.GridVoltage {
		return true
	}
	for phase := 1; phase <= 3; phase++ {
		if metric == metrics.Phase(metrics.GridVoltage, phase) {
			return true
		}
	}
	return false
}

// observe takes a reading at now.
func (g *gridPresence) observe(now time.Time, reading string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fresh = reading != gridUnknown
	if reading == gridUnknown || reading == "" {
		g.candidate = ""
		return
	}
	g.seen = g.seen || reading == gridOn
	if g.state == "" {
		// The first reading: the saved change still holds if it is the
		// same state, else the change was not seen.
		g.state = reading
		if g.saved.State == reading {
			g.since = g.saved.Since
		}
		g.approx = g.since.IsZero()
		if g.since.IsZero() && g.lookup != nil {
			// As after a restart within an outage: the history has the
			// minutes of the voltage before.
			if since, ok := g.lookup(reading, now); ok {
				g.since = since
			}
		}
		if !g.seen && g.inHistory != nil {
			g.seen = g.inHistory(now)
		}
		if saved := (gridSaved{State: reading, Since: g.since, Seen: g.seen}); g.saved.State != reading || !g.saved.Since.Equal(g.since) || g.saved.Seen != g.seen {
			g.saveLocked(saved)
		}
		if g.seen {
			log.Printf("grid: %s", reading)
		} else {
			log.Print("grid: no voltage, and none seen so far: not taken for an outage")
		}
		return
	}
	if reading == g.state {
		g.candidate = ""
		return
	}
	if g.candidate != reading {
		g.candidate, g.candidateAt = reading, now
		return
	}
	if now.Sub(g.candidateAt) < gridSettle {
		return
	}
	g.state, g.since, g.approx, g.candidate = reading, g.candidateAt, false, ""
	g.saveLocked(gridSaved{State: g.state, Since: g.since, Seen: g.seen})
	log.Printf("grid: %s since %s", g.state, g.since.Format(time.TimeOnly))
}

func (g *gridPresence) saveLocked(saved gridSaved) {
	g.saved = saved
	data, err := yaml.Marshal(&saved)
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(g.path), 0o755); err == nil {
			err = os.WriteFile(g.path, data, 0o600)
		}
	}
	if err != nil {
		log.Printf("grid: save %s: %v", g.path, err)
	}
}

// status returns the state and since when it holds, zero when not known. A
// grid that was never there is unknown, not off.
func (g *gridPresence) status() (string, time.Time) {
	if g == nil {
		return gridUnknown, time.Time{}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state == "" || !g.fresh || !g.seen {
		return gridUnknown, time.Time{}
	}
	return g.state, g.since
}

// neverSeen reports whether the inverters read no grid now nor did before.
func (g *gridPresence) neverSeen() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.state == gridOff && g.fresh && !g.seen
}

// change returns what status does, and whether the time is approximate: the
// change came while HelioDash was off.
func (g *gridPresence) change() (state string, since time.Time, approx bool) {
	state, since = g.status()
	g.mu.Lock()
	defer g.mu.Unlock()
	return state, since, g.approx
}

// gridLookback is how far back the history is searched for the start of
// the present state.
const gridLookback = 48 * time.Hour

// gridSinceFromHistory returns when the grid took state, from the minute
// averages of the devices' grid voltage: the minute after the last one in
// the other state. ok is false when the history does not reach that far.
func gridSinceFromHistory(minutes map[int64]float64, state string) (time.Time, bool) {
	var last int64
	found := false
	for t, volts := range minutes {
		other := (state == gridOff && volts >= gridOnVolts) || (state == gridOn && volts <= gridOffVolts)
		if other && (!found || t > last) {
			last, found = t, true
		}
	}
	if !found {
		return time.Time{}, false
	}
	return time.Unix(last+60, 0), true
}

// gridHistoryLookup finds when the grid took a state from the history.
func (a *App) gridHistoryLookup(state string, now time.Time) (time.Time, bool) {
	if a.history == nil {
		return time.Time{}, false
	}
	sources, names := gridVoltageSeries(a.GetConfig())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	minutes, err := a.history.MinuteMax(ctx, sources, names, now.Add(-gridLookback), now)
	if err != nil {
		log.Printf("grid: read the history: %v", err)
		return time.Time{}, false
	}
	return gridSinceFromHistory(minutes, state)
}

// gridInHistory reports whether any device read the grid within the minutes
// the history keeps. A history that cannot be read counts as one that did, so
// that an outage is not passed over.
func (a *App) gridInHistory(now time.Time) bool {
	if a.history == nil {
		return false
	}
	cfg := a.GetConfig()
	sources, names := gridVoltageSeries(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	minutes, err := a.history.MinuteMax(ctx, sources, names, now.Add(-cfg.History.MinuteRetention()), now)
	if err != nil {
		log.Printf("grid: read the history: %v", err)
		return true
	}
	for _, volts := range minutes {
		if volts >= gridOnVolts {
			return true
		}
	}
	return false
}

// gridVoltageSeries are the sources and metrics of the history that hold a
// grid voltage.
func gridVoltageSeries(cfg config.Config) (sources, names []string) {
	for _, dev := range cfg.StationDevices() {
		sources = append(sources, dev.ID)
	}
	names = []string{metrics.GridVoltage}
	for phase := 1; phase <= 3; phase++ {
		names = append(names, metrics.Phase(metrics.GridVoltage, phase))
	}
	return sources, names
}

// observeGrid reads the grid voltage of every device.
func (a *App) observeGrid(now time.Time, cfg config.Config) {
	if a.grid == nil {
		return
	}
	devices := make([][]registers.DecodedValue, 0, len(cfg.Devices))
	for _, dev := range cfg.StationDevices() {
		if snapshot, ok := a.DeviceSnapshot(dev.ID); ok {
			devices = append(devices, snapshot.Telemetry)
		}
	}
	a.grid.observe(now, gridReading(now, devices))
}

// gridValues are the system metrics of the grid: whether it is there and
// since when, none until a voltage was read.
func (a *App) gridValues(now time.Time) []registers.DecodedValue {
	state, since := a.grid.status()
	if state == gridUnknown {
		return nil
	}
	value := func(metric, name, v string) registers.DecodedValue {
		return registers.DecodedValue{
			ID: metric, Canonical: metric, Name: name,
			Group: registers.GroupFast, Component: "sensor", Synthetic: true,
			Value: v, Rendered: v, UpdatedAt: now,
		}
	}
	out := []registers.DecodedValue{value(metrics.GridAvailable, "Grid available", state)}
	if !since.IsZero() {
		out = append(out, value(metrics.GridChanged, "Grid changed", since.Format(time.RFC3339)))
	}
	return out
}
