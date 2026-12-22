// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

// Package system combines the canonical metrics of several devices into one
// view of the installation: PV and battery from the inverters, the grid from
// a meter, and so on.
package system

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// Device is one device's latest telemetry.
type Device struct {
	ID string
	// Battery marks a battery device, such as a BMS. In the standard battery
	// mode the battery comes from the other devices, in the custom mode
	// from these.
	Battery   bool
	Telemetry []registers.DecodedValue
}

// Part names the part of the installation a metric describes.
type Part string

const (
	PartGrid    Part = "grid"
	PartPV      Part = "pv"
	PartBattery Part = "battery"
	PartLoad    Part = "load"
)

// PartOf returns the part of a canonical metric, or "" for metrics that are
// not combined across devices, such as inverter output or derived totals.
func PartOf(metric string) Part {
	switch {
	case strings.HasPrefix(metric, "grid_"):
		return PartGrid
	case strings.HasPrefix(metric, "pv"):
		return PartPV
	case strings.HasPrefix(metric, "battery_"):
		return PartBattery
	case strings.HasPrefix(metric, "load_"):
		return PartLoad
	default:
		return ""
	}
}

// averaged lists the units whose values are averaged rather than summed:
// levels such as voltage, frequency, state of charge and temperature.
var averaged = map[string]bool{"V": true, "Hz": true, "%": true, "°C": true}

// skipsIdle reports whether an average leaves out the devices that read 0
// for the metric: a PV input voltage of 0 means nothing is connected to that
// input or it is dark, so it says nothing about the strings that deliver.
func skipsIdle(spec metrics.Spec) bool {
	return PartOf(spec.ID) == PartPV && spec.Unit == "V"
}

// combineRule is how the values of several devices make the system value.
type combineRule int

const (
	ruleSum combineRule = iota
	ruleAverage
	ruleMax
	ruleMin
)

func ruleFor(spec metrics.Spec) combineRule {
	switch spec.ID {
	case metrics.BatteryCellVoltageMax:
		return ruleMax
	case metrics.BatteryCellVoltageMin:
		return ruleMin
	case metrics.BatteryCycles:
		return ruleAverage
	}
	if averaged[spec.Unit] {
		return ruleAverage
	}
	return ruleSum
}

// isSource reports whether a device supplies a part of the system view.
func isSource(device Device, part Part, sources config.SystemConfig, allowed map[string]bool) bool {
	if allowed != nil {
		return allowed[device.ID]
	}
	if part != PartBattery {
		return true
	}
	if sources.BatteryModeOrDefault() == config.BatteryModeCustom {
		return device.Battery
	}
	return !device.Battery
}

// Combine returns the system value of every canonical metric that at least
// one source device reports. A part's sources are the devices listed for it
// in sources, or every device when the list is empty; for the battery, an
// empty list means the battery devices in the custom battery mode and the
// other devices in the standard mode.
//
// Powers, currents, energies and capacities are summed; levels are averaged,
// the battery state of charge weighted by each device's full capacity when
// every source reports one, and a PV input voltage over the inputs that read
// more than 0; the highest and lowest cell voltages are the
// extremes. Each value is marked synthetic and carries the metric ID as both
// its ID and canonical metric.
func Combine(devices []Device, sources config.SystemConfig) []registers.DecodedValue {
	allowed := map[Part]map[string]bool{
		PartGrid:    set(sources.Grid),
		PartPV:      set(sources.PV),
		PartBattery: set(sources.Battery),
		PartLoad:    set(sources.Load),
	}

	type contribution struct {
		device   string
		value    float64
		decimals int
		name     string
		at       time.Time
	}
	byMetric := map[string][]contribution{}
	for _, device := range devices {
		for _, value := range device.Telemetry {
			part := PartOf(value.Canonical)
			if part == "" || !isSource(device, part, sources, allowed[part]) {
				continue
			}
			number, ok := value.Float()
			if !ok {
				continue
			}
			byMetric[value.Canonical] = append(byMetric[value.Canonical], contribution{
				device: device.ID, value: number, decimals: decimals(value.Rendered), name: value.Name, at: value.UpdatedAt,
			})
		}
	}

	capacity := map[string]float64{}
	for _, c := range byMetric[metrics.BatteryFullCapacity] {
		capacity[c.device] = c.value
	}

	ids := make([]string, 0, len(byMetric))
	for id := range byMetric {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	out := make([]registers.DecodedValue, 0, len(ids))
	for _, id := range ids {
		spec, ok := metrics.Lookup(id)
		if !ok {
			continue
		}
		parts := byMetric[id]
		if skipsIdle(spec) {
			active := slices.DeleteFunc(slices.Clone(parts), func(c contribution) bool { return c.value == 0 })
			if len(active) > 0 {
				parts = active
			}
		}
		var places int
		var latest time.Time
		values := make([]float64, len(parts))
		weights := make([]float64, len(parts))
		weighted := id == metrics.BatterySOC
		for i, c := range parts {
			values[i] = c.value
			places = max(places, c.decimals)
			if c.at.After(latest) {
				latest = c.at
			}
			weights[i] = 1
			if weighted {
				if full := capacity[c.device]; full > 0 {
					weights[i] = full
				} else {
					weighted = false
				}
			}
		}
		if !weighted {
			for i := range weights {
				weights[i] = 1
			}
		}
		name := parts[0].name
		if len(parts) > 1 || name == "" {
			name = spec.Description
		}
		out = append(out, numberValue(spec, name, combine(ruleFor(spec), values, weights), places, latest))
	}
	return out
}

func combine(rule combineRule, values, weights []float64) float64 {
	switch rule {
	case ruleMax:
		return slices.Max(values)
	case ruleMin:
		return slices.Min(values)
	case ruleAverage:
		var total, weight float64
		for i, v := range values {
			total += v * weights[i]
			weight += weights[i]
		}
		return total / weight
	default:
		var total float64
		for _, v := range values {
			total += v
		}
		return total
	}
}

func numberValue(spec metrics.Spec, name string, number float64, places int, at time.Time) registers.DecodedValue {
	value := registers.DecodedValue{
		ID:        spec.ID,
		Canonical: spec.ID,
		Name:      name,
		Group:     registers.GroupFast,
		Component: "sensor",
		Synthetic: true,
		Unit:      spec.Unit,
		UpdatedAt: at,
	}
	if places == 0 {
		rounded := int64(math.Round(number))
		value.Value, value.Raw, value.Rendered = rounded, rounded, strconv.FormatInt(rounded, 10)
		return value
	}
	pow := math.Pow10(places)
	rounded := math.Round(number*pow) / pow
	value.Value, value.Rendered = rounded, strconv.FormatFloat(rounded, 'f', places, 64)
	return value
}

func decimals(rendered string) int {
	if i := strings.IndexByte(rendered, '.'); i >= 0 {
		return len(rendered) - i - 1
	}
	return 0
}

func set(ids []string) map[string]bool {
	if len(ids) == 0 {
		return nil
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}
