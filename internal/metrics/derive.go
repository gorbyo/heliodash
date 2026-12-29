// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package metrics

import (
	"time"

	"github.com/gorbyo/heliodash/internal/registers"
)

// Values holds the latest decoded telemetry by point ID. Derivers receive the
// store's own map and must neither keep nor modify it.
type Values map[string]registers.DecodedValue

// Deriver computes synthetic values from telemetry.
//
// Observe is called after every telemetry batch is merged and may update the
// deriver's state. Derive is called for every snapshot, possibly concurrently
// with other Derive calls but never with Observe, and must not change state.
type Deriver interface {
	Observe(current Values)
	Derive(current Values) []registers.DecodedValue
}

// rule computes one canonical metric from canonical inputs.
type rule func(in canonicalValues) (float64, time.Time, bool)

var rules = map[string]rule{
	PVPower:                 sumRule(pvStringIDs("power")...),
	GridPower:               sumRule(phaseIDs(GridPower)...),
	LoadPower:               sumRule(phaseIDs(LoadPower)...),
	BatteryPower:            batteryPowerRule,
	SystemEnergyLossesTotal: energyBalanceRule(func(input, output float64) float64 { return input - output }),
	SystemEfficiencyTotal:   energyBalanceRule(func(input, output float64) float64 { return output / input * 100 }),
}

// Derivable reports whether HelioDash can compute metric id from other
// canonical metrics, so that a synthetic point may map to it.
func Derivable(id string) bool {
	_, ok := rules[id]
	return ok
}

// NewDeriver returns a deriver for a driver catalog. For every synthetic
// point mapped to a canonical metric with a generic rule, it computes the
// metric from the canonical inputs and renders it with that point's metadata.
// extra derivers add driver-specific values.
func NewDeriver(catalog []registers.Register, extra ...Deriver) Deriver {
	outputs := make([]registers.Register, 0)
	for _, reg := range catalog {
		if !reg.Synthetic || reg.Canonical == "" {
			continue
		}
		if _, ok := rules[reg.Canonical]; ok {
			outputs = append(outputs, reg)
		}
	}
	return &engine{outputs: outputs, extra: extra}
}

type engine struct {
	outputs []registers.Register
	extra   []Deriver
}

func (e *engine) Observe(current Values) {
	for _, d := range e.extra {
		d.Observe(current)
	}
}

func (e *engine) Derive(current Values) []registers.DecodedValue {
	var extra []registers.DecodedValue
	for _, d := range e.extra {
		extra = append(extra, d.Derive(current)...)
	}

	derived := make([]registers.DecodedValue, 0, len(e.outputs)+len(extra))
	if len(e.outputs) > 0 {
		in := indexCanonical(current)
		// A driver may compute a canonical input itself, such as a grid
		// import that sums two device counters; a measured value wins.
		for _, value := range extra {
			if _, measured := in[value.Canonical]; value.Canonical != "" && !measured {
				in[value.Canonical] = value
			}
		}
		computed := make(map[string]bool, len(extra))
		for _, value := range extra {
			computed[value.ID] = true
		}
		for _, reg := range e.outputs {
			// The driver's own way to the value comes first.
			if computed[reg.ID] {
				continue
			}
			if value, updatedAt, ok := rules[reg.Canonical](in); ok {
				derived = append(derived, reg.SynthesizeNumber(value, updatedAt))
			}
		}
	}
	return append(derived, extra...)
}

// canonicalValues holds measured values by canonical ID.
type canonicalValues map[string]registers.DecodedValue

func indexCanonical(current Values) canonicalValues {
	in := make(canonicalValues, len(current))
	for _, value := range current {
		if value.Canonical != "" && !value.Synthetic {
			in[value.Canonical] = value
		}
	}
	return in
}

func (in canonicalValues) number(id string) (float64, time.Time, bool) {
	value, ok := in[id]
	if !ok {
		return 0, time.Time{}, false
	}
	number, ok := value.Float()
	return number, value.UpdatedAt, ok
}

// sumRule adds the inputs that are present; it needs at least one.
func sumRule(ids ...string) rule {
	return func(in canonicalValues) (float64, time.Time, bool) {
		total := 0.0
		found := false
		var updatedAt time.Time
		for _, id := range ids {
			number, at, ok := in.number(id)
			if !ok {
				continue
			}
			total += number
			found = true
			if at.After(updatedAt) {
				updatedAt = at
			}
		}
		return total, updatedAt, found
	}
}

func batteryPowerRule(in canonicalValues) (float64, time.Time, bool) {
	voltage, voltageAt, okVoltage := in.number(BatteryVoltage)
	current, currentAt, okCurrent := in.number(BatteryCurrent)
	if !okVoltage || !okCurrent {
		return 0, time.Time{}, false
	}
	return voltage * current, newest(voltageAt, currentAt), true
}

// energyBalanceRule compares energy into the system (PV plus import) with
// energy out of it (load plus export). It needs all four totals and a
// positive input.
func energyBalanceRule(compute func(input, output float64) float64) rule {
	return func(in canonicalValues) (float64, time.Time, bool) {
		produced, producedAt, ok1 := in.number(PVEnergyTotal)
		imported, importedAt, ok2 := in.number(GridImportEnergyTotal)
		consumed, consumedAt, ok3 := in.number(LoadEnergyTotal)
		exported, exportedAt, ok4 := in.number(GridExportEnergyTotal)
		if !ok1 || !ok2 || !ok3 || !ok4 || produced+imported <= 0 {
			return 0, time.Time{}, false
		}
		return compute(produced+imported, consumed+exported), newest(producedAt, importedAt, consumedAt, exportedAt), true
	}
}

func newest(times ...time.Time) time.Time {
	var latest time.Time
	for _, at := range times {
		if at.After(latest) {
			latest = at
		}
	}
	return latest
}

func phaseIDs(id string) []string {
	ids := make([]string, 0, MaxPhases)
	for phase := 1; phase <= MaxPhases; phase++ {
		ids = append(ids, Phase(id, phase))
	}
	return ids
}

func pvStringIDs(field string) []string {
	ids := make([]string, 0, MaxPVStrings)
	for n := 1; n <= MaxPVStrings; n++ {
		ids = append(ids, PVString(n, field))
	}
	return ids
}
