// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"math"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestSandisolarOffgrid(t *testing.T) {
	const profile = "sandisolar/offgrid"
	for _, tc := range []struct {
		name  string
		words map[uint16]uint16
		want  map[string]float64
	}{
		{"charging from the grid", map[uint16]uint16{
			// 7000 W is 70000 x 0.1 W: the high word comes first.
			127: 523, 128: 58, 320: 1, 321: 4464, 351: 0, 352: 60000, 330: 0, 331: 5300,
			42: 2304, 51: 4998, 417: 1, 418: 0,
		}, map[string]float64{
			"battery_voltage": 52.3, "battery_soc": 58, "grid_power": 7000, "battery_power": -6000,
			"load_power": 530, "grid_voltage": 230.4, "grid_frequency": 49.98, "grid_import_energy_total": 6553.6,
		}},
		{"on the battery with some sun", map[uint16]uint16{
			350: 4000, 251: 1500, 253: 1000, 255: 500, 329: 200,
		}, map[string]float64{
			"battery_power": 400, "pv_power": 150, "pv1_power": 100, "pv2_power": 50, "grid_power": -20,
		}},
	} {
		got := valuesOf(t, profile, tc.words)
		for id, want := range tc.want {
			if value, ok := got[id]; !ok || math.Abs(value-want) > 1e-6 {
				t.Errorf("%s: %s = %v, want %v", tc.name, id, value, want)
			}
		}
	}

	drv, err := OpenDevice(profile)
	if err != nil {
		t.Fatal(err)
	}
	if got := driver.RequestPauseOf(drv); got != 850*time.Millisecond {
		t.Errorf("pause %s", got)
	}
	for _, reg := range drv.Catalog() {
		if reg.Writable || (!reg.Synthetic && reg.ReadTable() != registers.TableInput) {
			t.Errorf("%s is writable or not an input register", reg.ID)
		}
	}
	for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
		for _, r := range driver.ReadPlan(drv, group) {
			// The document says nothing of these.
			if end := r.Start + r.Count; r.Start < 250 && end > 196 || r.Start < 375 && end > 369 {
				t.Errorf("%s reads 0x%04X/%d", group, r.Start, r.Count)
			}
		}
	}
}
