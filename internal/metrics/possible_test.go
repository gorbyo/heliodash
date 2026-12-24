// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package metrics

import (
	"math"
	"testing"
)

func TestPossible(t *testing.T) {
	for _, tc := range []struct {
		metric string
		value  float64
		want   bool
	}{
		{BatterySOC, 0, true}, {BatterySOC, 100, true}, {BatterySOC, 247.5, false}, {BatterySOC, -1, false},
		{BatterySOC, math.NaN(), false},
		{BatterySOH, 104, true}, {BatterySOH, 985, false},
		{BatteryVoltage, 0, true}, {BatteryVoltage, 410, true}, {BatteryVoltage, 6553.5, false},
		{BatteryCurrent, -178, true}, {BatteryCurrent, 6553.5, false},
		{BatteryCellVoltageMax, 3.65, true}, {BatteryCellVoltageMin, 65.535, false},
		{BatteryTemperature, -20, true}, {BatteryTemperature, 6280.4, false},
		{PVString(1, "current"), 12.6, true}, {PVString(1, "current"), 1191.8, false},
		{PVString(2, "voltage"), 800, true},
		{Phase(GridVoltage, 2), 0, true}, {Phase(GridVoltage, 2), 6553.5, false}, {InverterVoltage, 231, true},
		{GridFrequency, 0, true}, {GridFrequency, 655.35, false},
		{GridPower, -12_000, true}, {LoadPower, 4_294_967_295, false},
		{PVEnergyTotal, 4_000_000, true}, {SystemEfficiencyTotal, 102.4, true}, {"unknown", 1e9, true},
	} {
		if got := Possible(tc.metric, tc.value); got != tc.want {
			t.Errorf("%s %v: %t", tc.metric, tc.value, got)
		}
	}
}
