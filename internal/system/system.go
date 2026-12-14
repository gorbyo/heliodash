// Package system combines the canonical metrics of several devices into one
// view of the installation: PV and battery from the inverters, the grid from
// a meter, and so on.
package system

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/metrics"
	"github.com/gorbyo/solargo/internal/registers"
)

// Device is one device's latest telemetry.
type Device struct {
	ID        string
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

// Combine returns the system value of every canonical metric that at least
// one source device reports. A part's sources are the devices listed for it
// in sources, or every device when the list is empty. Powers, currents and
// energies are summed; levels are averaged. Each value is marked synthetic
// and carries the metric ID as both its ID and canonical metric.
func Combine(devices []Device, sources config.SystemConfig) []registers.DecodedValue {
	allowed := map[Part]map[string]bool{
		PartGrid:    set(sources.Grid),
		PartPV:      set(sources.PV),
		PartBattery: set(sources.Battery),
		PartLoad:    set(sources.Load),
	}

	type contribution struct {
		value    float64
		decimals int
		name     string
		at       time.Time
	}
	byMetric := map[string][]contribution{}
	for _, device := range devices {
		for _, value := range device.Telemetry {
			part := PartOf(value.Canonical)
			if part == "" {
				continue
			}
			if only := allowed[part]; only != nil && !only[device.ID] {
				continue
			}
			number, ok := value.Float()
			if !ok {
				continue
			}
			byMetric[value.Canonical] = append(byMetric[value.Canonical], contribution{
				value: number, decimals: decimals(value.Rendered), name: value.Name, at: value.UpdatedAt,
			})
		}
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
		var total float64
		var places int
		var latest time.Time
		for _, c := range parts {
			total += c.value
			places = max(places, c.decimals)
			if c.at.After(latest) {
				latest = c.at
			}
		}
		if averaged[spec.Unit] {
			total /= float64(len(parts))
		}
		name := parts[0].name
		if len(parts) > 1 || name == "" {
			name = spec.Description
		}
		out = append(out, numberValue(spec, name, total, places, latest))
	}
	return out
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
