// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

func TestMeasuredSOC(t *testing.T) {
	type reading struct {
		soc float64
		age time.Duration
	}
	for _, tc := range []struct {
		name    string
		mode    string
		battery []string
		bms     []reading
		want    float64
		ok      bool
	}{
		{name: "BMSes", mode: config.BatteryModeCustom, bms: []reading{{80, 0}, {90, time.Minute}}, want: 85, ok: true},
		{name: "one is silent", mode: config.BatteryModeCustom, bms: []reading{{80, 0}, {90, time.Hour}}},
		{name: "an impossible one", mode: config.BatteryModeCustom, bms: []reading{{80, 0}, {248, 0}}},
		{name: "no BMS", mode: config.BatteryModeCustom},
		{name: "the inverter chosen", mode: config.BatteryModeCustom, battery: []string{"inv"}, bms: []reading{{80, 0}}},
		{name: "the inverter's own", mode: config.BatteryModeStandard, bms: []reading{{80, 0}}},
		{name: "nothing counted yet", mode: config.BatteryModeCounter, bms: []reading{{80, 0}}},
	} {
		a := &App{devices: map[string]*device{}}
		a.cfg.System = config.SystemConfig{BatteryMode: tc.mode, Battery: tc.battery}
		add := func(id, profile string, r reading) {
			drv, err := modbusprofile.OpenDevice(profile)
			if err != nil {
				t.Fatal(err)
			}
			store := state.New()
			store.UpsertTelemetry([]registers.DecodedValue{{
				ID: "battery_soc", Canonical: metrics.BatterySOC, Value: r.soc, Rendered: "0", UpdatedAt: time.Now().Add(-r.age),
			}})
			a.cfg.Devices = append(a.cfg.Devices, config.DeviceConfig{ID: id})
			a.devices[id] = &device{state: store, driver: drv}
		}
		add("inv", "srne/asp", reading{99, 0})
		for i, r := range tc.bms {
			add([]string{"bms1", "bms2"}[i], "rfn/bms", r)
		}
		soc, ok := stormTelemetry{a}.MeasuredSOC()
		if ok != tc.ok || ok && soc != tc.want {
			t.Errorf("%s: %v, %v", tc.name, soc, ok)
		}
	}
}
