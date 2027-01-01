// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/batteryruntime"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

// gridCharger is a device that charges from the grid while there is one.
type gridCharger struct {
	driver.Driver
	driver.GridChargeController
	noGrid bool
}

func (g *gridCharger) Name() string               { return "test" }
func (g *gridCharger) Info() driver.Info          { return driver.Info{} }
func (g *gridCharger) Features() []driver.Feature { return []driver.Feature{driver.FeatureStormCharge} }
func (g *gridCharger) GridChargeCurrentLimit(driver.Telemetry) (float64, bool) {
	return 0, false
}
func (g *gridCharger) CheckGridAvailable(driver.Telemetry) error {
	if g.noGrid {
		return errors.New("no grid")
	}
	return nil
}
func (g *gridCharger) CaptureGridCharge(driver.DeviceIO, driver.Telemetry) (driver.GridChargeState, error) {
	return driver.GridChargeState{}, nil
}
func (g *gridCharger) ApplyGridCharge(driver.DeviceIO, driver.GridChargeTarget) error { return nil }

// endedSession is a station with one device whose last session has ended.
func endedSession(t *testing.T, trigger, reason string, started, ended time.Time, soc float64, noGrid bool) (*App, *stormcharge.Manager) {
	t.Helper()
	return sessionOf(t, trigger, reason, started, ended, soc, noGrid, false)
}

// sessionOf is a station with one device and its last session.
func sessionOf(t *testing.T, trigger, reason string, started, updated time.Time, soc float64, noGrid, active bool) (*App, *stormcharge.Manager) {
	t.Helper()
	dir := t.TempDir()
	phase := stormcharge.PhaseCancelled
	if active {
		phase = stormcharge.PhaseCharging
	}
	session := fmt.Sprintf("version: 2\nactive: %t\nphase: %s\ndriver: test\ntrigger: %s\nreason: %q\nstarted_at: %s\nupdated_at: %s\ndeadline: %s\n",
		active, phase, trigger, reason, started.Format(time.RFC3339Nano), updated.Format(time.RFC3339Nano), updated.Add(time.Hour).Format(time.RFC3339Nano))
	path := filepath.Join(dir, "session.yaml")
	if err := os.WriteFile(path, []byte(session), 0o600); err != nil {
		t.Fatal(err)
	}
	charger := &gridCharger{noGrid: noGrid}
	store := state.New()
	store.UpsertTelemetry([]registers.DecodedValue{{
		ID: "battery_soc", Canonical: metrics.BatterySOC, Value: soc, Rendered: "0", UpdatedAt: time.Now(),
	}})
	a := &App{devices: map[string]*device{"inv": {state: store, driver: charger}}, batteryRuntime: batteryruntime.New(), grid: openGridPresence(filepath.Join(dir, "grid.yaml"))}
	a.cfg.Devices = []config.DeviceConfig{{ID: "inv"}}
	manager, err := stormcharge.New(path, nil, store, func() driver.Driver { return charger })
	if err != nil {
		t.Fatal(err)
	}
	return a, manager
}

// TestChargeAgain: a session cut short by the grid or by a lost connection
// goes on in its window.
func TestChargeAgain(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name            string
		trigger, reason string
		ended           time.Duration // ago
		left            time.Duration // of the window
		soc             float64
		noGrid          bool
		want            bool
	}{
		{name: "the grid is back", trigger: "night", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 77, want: true},
		{name: "the inverter answers again", trigger: "night", reason: "modbus_lost", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 77, want: true},
		{name: "the inverter was only just gone", trigger: "night", reason: "modbus_lost", ended: time.Minute, left: 3 * time.Hour, soc: 77},
		{name: "a fault of the inverter", trigger: "night", reason: "fault_code_1=5", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 77},
		{name: "no grid yet", trigger: "night", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 77, noGrid: true},
		{name: "only just gone", trigger: "night", reason: "grid_lost", ended: time.Minute, left: 3 * time.Hour, soc: 77},
		{name: "stopped by the user", trigger: "night", reason: "manual_cancel", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 77},
		{name: "a session of the user's", trigger: "manual", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 77},
		{name: "charged by the sun", trigger: "night", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 96},
		{name: "the window is over", trigger: "night", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Minute, soc: 77},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := now.Add(-2 * time.Hour)
			a, manager := endedSession(t, tc.trigger, tc.reason, started, now.Add(-tc.ended), tc.soc, tc.noGrid)
			window := chargeWindow{start: now.Add(-4 * time.Hour), end: now.Add(tc.left)}
			w := openWindowCharger("night charge", filepath.Join(t.TempDir(), "night.yaml"), stormcharge.TriggerNight, nightMargin)
			w.state = windowState{Window: window.end, Result: windowStarted, SOC: 53, At: started}

			w.check(a, manager, window, 95, 80, now)
			if got := manager.IsActive(); got != tc.want {
				t.Fatalf("charging %v, want %v", got, tc.want)
			}
			if w.state.Result != windowStarted {
				t.Errorf("the window became %q", w.state.Result)
			}
			if tc.want && w.state.SOC != tc.soc {
				t.Errorf("the second start is not kept: %+v", w.state)
			}
		})
	}
}

// TestResumePastTheOutage: a session before an outage that was cut short goes on also after the scheduled time, for as long as it had from its start.
func TestResumePastTheOutage(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name            string
		trigger, reason string
		ended           time.Duration // ago
		left            time.Duration // of the session's time
		soc             float64
		noGrid          bool
		want            bool
	}{
		{name: "the grid is back", trigger: "outage", reason: "grid_lost", ended: 10 * time.Minute, left: 2 * time.Hour, soc: 70, want: true},
		{name: "the inverter answers again", trigger: "outage", reason: "modbus_lost", ended: 10 * time.Minute, left: 2 * time.Hour, soc: 70, want: true},
		{name: "no grid yet", trigger: "outage", reason: "grid_lost", ended: 10 * time.Minute, left: 2 * time.Hour, soc: 70, noGrid: true},
		{name: "only just gone", trigger: "outage", reason: "grid_lost", ended: time.Minute, left: 2 * time.Hour, soc: 70},
		{name: "stopped by the user", trigger: "outage", reason: "manual_cancel", ended: 10 * time.Minute, left: 2 * time.Hour, soc: 70},
		{name: "a session of the user's", trigger: "manual", reason: "grid_lost", ended: 10 * time.Minute, left: 2 * time.Hour, soc: 70},
		{name: "charged by the sun", trigger: "outage", reason: "grid_lost", ended: 10 * time.Minute, left: 2 * time.Hour, soc: 86},
		{name: "its time is over", trigger: "outage", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Minute, soc: 70},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := now.Add(-2 * time.Hour)
			a, manager := endedSession(t, tc.trigger, tc.reason, started, now.Add(-tc.ended), tc.soc, tc.noGrid)
			path := filepath.Join(t.TempDir(), "outage.yaml")
			last := windowState{Window: now.Add(-30 * time.Minute), Result: windowStarted, SOC: 53, At: started, Until: now.Add(tc.left)}
			openOutageCharger(path).recordLocked(last)

			// HelioDash may have started anew since.
			w := openOutageCharger(path)
			w.resume(a, manager, 85, 80, now)
			if got := manager.IsActive(); got != tc.want {
				t.Fatalf("charging %v, want %v", got, tc.want)
			}
			if !w.state.Window.Equal(last.Window) || !w.state.Until.Equal(last.Until) {
				t.Errorf("the window or its time changed: %+v", w.state)
			}
			if tc.want && manager.Session().Settings.Timeout.Duration != tc.left {
				t.Errorf("may last %s, want %s", manager.Session().Settings.Timeout.Duration, tc.left)
			}
		})
	}
}

// TestNightAfterARunningSession: a night whose charge is due while another
// session runs is charged once that is over, unless the user stopped it.
func TestNightAfterARunningSession(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name    string
		reason  string
		soc     float64
		restart bool // of HelioDash while the session runs
		want    bool
		result  string
	}{
		{name: "reached its lower target", reason: "target_reached", soc: 85, want: true, result: windowStarted},
		{name: "reached the night's target", reason: "target_reached", soc: 95, result: windowWasCharged},
		{name: "reached the voltage", reason: "target_voltage_reached", soc: 93, result: windowWasCharged},
		{name: "ran out of time", reason: "timeout", soc: 80, want: true, result: windowStarted},
		{name: "cut short by the grid", reason: "grid_lost", soc: 80, want: true, result: windowStarted},
		{name: "stopped by the user", reason: "manual_cancel", soc: 80, result: windowWasStopped},
		{name: "stopped by the user after a restart", reason: "manual_cancel", soc: 80, restart: true, result: windowWasStopped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := now.Add(-2 * time.Hour).Round(0)
			window := chargeWindow{start: now.Add(-time.Hour), end: now.Add(7 * time.Hour)}
			path := filepath.Join(t.TempDir(), "night.yaml")
			w := openWindowCharger("night charge", path, stormcharge.TriggerNight, nightMargin)

			a, running := sessionOf(t, "manual", "", started, now, 71, false, true)
			w.check(a, running, window, 95, 80, now)
			if !w.state.Window.IsZero() || w.waitsFor.IsZero() {
				t.Fatalf("does not wait for the running session: %+v", w.state)
			}
			if tc.restart {
				w = openWindowCharger("night charge", path, stormcharge.TriggerNight, nightMargin)
			}
			a, over := endedSession(t, "manual", tc.reason, started, now, tc.soc, false)
			w.check(a, over, window, 95, 80, now.Add(chargeCheckEvery))
			if got := over.IsActive(); got != tc.want {
				t.Errorf("charging %v, want %v", got, tc.want)
			}
			if w.state.Result != tc.result {
				t.Errorf("the night became %q, want %q", w.state.Result, tc.result)
			}
		})
	}
}
