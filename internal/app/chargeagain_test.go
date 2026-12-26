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

// TestChargeAgain: a session the grid cut short goes on in its window.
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
		{name: "no grid yet", trigger: "night", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 77, noGrid: true},
		{name: "only just gone", trigger: "night", reason: "grid_lost", ended: time.Minute, left: 3 * time.Hour, soc: 77},
		{name: "stopped by the user", trigger: "night", reason: "manual_cancel", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 77},
		{name: "a session of the user's", trigger: "manual", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 77},
		{name: "charged by the sun", trigger: "night", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Hour, soc: 96},
		{name: "the window is over", trigger: "night", reason: "grid_lost", ended: 10 * time.Minute, left: 3 * time.Minute, soc: 77},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			started := now.Add(-2 * time.Hour)
			session := fmt.Sprintf("version: 2\nactive: false\nphase: cancelled\ndriver: test\ntrigger: %s\nreason: %s\nstarted_at: %s\nupdated_at: %s\n",
				tc.trigger, tc.reason, started.Format(time.RFC3339Nano), now.Add(-tc.ended).Format(time.RFC3339Nano))
			path := filepath.Join(dir, "session.yaml")
			if err := os.WriteFile(path, []byte(session), 0o600); err != nil {
				t.Fatal(err)
			}
			charger := &gridCharger{noGrid: tc.noGrid}
			store := state.New()
			store.UpsertTelemetry([]registers.DecodedValue{{
				ID: "battery_soc", Canonical: metrics.BatterySOC, Value: tc.soc, Rendered: "0", UpdatedAt: now,
			}})
			a := &App{devices: map[string]*device{"inv": {state: store, driver: charger}}, batteryRuntime: batteryruntime.New(), grid: openGridPresence(filepath.Join(dir, "grid.yaml"))}
			a.cfg.Devices = []config.DeviceConfig{{ID: "inv"}}
			manager, err := stormcharge.New(path, nil, store, func() driver.Driver { return charger })
			if err != nil {
				t.Fatal(err)
			}
			window := chargeWindow{start: now.Add(-4 * time.Hour), end: now.Add(tc.left)}
			w := openWindowCharger("night charge", filepath.Join(dir, "night.yaml"), stormcharge.TriggerNight, nightMargin)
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
