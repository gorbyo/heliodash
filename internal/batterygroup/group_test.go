// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package batterygroup

import (
	"strconv"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/registers"
)

// telemetry renders values of the driver's points.
func telemetry(t *testing.T, drv driver.Driver, values map[string]float64) []registers.DecodedValue {
	t.Helper()
	var out []registers.DecodedValue
	for _, reg := range drv.Catalog() {
		if v, ok := values[reg.ID]; ok {
			out = append(out, registers.DecodedValue{ID: reg.ID, Canonical: reg.Canonical, Value: v, Rendered: strconv.FormatFloat(v, 'f', max(reg.Precision, 0), 64)})
		}
	}
	if len(out) != len(values) {
		t.Fatalf("%d of %d points are in the profile", len(out), len(values))
	}
	return out
}

// TestValuesAreThoseTheBMSReports takes two Seplos packs as they were on
// 2027-01-02 and what the first one reported for both over Bluetooth then.
func TestValuesAreThoseTheBMSReports(t *testing.T) {
	battery, err := modbusprofile.OpenDevice("seplos/bms_v3_listen")
	if err != nil {
		t.Fatal(err)
	}
	group := New(battery)
	first := telemetry(t, battery, map[string]float64{
		"battery_voltage": 54.02, "battery_current": -5.46, "battery_power": -295, "battery_soc": 88.9, "battery_remaining_capacity": 184.91, "battery_full_capacity": 208,
		"charge_current_limit": 80, "cell_voltage_max": 3.378, "cell_voltage_min": 3.375, "cell_temperature_max": 15.6, "cell_temperature_min": 14.7, "battery_cycles": 208, "cell_1_voltage": 3.376,
	})
	second := telemetry(t, battery, map[string]float64{
		"battery_voltage": 54.01, "battery_current": -5.61, "battery_power": -303, "battery_soc": 90.8, "battery_remaining_capacity": 188.86, "battery_full_capacity": 208,
		"charge_current_limit": 80, "cell_voltage_max": 3.377, "cell_voltage_min": 3.374, "cell_temperature_max": 15.4, "cell_temperature_min": 14.6, "battery_cycles": 220, "cell_1_voltage": 3.375,
	})
	got := map[string]string{}
	for _, value := range group.Values([][]registers.DecodedValue{first, second}) {
		got[value.ID] = value.Rendered
		if value.Writable || !value.Synthetic {
			t.Errorf("%s: writable %t, synthetic %t", value.ID, value.Writable, value.Synthetic)
		}
	}
	for id, want := range map[string]string{
		"battery_current": "-11.07", "battery_power": "-598", "battery_remaining_capacity": "373.77", "battery_full_capacity": "416.00",
		"charge_current_limit": "160", "cell_voltage_max": "3.378", "cell_voltage_min": "3.374", "cell_temperature_max": "15.6", "cell_temperature_min": "14.6", "battery_cycles": "214",
	} {
		if got[id] != want {
			t.Errorf("%s = %q, want %q", id, got[id], want)
		}
	}
	if _, ok := got["cell_1_voltage"]; ok {
		t.Error("the group has a cell of its own")
	}

	// A sum needs every battery.
	without := telemetry(t, battery, map[string]float64{"battery_soc": 90})
	for _, value := range group.Values([][]registers.DecodedValue{first, without}) {
		if value.ID != "battery_soc" {
			t.Errorf("%s = %s without the second battery's", value.ID, value.Rendered)
		}
	}
}

func TestTheGroupIsABatteryOfNoBus(t *testing.T) {
	battery, err := modbusprofile.OpenDevice("jk/pb_listen")
	if err != nil {
		t.Fatal(err)
	}
	group := New(battery)
	if driver.KindOf(group) != driver.KindBattery || group.Profile() != config.BatteryGroupProfile || group.Info().Members != "jk/pb_listen" {
		t.Errorf("group = %+v", group.Info())
	}
	if len(group.Catalog()) == 0 || len(group.Features()) != 0 {
		t.Errorf("%d points, features %v", len(group.Catalog()), group.Features())
	}
	for _, reg := range group.Catalog() {
		if reg.Writable {
			t.Errorf("%s is writable", reg.ID)
		}
	}
}
