// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/ahcounter"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestBatteryCounterReplacesTheSystemSOC(t *testing.T) {
	cfg := config.Default()
	cfg.System.BatteryCapacityAh = 918
	cfg.System.BatteryCounter = true
	a := &App{cfg: cfg, batteryCounter: &batteryCounter{
		status: ahcounter.Status{Ah: 826.2, CapacityAh: 918, SOC: 90, Approximate: true, UpdatedAt: time.Now()},
		ok:     true,
	}}
	values := []registers.DecodedValue{
		{ID: "battery_soc", Canonical: "battery_soc", Value: 71.0, Rendered: "71"},
		{ID: "battery_current", Canonical: "battery_current", Value: 0.2, Rendered: "0.2"},
	}
	got := map[string]registers.DecodedValue{}
	for _, v := range a.withBatteryCounter(cfg, values) {
		got[v.Canonical] = v
	}
	if got["battery_soc"].Rendered != "90.0" || got["battery_remaining_capacity"].Rendered != "826.2" ||
		got["battery_full_capacity"].Rendered != "918" || got["battery_current"].Rendered != "0.2" {
		t.Fatalf("got %+v", got)
	}
	if name := got["battery_soc"].Name; name != "Battery state of charge, counted (approximate until the next full charge)" {
		t.Errorf("name %q", name)
	}

	cfg.System.BatteryCounter = false
	if out := a.withBatteryCounter(cfg, values); len(out) != 2 || out[0].Rendered != "71" {
		t.Fatalf("counter off: %+v", out)
	}
}
