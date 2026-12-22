// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package system

import (
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/registers"
)

func value(canonical, rendered string, number any) registers.DecodedValue {
	return registers.DecodedValue{ID: "x_" + canonical, Name: "N " + canonical, Canonical: canonical, Value: number, Rendered: rendered, UpdatedAt: time.Unix(10, 0)}
}

func byID(values []registers.DecodedValue) map[string]registers.DecodedValue {
	out := map[string]registers.DecodedValue{}
	for _, v := range values {
		out[v.ID] = v
	}
	return out
}

func TestCombineSumsFlowsAndAveragesLevels(t *testing.T) {
	devices := []Device{
		{ID: "inv1", Telemetry: []registers.DecodedValue{
			value("pv_power", "1200", int64(1200)),
			value("battery_soc", "50", int64(50)),
			value("battery_voltage", "52.4", 52.4),
			value("load_power", "800", int64(800)),
			value("grid_power", "100", int64(100)),
			value("inverter_voltage", "230.1", 230.1),
			{ID: "machine_state", Value: "Inverter Operation", Rendered: "Inverter Operation"},
		}},
		{ID: "inv2", Telemetry: []registers.DecodedValue{
			value("pv_power", "300", int64(300)),
			value("battery_soc", "60", int64(60)),
			value("battery_voltage", "52.6", 52.6),
			value("load_power", "200", int64(200)),
			value("grid_power", "50", int64(50)),
		}},
	}
	got := byID(Combine(devices, config.SystemConfig{}))

	check := func(id, rendered string) {
		t.Helper()
		v, ok := got[id]
		if !ok || v.Rendered != rendered || !v.Synthetic || v.Canonical != id {
			t.Errorf("%s = %+v, want %s", id, v, rendered)
		}
	}
	check("pv_power", "1500")
	check("load_power", "1000")
	check("grid_power", "150")
	check("battery_soc", "55")
	check("battery_voltage", "52.5")
	if _, ok := got["inverter_voltage"]; ok {
		t.Error("inverter output is per device and must not be combined")
	}
	if len(got) != 5 {
		t.Errorf("combined %d metrics, want 5: %v", len(got), got)
	}
	if got["pv_power"].Unit != "W" || got["pv_power"].Value != int64(1500) {
		t.Errorf("pv_power = %+v", got["pv_power"])
	}
}

func TestCombineUsesConfiguredSources(t *testing.T) {
	devices := []Device{
		{ID: "inverter", Telemetry: []registers.DecodedValue{
			value("grid_power", "900", int64(900)),
			value("pv_power", "400", int64(400)),
		}},
		{ID: "meter", Telemetry: []registers.DecodedValue{
			value("grid_power", "-250", int64(-250)),
			value("grid_voltage", "231.4", 231.4),
		}},
	}
	got := byID(Combine(devices, config.SystemConfig{Grid: []string{"meter"}}))
	if got["grid_power"].Rendered != "-250" || got["grid_power"].Name != "N grid_power" {
		t.Fatalf("grid_power = %+v, want the meter's value only", got["grid_power"])
	}
	if got["pv_power"].Rendered != "400" {
		t.Fatalf("pv_power = %+v; parts without sources use every device", got["pv_power"])
	}
}

// installation has two inverters that estimate the battery from its voltage
// and two BMSes of different capacity.
func installation() []Device {
	return []Device{
		{ID: "inv1", Telemetry: []registers.DecodedValue{
			value("battery_soc", "90", int64(90)),
			value("battery_current", "10.0", 10.0),
			value("load_power", "500", int64(500)),
		}},
		{ID: "inv2", Telemetry: []registers.DecodedValue{
			value("battery_soc", "80", int64(80)),
			value("battery_current", "5.0", 5.0),
		}},
		{ID: "gsl", Battery: true, Telemetry: []registers.DecodedValue{
			value("battery_soc", "40", int64(40)),
			value("battery_current", "6.00", 6.0),
			value("battery_full_capacity", "100.00", 100.0),
			value("battery_cell_voltage_max", "3.301", 3.301),
			value("battery_cell_voltage_min", "3.280", 3.28),
			value("battery_cycles", "100", int64(100)),
		}},
		{ID: "seplos", Battery: true, Telemetry: []registers.DecodedValue{
			value("battery_soc", "70.0", 70.0),
			value("battery_current", "9.00", 9.0),
			value("battery_full_capacity", "200.00", 200.0),
			value("battery_cell_voltage_max", "3.320", 3.32),
			value("battery_cell_voltage_min", "3.290", 3.29),
			value("battery_cycles", "200", int64(200)),
		}},
	}
}

func TestStandardBatteryModeUsesInverters(t *testing.T) {
	got := byID(Combine(installation(), config.SystemConfig{}))
	if got["battery_soc"].Rendered != "85" || got["battery_current"].Rendered != "15.0" {
		t.Fatalf("battery = %s %%, %s A; want the inverters' 85 %%, 15.0 A", got["battery_soc"].Rendered, got["battery_current"].Rendered)
	}
	if _, ok := got["battery_full_capacity"]; ok {
		t.Fatal("BMS metrics must not enter the standard battery view")
	}
	if got["load_power"].Rendered != "500" {
		t.Fatalf("load = %s", got["load_power"].Rendered)
	}
}

func TestCustomBatteryModeUsesBMSes(t *testing.T) {
	got := byID(Combine(installation(), config.SystemConfig{BatteryMode: config.BatteryModeCustom}))
	check := func(id, rendered string) {
		t.Helper()
		if got[id].Rendered != rendered {
			t.Errorf("%s = %q, want %s", id, got[id].Rendered, rendered)
		}
	}
	// (40*100 + 70*200) / 300 = 60
	check("battery_soc", "60.0")
	check("battery_current", "15.00")
	check("battery_full_capacity", "300.00")
	check("battery_cell_voltage_max", "3.320")
	check("battery_cell_voltage_min", "3.280")
	check("battery_cycles", "150")
	// Other parts still come from every device.
	check("load_power", "500")
}

func TestCustomBatteryModeAveragesSOCWithoutCapacities(t *testing.T) {
	devices := installation()
	devices[3].Telemetry = devices[3].Telemetry[:2]
	got := byID(Combine(devices, config.SystemConfig{BatteryMode: config.BatteryModeCustom}))
	if got["battery_soc"].Rendered != "55.0" {
		t.Fatalf("battery_soc = %s, want the plain average 55.0", got["battery_soc"].Rendered)
	}
}

func TestBatteryListOverridesMode(t *testing.T) {
	got := byID(Combine(installation(), config.SystemConfig{BatteryMode: config.BatteryModeCustom, Battery: []string{"inv1"}}))
	if got["battery_soc"].Rendered != "90" {
		t.Fatalf("battery_soc = %s, want inv1's 90", got["battery_soc"].Rendered)
	}
}

// An unused or dark PV input reads 0 V; averaging it in would halve the
// voltage of the strings that deliver.
func TestCombineAveragesPVVoltageOverActiveInputs(t *testing.T) {
	devices := []Device{
		{ID: "main", Telemetry: []registers.DecodedValue{
			value("pv1_voltage", "292.5", 292.5),
			value("pv2_voltage", "332.5", 332.5),
			value("pv1_power", "1082", int64(1082)),
		}},
		{ID: "charger", Telemetry: []registers.DecodedValue{
			value("pv1_voltage", "0.0", 0.0),
			value("pv2_voltage", "359.8", 359.8),
			value("pv1_power", "0", int64(0)),
		}},
		{ID: "dark", Telemetry: []registers.DecodedValue{
			value("pv3_voltage", "0.0", 0.0),
		}},
	}
	got := byID(Combine(devices, config.SystemConfig{}))
	for id, want := range map[string]string{
		"pv1_voltage": "292.5",
		"pv2_voltage": "346.2",
		"pv1_power":   "1082",
		"pv3_voltage": "0.0",
	} {
		if v, ok := got[id]; !ok || v.Rendered != want {
			t.Errorf("%s = %q (present %t), want %s", id, v.Rendered, ok, want)
		}
	}
}
