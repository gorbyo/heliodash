// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"math"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// valuesOf decodes words of a profile at their addresses, with the computed values.
func valuesOf(t *testing.T, profile string, words map[uint16]uint16) map[string]float64 {
	t.Helper()
	drv, err := OpenDevice(profile)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	var decoded []registers.DecodedValue
	for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
		for _, r := range driver.ReadPlan(drv, group) {
			for _, reg := range r.Registers {
				raw := make([]uint16, reg.Count)
				for i := range raw {
					raw[i] = words[reg.Address+uint16(i)]
				}
				value, err := reg.Decode(raw, now)
				if err != nil {
					t.Fatalf("%s: %v", reg.ID, err)
				}
				decoded = append(decoded, value)
			}
		}
	}
	current := metrics.Values{}
	for _, value := range decoded {
		current[value.ID] = value
	}
	for _, value := range driver.NewDeriver(drv).Derive(current) {
		current[value.ID] = value
	}
	numbers := map[string]float64{}
	for _, value := range current {
		if number, ok := value.Float(); ok && value.Canonical != "" {
			numbers[value.Canonical] = number
		}
	}
	return numbers
}

func TestDeyeProfiles(t *testing.T) {
	negative := func(v int16) uint16 { return uint16(v) }
	for _, tc := range []struct {
		profile string
		words   map[uint16]uint16
		want    map[string]float64
	}{
		{"deye/sg_lp1", map[uint16]uint16{
			// Selling 1500 W while the battery charges with 800 W at 16 A.
			169: negative(-1500), 190: negative(-800), 191: negative(-1600),
			182: 1200, 183: 5120, 184: 87, 150: 2301, 79: 4998,
			78: 5, 80: 1, 81: 7, 82: 2, 186: 700, 187: 800,
		}, map[string]float64{
			"grid_power": -1500, "battery_power": -800, "battery_current": -16,
			"battery_temperature": 20, "battery_voltage": 51.2, "battery_soc": 87,
			"pv_power": 1500, "grid_voltage": 230.1, "grid_frequency": 49.98,
			"grid_import_energy_total": 6554.1, "grid_export_energy_total": 13107.9,
		}},
		{"deye/sg_lp3", map[uint16]uint16{
			// Buying 3000 W while the battery gives 2000 W at 39.06 A.
			625: 3000, 622: 1000, 590: 2000, 591: 3906, 653: 5000,
			586: 950, 587: 5120, 588: 55, 600: 2299, 609: 5001,
			522: 5, 523: 1,
		}, map[string]float64{
			"grid_power": 3000, "grid_power_l1": 1000, "battery_power": 2000, "battery_current": 39.06,
			"load_power": 5000, "battery_temperature": -5, "battery_voltage": 51.2, "battery_soc": 55,
			"grid_voltage_l3": 229.9, "grid_frequency": 50.01, "grid_import_energy_total": 6554.1,
		}},
	} {
		got := valuesOf(t, tc.profile, tc.words)
		for id, want := range tc.want {
			if value, ok := got[id]; !ok || math.Abs(value-want) > 1e-6 {
				t.Errorf("%s: %s = %v, want %v", tc.profile, id, value, want)
			}
		}
		drv, _ := OpenDevice(tc.profile)
		for _, reg := range drv.Catalog() {
			if reg.Writable {
				t.Errorf("%s: %s is writable", tc.profile, reg.ID)
			}
		}
	}
}
