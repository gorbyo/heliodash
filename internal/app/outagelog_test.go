// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/batteryruntime"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/outages"
)

func TestOutagesFromMinutes(t *testing.T) {
	t0 := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC).Unix()
	minutes := map[int64]float64{}
	fill := func(from, to int, volts float64) {
		for m := from; m < to; m++ {
			minutes[t0+int64(m)*60] = volts
		}
	}
	fill(0, 60, 230)
	minutes[t0+60*60] = 130 // it goes within this minute
	fill(61, 120, 0)
	fill(120, 200, 225) // back
	minutes[t0+200*60] = 140
	fill(201, 260, 228) // a dip is no outage
	// HelioDash is off from 300 to 340, and the grid goes meanwhile.
	fill(260, 300, 230)
	fill(340, 400, 1)
	// Off again until 430; the grid is back by then.
	fill(430, 500, 230)
	fill(500, 520, 0) // still off at the end

	got := outagesFromMinutes(minutes)
	want := []struct {
		start, end             int // minutes; end 0 while it lasts
		startApprox, endApprox bool
	}{
		{60, 120, false, false},
		{340, 400, true, true},
		{500, 0, false, false},
	}
	if len(got) != len(want) {
		t.Fatalf("%d outages, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Start.Unix() != t0+int64(w.start)*60 || g.StartApprox != w.startApprox || g.EndApprox != w.endApprox ||
			(g.End == nil) != (w.end == 0) || (g.End != nil && g.End.Unix() != t0+int64(w.end)*60) {
			t.Errorf("outage %d = %v to %v (%v, %v), want %+v", i, g.Start.UTC(), g.End, g.StartApprox, g.EndApprox, w)
		}
	}
	if got := outagesFromMinutes(nil); len(got) != 0 {
		t.Errorf("without minutes: %+v", got)
	}
}

// outageTestApp is an app with a history and the files of dir, as after a
// start.
func outageTestApp(t *testing.T, dir string) *App {
	t.Helper()
	store, err := history.Open(filepath.Join(dir, "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a := &App{history: store, batteryRuntime: batteryruntime.New(), grid: openGridPresence(filepath.Join(dir, "grid.yaml"))}
	a.grid.lookup = a.gridHistoryLookup
	a.grid.inHistory = a.gridInHistory
	a.outages = openOutageCache(filepath.Join(dir, "outages.json"))
	return a
}

func TestTrackOutage(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	t0 := time.Date(2026, 12, 22, 12, 50, 0, 0, time.UTC)
	queue := outages.SourceConfig{Type: outages.TypeYasno, Region: "25", DSO: "902", Group: "6.1"}
	cfg := config.Config{Outages: config.OutagesConfig{Sources: []outages.SourceConfig{queue}}}
	all := func(a *App) []history.Event {
		events, err := a.history.Events(ctx, t0.Add(-24*time.Hour), t0.Add(48*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	see := func(a *App, at time.Time, reading string) {
		for i := range 4 {
			now := at.Add(time.Duration(i) * 10 * time.Second)
			a.grid.observe(now, reading)
			a.trackOutage(ctx, now, cfg)
		}
	}

	a := outageTestApp(t, dir)
	a.outages.store(queue, outages.Result{Events: []outages.Event{{Start: t0.Add(10 * time.Minute), End: t0.Add(5 * time.Hour), Kind: outages.KindPlanned}}}, t0)
	a.outages.save(cfg.Outages.Sources)
	see(a, t0.Add(-time.Hour), gridOn)
	if events := all(a); len(events) != 0 {
		t.Fatalf("with the grid there: %+v", events)
	}
	// It goes ten minutes ahead of the schedule.
	see(a, t0, gridOff)
	events := all(a)
	if len(events) != 1 || events[0].End != nil || !events[0].Start.Equal(t0) || events[0].StartApprox || events[0].Planned == nil || !*events[0].Planned {
		t.Fatalf("outage began: %+v", events)
	}

	// A restart within the outage goes on with the same event.
	a.history.Close()
	a = outageTestApp(t, dir)
	see(a, t0.Add(time.Hour), gridOff)
	if events := all(a); len(events) != 1 || events[0].End != nil {
		t.Fatalf("after a restart: %+v", events)
	}
	see(a, t0.Add(2*time.Hour), gridOn)
	events = all(a)
	if len(events) != 1 || events[0].End == nil || !events[0].End.Equal(t0.Add(2*time.Hour)) || events[0].EndApprox {
		t.Fatalf("outage ended: %+v", events)
	}

	// The next one ends while HelioDash is off: its end is approximate.
	see(a, t0.Add(20*time.Hour), gridOff)
	a.history.Close()
	a = outageTestApp(t, dir)
	see(a, t0.Add(23*time.Hour), gridOn)
	events = all(a)
	if len(events) != 2 || events[0].End == nil || !events[0].EndApprox || events[0].Planned == nil || *events[0].Planned {
		t.Fatalf("ended while off: %+v", events)
	}
}

// TestNoOutageWithoutAGrid: the outage that an earlier HelioDash recorded on a
// station without a grid goes, and no new one comes.
func TestNoOutageWithoutAGrid(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	a := outageTestApp(t, t.TempDir())
	wrong := history.Event{Kind: history.EventOutage, Source: history.System, Start: t0.Add(-time.Hour), EventData: history.EventData{StartApprox: true}}
	if _, err := a.history.AddEvent(ctx, wrong); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		now := t0.Add(time.Duration(i) * 10 * time.Second)
		a.grid.observe(now, gridOff)
		a.trackOutage(ctx, now, config.Config{})
	}
	events, err := a.history.Events(ctx, t0.Add(-24*time.Hour), t0.Add(time.Hour))
	if err != nil || len(events) != 0 {
		t.Fatalf("events = %+v, %v", events, err)
	}
	if got := outagesFromMinutes(map[int64]float64{t0.Unix(): 0, t0.Unix() + 60: 0}); len(got) != 0 {
		t.Errorf("from the minutes of a station without a grid: %+v", got)
	}
}
