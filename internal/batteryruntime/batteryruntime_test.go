// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package batteryruntime

import (
	"strconv"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

var start = time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)

func values(at time.Time, pairs map[string]float64) []registers.DecodedValue {
	out := make([]registers.DecodedValue, 0, len(pairs))
	for metric, v := range pairs {
		out = append(out, registers.DecodedValue{
			ID: metric, Canonical: metric, Value: v,
			Rendered: strconv.FormatFloat(v, 'f', -1, 64), UpdatedAt: at,
		})
	}
	return out
}

func estimates(t *testing.T, list []registers.DecodedValue) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, v := range list {
		f, ok := v.Float()
		if !ok {
			t.Fatalf("%s: %v is not a number", v.Canonical, v.Value)
		}
		out[v.Canonical] = f
	}
	return out
}

// feed observes the same values every 10 s for the duration.
func feed(e *Estimator, from time.Time, d time.Duration, pairs map[string]float64) time.Time {
	at := from
	for ; !at.After(from.Add(d)); at = at.Add(10 * time.Second) {
		e.Observe(at, values(at, pairs))
	}
	return at.Add(-10 * time.Second)
}

func TestRuntimeFromBMSCapacity(t *testing.T) {
	e := New()
	// 200 Ah full, 120 Ah left, 52 V, 10% reserve: (120-20) Ah * 52 V =
	// 5.2 kWh. Load 900 W, no PV, on the grid: draw 1000 W, 312 min.
	pairs := map[string]float64{
		metrics.LoadPower: 900, metrics.PVPower: 0, metrics.BatteryPower: 0,
		metrics.BatteryVoltage: 52, metrics.BatteryRemainingCapacity: 120, metrics.BatteryFullCapacity: 200,
		metrics.BatterySOC: 60,
	}
	now := feed(e, start, 10*time.Minute, pairs)
	got := estimates(t, e.Estimate(now, values(now, pairs), Params{ReserveSOC: 10}))
	if got[metrics.BatteryUsableEnergy] != 5.2 || got[metrics.BatteryRuntime] != 312 {
		t.Fatalf("got %v", got)
	}
	if _, ok := got[metrics.BatteryTimeToFull]; ok {
		t.Fatalf("time to full while idle: %v", got)
	}
}

func TestRuntimeNeedsCoverageAndCapacity(t *testing.T) {
	e := New()
	pairs := map[string]float64{
		metrics.LoadPower: 500, metrics.BatteryVoltage: 52, metrics.BatterySOC: 50,
	}
	now := feed(e, start, 2*time.Minute, pairs)
	if got := e.Estimate(now, values(now, pairs), Params{ReserveSOC: 10}); len(got) != 0 {
		t.Fatalf("estimate without a capacity: %v", got)
	}
	got := estimates(t, e.Estimate(now, values(now, pairs), Params{ReserveSOC: 10, CapacityAh: 100}))
	if _, ok := got[metrics.BatteryRuntime]; ok {
		t.Fatalf("runtime after 2 minutes: %v", got)
	}
	// 100 Ah * (50-10)% * 52 V = 2.08 kWh.
	if got[metrics.BatteryUsableEnergy] != 2.08 {
		t.Fatalf("got %v", got)
	}
	now = feed(e, now.Add(10*time.Second), 5*time.Minute, pairs)
	got = estimates(t, e.Estimate(now, values(now, pairs), Params{ReserveSOC: 10, CapacityAh: 100}))
	// 500 W / 0.9 = 555.6 W: 2080 / 555.6 * 60 = 224.6 min.
	if got[metrics.BatteryRuntime] != 225 {
		t.Fatalf("got %v", got)
	}
}

func TestGridLossKeepsTheDraw(t *testing.T) {
	e := New()
	base := map[string]float64{
		metrics.LoadPower: 900, metrics.PVPower: 0, metrics.BatteryPower: 0,
		metrics.BatteryVoltage: 52, metrics.BatteryRemainingCapacity: 120, metrics.BatteryFullCapacity: 200,
	}
	now := feed(e, start, 20*time.Minute, base)
	before := estimates(t, e.Estimate(now, values(now, base), Params{}))[metrics.BatteryRuntime]
	// The grid goes: the battery gives the load and the losses.
	outage := map[string]float64{}
	for k, v := range base {
		outage[k] = v
	}
	outage[metrics.BatteryPower] = 1000
	now = feed(e, now.Add(10*time.Second), 10*time.Minute, outage)
	after := estimates(t, e.Estimate(now, values(now, outage), Params{}))[metrics.BatteryRuntime]
	if before != after {
		t.Fatalf("runtime %v before the grid loss, %v after", before, after)
	}
	// PV that covers part of the load lowers the draw.
	sunny := map[string]float64{}
	for k, v := range base {
		sunny[k] = v
	}
	sunny[metrics.PVPower] = 450
	e2 := New()
	now = feed(e2, start, 10*time.Minute, sunny)
	got := estimates(t, e2.Estimate(now, values(now, sunny), Params{}))
	// (900-450)/0.9 = 500 W; 120 Ah * 52 V = 6240 Wh: 749 min.
	if got[metrics.BatteryRuntime] != 749 {
		t.Fatalf("got %v", got)
	}
}

func TestTimeToFull(t *testing.T) {
	e := New()
	// Charging at 2600 W with 150 of 200 Ah: 50 Ah * 52 V = 2600 Wh, 60 min.
	pairs := map[string]float64{
		metrics.LoadPower: 300, metrics.BatteryPower: -2600,
		metrics.BatteryVoltage: 52, metrics.BatteryRemainingCapacity: 150, metrics.BatteryFullCapacity: 200,
	}
	now := feed(e, start, 10*time.Minute, pairs)
	got := estimates(t, e.Estimate(now, values(now, pairs), Params{ReserveSOC: 10}))
	if got[metrics.BatteryTimeToFull] != 60 {
		t.Fatalf("got %v", got)
	}
	// 300 W / 0.9 = 333 W from (150-20) Ah * 52 V = 6760 Wh: 1217 min.
	if got[metrics.BatteryRuntime] != 1217 {
		t.Fatalf("got %v", got)
	}
}

func TestStaleValuesAreNotSampled(t *testing.T) {
	e := New()
	old := start.Add(-10 * time.Minute)
	for at := start; at.Before(start.Add(10 * time.Minute)); at = at.Add(10 * time.Second) {
		e.Observe(at, values(old, map[string]float64{metrics.LoadPower: 900}))
	}
	if len(e.samples) != 0 {
		t.Fatalf("sampled stale values: %d", len(e.samples))
	}
}

func TestNilEstimator(t *testing.T) {
	var e *Estimator
	e.Observe(start, nil)
	if got := e.Estimate(start, nil, Params{}); got != nil {
		t.Fatalf("got %v", got)
	}
}
