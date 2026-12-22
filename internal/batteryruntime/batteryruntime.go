// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

// Package batteryruntime estimates how long the system battery carries the
// load down to a reserve state of charge, and while it charges, how long it
// takes to be full.
//
// The draw is averaged over the last half hour, so a kettle does not swing
// the estimate. Each sample takes the larger of what the battery gives and
// what it would give with the grid gone, the load less PV divided by the
// inverter efficiency. A grid loss therefore does not change the draw the
// estimate goes by: the load does not change with it.
package batteryruntime

import (
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

const (
	// DrawWindow is the window the draw is averaged over.
	DrawWindow = 30 * time.Minute
	// ChargeWindow is the window the charge power is averaged over; shorter,
	// because the charge power falls as the battery fills.
	ChargeWindow = 10 * time.Minute
	// MinCoverage is how much of a window must hold samples before an
	// estimate is given, as after a start.
	MinCoverage = 5 * time.Minute
	// Efficiency is the inverter's assumed efficiency from battery to load.
	Efficiency = 0.9
	// sampleEvery is the least time between two samples.
	sampleEvery = 10 * time.Second
	// staleAfter is the age at which a value is too old to sample.
	staleAfter = 2 * time.Minute
	// minDraw is the draw below which the runtime is not estimated: it would
	// run to days and mean nothing.
	minDraw = 20.0
	// minCharge is the battery charge power, in watts, that counts as
	// charging.
	minCharge = 50.0
)

// Params are the configured battery settings.
type Params struct {
	// ReserveSOC is the state of charge the runtime counts down to.
	ReserveSOC int
	// CapacityAh is the battery capacity for when no BMS reports one; zero
	// means unknown.
	CapacityAh float64
}

type sample struct {
	at time.Time
	// draw is what the battery gives or would give without the grid, in W.
	draw float64
	// charge is the battery charge power, in W, zero when not charging.
	charge float64
}

// Estimator keeps the recent samples of the system view.
type Estimator struct {
	mu      sync.Mutex
	samples []sample
}

// New returns an estimator without samples.
func New() *Estimator { return &Estimator{} }

// Observe takes a sample from the system view's values.
func (e *Estimator) Observe(now time.Time, values []registers.DecodedValue) {
	if e == nil {
		return
	}
	byMetric := index(values)
	load, ok := fresh(byMetric, metrics.LoadPower, now)
	if !ok {
		return
	}
	pv, _ := fresh(byMetric, metrics.PVPower, now)
	battery, hasBattery := batteryPower(byMetric, now)

	s := sample{at: now, draw: math.Max(load-pv, 0) / Efficiency}
	if hasBattery {
		s.draw = math.Max(s.draw, battery)
		if battery < 0 {
			s.charge = -battery
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if n := len(e.samples); n > 0 && now.Sub(e.samples[n-1].at) < sampleEvery {
		return
	}
	cut := 0
	for cut < len(e.samples) && now.Sub(e.samples[cut].at) > DrawWindow {
		cut++
	}
	e.samples = append(e.samples[cut:], s)
}

// Estimate returns the battery's usable energy, its runtime, and while it
// charges, its time to full, each when it can be told.
func (e *Estimator) Estimate(now time.Time, values []registers.DecodedValue, params Params) []registers.DecodedValue {
	if e == nil {
		return nil
	}
	byMetric := index(values)
	energy, ok := batteryEnergy(byMetric, now, params)
	if !ok {
		return nil
	}
	out := []registers.DecodedValue{number(metrics.BatteryUsableEnergy, energy.usable/1000, 2, energy.at)}

	e.mu.Lock()
	draw, drawOK := e.average(now, DrawWindow, func(s sample) (float64, bool) { return s.draw, true })
	charge, chargeOK := e.average(now, ChargeWindow, func(s sample) (float64, bool) { return s.charge, s.charge > 0 })
	charging := len(e.samples) > 0 && e.samples[len(e.samples)-1].charge >= minCharge
	e.mu.Unlock()

	if drawOK && draw >= minDraw {
		out = append(out, number(metrics.BatteryRuntime, energy.usable/draw*60, 0, now))
	}
	if charging && chargeOK && charge >= minCharge {
		out = append(out, number(metrics.BatteryTimeToFull, energy.toFull/charge*60, 0, now))
	}
	return out
}

// average returns the mean of the samples in the window that pick takes,
// when the window has samples over at least MinCoverage.
func (e *Estimator) average(now time.Time, window time.Duration, pick func(sample) (float64, bool)) (float64, bool) {
	var sum float64
	var count int
	var first time.Time
	for _, s := range e.samples {
		if now.Sub(s.at) > window {
			continue
		}
		if first.IsZero() {
			first = s.at
		}
		if v, ok := pick(s); ok {
			sum += v
			count++
		}
	}
	if count == 0 || now.Sub(first) < MinCoverage {
		return 0, false
	}
	return sum / float64(count), true
}

// energy is the battery energy, in Wh.
type energy struct {
	usable, toFull float64
	at             time.Time
}

// batteryEnergy returns the energy above the reserve and the energy missing
// to full. The capacities the BMSes report come first; without them the
// state of charge and the configured capacity.
func batteryEnergy(byMetric map[string]registers.DecodedValue, now time.Time, params Params) (energy, bool) {
	voltage, ok := fresh(byMetric, metrics.BatteryVoltage, now)
	if !ok || voltage <= 0 {
		return energy{}, false
	}
	reserve := float64(params.ReserveSOC) / 100
	remaining, okRemaining := fresh(byMetric, metrics.BatteryRemainingCapacity, now)
	full, okFull := fresh(byMetric, metrics.BatteryFullCapacity, now)
	if !okRemaining || !okFull || full <= 0 {
		soc, okSOC := fresh(byMetric, metrics.BatterySOC, now)
		if !okSOC || params.CapacityAh <= 0 {
			return energy{}, false
		}
		full = params.CapacityAh
		remaining = full * math.Min(math.Max(soc, 0), 100) / 100
	}
	remaining = math.Min(remaining, full)
	return energy{
		usable: math.Max(remaining-full*reserve, 0) * voltage,
		toFull: math.Max(full-remaining, 0) * voltage,
		at:     byMetric[metrics.BatteryVoltage].UpdatedAt,
	}, true
}

// batteryPower is the battery power, or the current times the voltage when
// only those are reported; positive while discharging.
func batteryPower(byMetric map[string]registers.DecodedValue, now time.Time) (float64, bool) {
	if power, ok := fresh(byMetric, metrics.BatteryPower, now); ok {
		return power, true
	}
	current, okCurrent := fresh(byMetric, metrics.BatteryCurrent, now)
	voltage, okVoltage := fresh(byMetric, metrics.BatteryVoltage, now)
	if !okCurrent || !okVoltage {
		return 0, false
	}
	return current * voltage, true
}

func index(values []registers.DecodedValue) map[string]registers.DecodedValue {
	out := make(map[string]registers.DecodedValue, len(values))
	for _, value := range values {
		if value.Canonical != "" {
			out[value.Canonical] = value
		}
	}
	return out
}

// fresh returns a metric's number when it is recent.
func fresh(byMetric map[string]registers.DecodedValue, metric string, now time.Time) (float64, bool) {
	value, ok := byMetric[metric]
	if !ok || now.Sub(value.UpdatedAt) > staleAfter {
		return 0, false
	}
	number, ok := value.Float()
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	return number, true
}

func number(metric string, v float64, places int, at time.Time) registers.DecodedValue {
	spec, _ := metrics.Lookup(metric)
	pow := math.Pow10(places)
	rounded := math.Round(v*pow) / pow
	value := registers.DecodedValue{
		ID:        metric,
		Canonical: metric,
		Name:      spec.Description,
		Group:     registers.GroupFast,
		Component: "sensor",
		Synthetic: true,
		Unit:      spec.Unit,
		UpdatedAt: at,
		Value:     rounded,
		Rendered:  strconv.FormatFloat(rounded, 'f', places, 64),
	}
	if places == 0 {
		value.Value = int64(rounded)
		value.Raw = int64(rounded)
	}
	return value
}
