// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"math"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

func batteryCurrentAt(at time.Time, amps float64) []registers.DecodedValue {
	return []registers.DecodedValue{{ID: "battery_current", Canonical: metrics.BatteryCurrent, Value: amps, UpdatedAt: at}}
}

func TestChargeDrain(t *testing.T) {
	start := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name            string
		system, charger float64
		want            float64
	}{
		{"another inverter carries the house", 25.3, 1.1, 24.2},
		{"the same while charging", -58.8, -79.9, 21.1},
		{"one inverter, so all of the load is its own", 25, 25, 0},
		{"another inverter charges too", -168.5, -99.9, 0},
	} {
		var d chargeDrain
		now := start
		for ; now.Sub(start) <= 10*time.Minute; now = now.Add(10 * time.Second) {
			d.observe(now, batteryCurrentAt(now, tc.system), batteryCurrentAt(now, tc.charger))
		}
		if got := d.average(now); math.Abs(got-tc.want) > 0.01 {
			t.Errorf("%s: %.2f A, want %.2f", tc.name, got, tc.want)
		}
		if got := d.average(now.Add(time.Hour)); got != 0 {
			t.Errorf("%s: %.2f A from samples an hour old", tc.name, got)
		}
	}

	var d chargeDrain
	d.observe(start, batteryCurrentAt(start, 30), batteryCurrentAt(start, 0))
	if got := d.average(start.Add(time.Minute)); got != 0 {
		t.Errorf("%.2f A from a minute of samples", got)
	}
	d.observe(start, batteryCurrentAt(start, 30), nil)
	d.observe(start, batteryCurrentAt(start, 30), batteryCurrentAt(start.Add(-time.Hour), 0))
	if len(d.samples) != 1 {
		t.Errorf("%d samples, want the first only: the others lack a fresh current", len(d.samples))
	}
}

// TestPlanWithDrain takes the charge of 2026-12-25: 66.9 to 85% of 918 Ah
// at 80 A before an outage at 04:00, 45 minutes ahead. It started at 00:51,
// got 59 A as the other inverter took the rest, and was 28 minutes late.
func TestPlanWithDrain(t *testing.T) {
	end := time.Date(2026, 12, 25, 4, 0, 0, 0, time.UTC)
	w := chargeWindow{start: end.Add(-outageLead), end: end}
	const margin = 45 * time.Minute
	start := plannedStart(w, margin, 66.9, 85, netChargeCurrent(80, 24.2), 918)
	hours := 918 * (85 - 66.9) / 100 / 59
	took := time.Duration(hours * float64(time.Hour))
	if done := start.Add(took); done.After(end.Add(-margin)) || done.Before(end.Add(-margin-time.Hour)) {
		t.Errorf("starts %s, done %s", start.Format("15:04"), done.Format("15:04"))
	}
	if got := netChargeCurrent(80, 75); got != 40 {
		t.Errorf("a heavy load leaves %.0f A, want half", got)
	}
}
