// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

func gridVolts(metric string, v float64, at time.Time) registers.DecodedValue {
	return registers.DecodedValue{ID: metric, Canonical: metric, Value: v, UpdatedAt: at}
}

func TestGridReading(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	l1, l2 := metrics.Phase(metrics.GridVoltage, 1), metrics.Phase(metrics.GridVoltage, 2)
	for _, tc := range []struct {
		name    string
		devices [][]registers.DecodedValue
		want    string
	}{
		{"no inverter", nil, gridUnknown},
		{"stale", [][]registers.DecodedValue{{gridVolts(metrics.GridVoltage, 230, now.Add(-time.Hour))}}, gridUnknown},
		{"there", [][]registers.DecodedValue{{gridVolts(metrics.GridVoltage, 216, now)}}, gridOn},
		{"gone", [][]registers.DecodedValue{{gridVolts(metrics.GridVoltage, 0, now)}, {gridVolts(metrics.GridVoltage, 3, now)}}, gridOff},
		{"one inverter sees it", [][]registers.DecodedValue{{gridVolts(metrics.GridVoltage, 0, now)}, {gridVolts(metrics.GridVoltage, 228, now)}}, gridOn},
		{"between", [][]registers.DecodedValue{{gridVolts(metrics.GridVoltage, 140, now)}}, ""},
		{"three phases", [][]registers.DecodedValue{{gridVolts(l1, 0, now), gridVolts(l2, 231, now)}}, gridOn},
	} {
		if got := gridReading(now, tc.devices); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestGridPresence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml.grid.yaml")
	t0 := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	g := openGridPresence(path)
	if state, _ := g.status(); state != gridUnknown {
		t.Fatalf("before a reading: %s", state)
	}
	g.observe(t0, gridOn)
	if state, since := g.status(); state != gridOn || !since.IsZero() {
		t.Fatalf("first reading: %s since %v", state, since)
	}

	// A dip shorter than gridSettle is not an outage.
	g.observe(t0.Add(10*time.Second), gridOff)
	g.observe(t0.Add(20*time.Second), gridOn)
	g.observe(t0.Add(40*time.Second), gridOn)
	if state, _ := g.status(); state != gridOn {
		t.Fatalf("after a dip: %s", state)
	}

	// An outage counts from when it was first seen.
	off := t0.Add(time.Minute)
	g.observe(off, gridOff)
	g.observe(off.Add(10*time.Second), gridOff)
	g.observe(off.Add(20*time.Second), gridOff)
	if state, since := g.status(); state != gridOff || !since.Equal(off) {
		t.Fatalf("outage: %s since %v", state, since)
	}

	// Without a current voltage the state is unknown, and comes back with
	// its time.
	g.observe(off.Add(time.Minute), gridUnknown)
	if state, _ := g.status(); state != gridUnknown {
		t.Fatalf("without a voltage: %s", state)
	}
	g.observe(off.Add(2*time.Minute), gridOff)
	if state, since := g.status(); state != gridOff || !since.Equal(off) {
		t.Fatalf("voltage back: %s since %v", state, since)
	}

	// A restart keeps the time of the change while the state holds.
	again := openGridPresence(path)
	again.observe(off.Add(time.Hour), gridOff)
	if state, since := again.status(); state != gridOff || !since.Equal(off) {
		t.Fatalf("after a restart: %s since %v", state, since)
	}
	// The grid came back while HelioDash was off: the time is not known.
	back := openGridPresence(path)
	back.observe(off.Add(2*time.Hour), gridOn)
	if state, since := back.status(); state != gridOn || !since.IsZero() {
		t.Fatalf("changed while off: %s since %v", state, since)
	}
}

func TestGridSinceFromHistory(t *testing.T) {
	t0 := time.Date(2026, 12, 21, 16, 0, 0, 0, time.UTC).Unix()
	// The grid went at 16:05: 230 V until 16:04, a mixed minute, then 0.
	minutes := map[int64]float64{t0: 230, t0 + 240: 228, t0 + 300: 120, t0 + 360: 0, t0 + 420: 0}
	if since, ok := gridSinceFromHistory(minutes, gridOff); !ok || since.Unix() != t0+300 {
		t.Fatalf("off since %v, %v", since, ok)
	}
	if since, ok := gridSinceFromHistory(minutes, gridOn); !ok || since.Unix() != t0+480 {
		t.Fatalf("on since %v, %v", since, ok)
	}
	if _, ok := gridSinceFromHistory(map[int64]float64{t0: 0}, gridOff); ok {
		t.Fatal("an outage older than the history has a start")
	}
}

func TestGridPresenceLooksUpTheHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml.grid.yaml")
	gone := time.Date(2026, 12, 21, 16, 5, 0, 0, time.UTC)
	g := openGridPresence(path)
	g.lookup = func(state string, now time.Time) (time.Time, bool) {
		return gone, state == gridOff
	}
	g.inHistory = func(time.Time) bool { return true }
	g.observe(gone.Add(20*time.Minute), gridOff)
	if state, since := g.status(); state != gridOff || !since.Equal(gone) {
		t.Fatalf("after a restart within an outage: %s since %v", state, since)
	}
	// The time found is kept for the next restart.
	again := openGridPresence(path)
	again.observe(gone.Add(time.Hour), gridOff)
	if _, since := again.status(); !since.Equal(gone) {
		t.Fatalf("the found time was not saved: %v", since)
	}
}

// TestGridNeverSeen: an inverter that is not connected to the grid has no
// outage, until something reads the grid once.
func TestGridNeverSeen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml.grid.yaml")
	t0 := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	observe := func(g *gridPresence, at time.Time, reading string) string {
		for i := range 4 {
			g.observe(at.Add(time.Duration(i)*10*time.Second), reading)
		}
		state, _ := g.status()
		return state
	}
	g := openGridPresence(path)
	if state := observe(g, t0, gridOff); state != gridUnknown || !g.neverSeen() {
		t.Fatalf("without a grid ever: %s", state)
	}
	again := openGridPresence(path)
	if state := observe(again, t0.Add(time.Hour), gridOff); state != gridUnknown {
		t.Fatalf("after a restart: %s", state)
	}
	if state := observe(again, t0.Add(2*time.Hour), gridOn); state != gridOn {
		t.Fatalf("with a grid: %s", state)
	}
	if state := observe(again, t0.Add(3*time.Hour), gridOff); state != gridOff {
		t.Fatalf("then an outage: %s", state)
	}
	if state := observe(openGridPresence(path), t0.Add(4*time.Hour), gridOff); state != gridOff {
		t.Fatalf("a restart within it: %s", state)
	}
}

// TestGridFileFromBefore: a file that does not tell whether the grid was seen
// must not hide an outage of a station that has one.
func TestGridFileFromBefore(t *testing.T) {
	now := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		file      string
		inHistory bool
		want      string
	}{
		"off since a known time": {"state: off\nsince: 2026-12-29T18:00:00Z\n", false, gridOff},
		"on":                     {"state: on\nsince: 0001-01-01T00:00:00Z\n", false, gridOff},
		"in the history":         {"state: off\nsince: 0001-01-01T00:00:00Z\n", true, gridOff},
		"nowhere":                {"state: off\nsince: 0001-01-01T00:00:00Z\n", false, gridUnknown},
	} {
		path := filepath.Join(t.TempDir(), "grid.yaml")
		if err := os.WriteFile(path, []byte(strings.ReplaceAll(strings.ReplaceAll(c.file, ": off", `: "off"`), ": on", `: "on"`)), 0o600); err != nil {
			t.Fatal(err)
		}
		g := openGridPresence(path)
		g.inHistory = func(time.Time) bool { return c.inHistory }
		g.observe(now, gridOff)
		if state, _ := g.status(); state != c.want {
			t.Errorf("%s: %s, want %s", name, state, c.want)
		}
	}
}
