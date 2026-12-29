// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/batteryruntime"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/outages"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

func TestOutageWindow(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	o := outages.Combine(now, time.UTC, []outages.SourceStatus{{Name: "q"}}, []*outages.Result{{Events: []outages.Event{
		{Start: now.Add(-time.Hour), End: now.Add(-30 * time.Minute), Kind: outages.KindPlanned},
		{Start: now.Add(6 * time.Hour), End: now.Add(10 * time.Hour), Kind: outages.KindPossible},
		{Start: now.Add(7 * time.Hour), End: now.Add(9 * time.Hour), Kind: outages.KindPlanned},
	}}})
	w, next, ok := outageWindow(o, now)
	if !ok || !w.end.Equal(now.Add(7*time.Hour)) || !w.start.Equal(now.Add(7*time.Hour-outageLead)) || !next.End.Equal(now.Add(9*time.Hour)) {
		t.Fatalf("window %v–%v next %+v %v", w.start, w.end, next, ok)
	}
	// 918 Ah from 80% to 95% at 50 A: 137.7 Ah, 2.75 h × 1.15 = 3.17 h
	// before 15:45, so 12:34:59, a minute earlier as whole minutes.
	got := plannedStart(w, outageMargin, 80, 95, 50, 918)
	if want := time.Date(2026, 12, 21, 12, 34, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("planned %s, want %s", got, want)
	}
	if _, _, ok := outageWindow(o, now.Add(10*time.Hour)); ok {
		t.Error("a window after the last outage")
	}
}

func TestOutageFinishBefore(t *testing.T) {
	end := time.Date(2026, 12, 21, 15, 30, 0, 0, time.UTC)
	w := chargeWindow{start: end.Add(-outageLead), end: end}
	// 95.4 to 99% of 918 Ah at 80 A is about half an hour with the taper.
	early := plannedStart(w, 75*time.Minute, 95.4, 99, 80, 918)
	late := plannedStart(w, 15*time.Minute, 95.4, 99, 80, 918)
	if late.Sub(early) != time.Hour {
		t.Errorf("75 min starts at %s, 15 min at %s", early.Format("15:04"), late.Format("15:04"))
	}
	c := &windowCharger{margin: outageMargin, planned: late}
	c.setMargin(75 * time.Minute)
	if !c.planned.IsZero() || c.margin != 75*time.Minute {
		t.Error("a new margin keeps the old plan")
	}
}

func TestSessionTimeout(t *testing.T) {
	now := time.Date(2026, 12, 29, 22, 20, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		left, needed time.Duration
		approximate  bool
		want         time.Duration
	}{
		"a night ends on time":              {70 * time.Minute, 4 * time.Hour, false, 70 * time.Minute},
		"an outage is only foreseen":        {70 * time.Minute, 2 * time.Hour, true, 210 * time.Minute},
		"an outage far off":                 {8 * time.Hour, 2 * time.Hour, true, 8 * time.Hour},
		"a long charge":                     {70 * time.Minute, 11 * time.Hour, true, longestOverrun},
		"the battery's capacity is unknown": {70 * time.Minute, 0, true, longestOverrun},
	} {
		if got := sessionTimeout(chargeWindow{end: now.Add(c.left), approximate: c.approximate}, now, c.needed); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// TestNextOutageAfterALongSession: the session for one outage may run into the
// time to charge for the next one.
func TestNextOutageAfterALongSession(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name, trigger, reason string
		active                bool
		ended                 time.Duration // ago
		charging              bool
		handled               string
	}{
		{name: "still running", trigger: "outage", active: true, charging: true},
		{name: "started by hand and running", trigger: "manual", active: true, charging: true, handled: windowWasRunning},
		{name: "cut short by the outage", trigger: "outage", reason: "grid_lost", ended: 10 * time.Minute, charging: true, handled: windowStarted},
		{name: "stopped by the user", trigger: "outage", reason: "manual_cancel", ended: time.Minute, handled: windowWasRunning},
		{name: "stopped by the user long ago", trigger: "outage", reason: "manual_cancel", ended: 24 * time.Hour, charging: true, handled: windowStarted},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "session.yaml")
		phase := stormcharge.PhaseCancelled
		if c.active {
			phase = stormcharge.PhaseCharging
		}
		session := fmt.Sprintf("version: 2\nactive: %t\nphase: %s\ndriver: test\ntrigger: %s\nreason: %q\nstarted_at: %s\nupdated_at: %s\ndeadline: %s\n",
			c.active, phase, c.trigger, c.reason, now.Add(-25*time.Hour).Format(time.RFC3339Nano), now.Add(-c.ended).Format(time.RFC3339Nano), now.Add(time.Hour).Format(time.RFC3339Nano))
		if err := os.WriteFile(path, []byte(session), 0o600); err != nil {
			t.Fatal(err)
		}
		charger := &gridCharger{}
		store := state.New()
		store.UpsertTelemetry([]registers.DecodedValue{{ID: "battery_soc", Canonical: metrics.BatterySOC, Value: 60.0, Rendered: "60", UpdatedAt: now}})
		a := &App{devices: map[string]*device{"inv": {state: store, driver: charger}}, batteryRuntime: batteryruntime.New(), grid: openGridPresence(filepath.Join(dir, "grid.yaml"))}
		a.cfg.Devices = []config.DeviceConfig{{ID: "inv"}}
		manager, err := stormcharge.New(path, nil, store, func() driver.Driver { return charger })
		if err != nil {
			t.Fatal(err)
		}
		w := openOutageCharger(filepath.Join(dir, "outage.yaml"))
		// Without the battery's capacity the charge is due from the start.
		window := chargeWindow{start: now.Add(-time.Hour), end: now.Add(2 * time.Hour), approximate: true}
		w.check(a, manager, window, 85, 100, now)
		if got := manager.IsActive(); got != c.charging {
			t.Errorf("%s: charging %t", c.name, got)
		}
		if w.state.Result != c.handled {
			t.Errorf("%s: the window became %q, want %q", c.name, w.state.Result, c.handled)
		}
	}
}
