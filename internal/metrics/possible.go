// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package metrics

import "strings"

// limits are the values a home station can have at all: wide enough for any
// device, so that only a broken reading is outside.
type limits struct{ min, max float64 }

// unitLimits hold for every metric of a unit without limits of its own. A
// sensor near zero may read slightly below it.
var unitLimits = map[string]limits{
	"%":  {0, 100},
	"V":  {-1, 1500},
	"A":  {-3000, 3000},
	"W":  {-500_000, 500_000},
	"VA": {-1000, 500_000},
	"Hz": {-1, 100},
	"°C": {-60, 150},
	"Ah": {0, 100_000},
}

var ownLimits = map[string]limits{
	// New cells may hold more than their rating.
	BatterySOH:            {0, 150},
	BatteryCellVoltageMax: {0, 5},
	BatteryCellVoltageMin: {0, 5},
	BatteryCycles:         {0, 100_000},
	// The largest value of a register may stand for no limit.
	BatteryChargeCurrentLimit:    {-10_000, 10_000},
	BatteryDischargeCurrentLimit: {-10_000, 10_000},
}

// Possible reports whether a device can have measured value for a canonical
// metric. It is true for a metric without limits, such as an energy.
func Possible(metric string, value float64) bool {
	spec, ok := Lookup(metric)
	if !ok {
		return true
	}
	limit, ok := ownLimits[metric]
	switch {
	case ok:
	case metric == SystemEfficiencyTotal:
		return true
	case strings.HasPrefix(metric, "pv") && spec.Unit == "A":
		limit = limits{-1, 200}
	case strings.HasPrefix(metric, GridVoltage) || metric == InverterVoltage:
		limit = limits{-1, 600}
	default:
		if limit, ok = unitLimits[spec.Unit]; !ok {
			return true
		}
	}
	return value >= limit.min && value <= limit.max
}
