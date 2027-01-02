// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package batterygroup makes one battery out of several parallel ones, for
// batteries whose BMSes do not report their group: linked ones that are only
// listened to, or each with a cable of its own.
package batterygroup

import (
	"strings"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/system"
)

// Driver describes the group as a device. Its points are those of its
// batteries that make sense for all of them, under the same IDs, so that Home
// Assistant sees what it would of a group that a BMS reports.
type Driver struct {
	info    driver.Info
	catalog []registers.Register
}

// New returns the driver of a group of batteries like battery.
func New(battery driver.Driver) *Driver {
	info := battery.Info()
	info.Model += " (group)"
	info.Members = battery.Profile()
	d := &Driver{info: info}
	for _, reg := range battery.Catalog() {
		if system.PartOf(reg.Canonical) != system.PartBattery && extreme(reg) == nil {
			continue
		}
		// The state store takes only points that are not derived by itself.
		reg.Synthetic = false
		reg.Address = 0
		d.catalog = append(d.catalog, reg)
	}
	return d
}

// Name implements driver.Driver.
func (d *Driver) Name() string { return "group" }

// Profile implements driver.Driver.
func (d *Driver) Profile() string { return config.BatteryGroupProfile }

// Info implements driver.Driver.
func (d *Driver) Info() driver.Info { return d.info }

// Catalog implements driver.Driver.
func (d *Driver) Catalog() []registers.Register { return d.catalog }

// CriticalFastIDs implements driver.Driver.
func (d *Driver) CriticalFastIDs() []string { return nil }

// Features implements driver.Driver.
func (d *Driver) Features() []driver.Feature { return nil }

// extreme returns how to choose between two values of a point that has no
// canonical metric but is the highest or the lowest of a battery, such as the
// temperature of its cells; nil for other points.
func extreme(reg registers.Register) func(a, b float64) bool {
	switch {
	case reg.Canonical != "":
		return nil
	case strings.HasSuffix(reg.ID, "_max"):
		return func(a, b float64) bool { return a > b }
	case strings.HasSuffix(reg.ID, "_min"):
		return func(a, b float64) bool { return a < b }
	}
	return nil
}

// Values computes the group's points from the telemetry of all its
// batteries, by the rules of the system view: currents, powers and capacities
// are summed, the charge is weighted by capacity. A point that one of the
// batteries does not have is left out, as a sum without it would be wrong.
func (d *Driver) Values(batteries [][]registers.DecodedValue) []registers.DecodedValue {
	if len(batteries) == 0 {
		return nil
	}
	devices := make([]system.Device, len(batteries))
	count := map[string]int{}
	for i, telemetry := range batteries {
		devices[i] = system.Device{Battery: true, ID: string(rune('a' + i)), Telemetry: telemetry}
		for _, value := range telemetry {
			if _, ok := value.Float(); ok && value.Canonical != "" {
				count[value.Canonical]++
			}
		}
	}
	combined := map[string]registers.DecodedValue{}
	for _, value := range system.Combine(devices, config.SystemConfig{BatteryMode: config.BatteryModeCustom}) {
		if count[value.Canonical] == len(batteries) {
			combined[value.Canonical] = value
		}
	}

	out := make([]registers.DecodedValue, 0, len(d.catalog))
	for _, reg := range d.catalog {
		value, ok := combined[reg.Canonical]
		if better := extreme(reg); better != nil {
			value, ok = pick(batteries, reg.ID, better)
		}
		if !ok {
			continue
		}
		made := reg.Synthesize(value.Value, value.Rendered, value.UpdatedAt)
		made.Raw = value.Raw
		made.Synthetic = true
		out = append(out, made)
	}
	return out
}

// pick returns the best of the batteries' values of the point id.
func pick(batteries [][]registers.DecodedValue, id string, better func(a, b float64) bool) (best registers.DecodedValue, ok bool) {
	var top float64
	for i, telemetry := range batteries {
		found := false
		for _, value := range telemetry {
			number, isNumber := value.Float()
			if value.ID != id || !isNumber {
				continue
			}
			found = true
			if i == 0 || better(number, top) {
				best, top = value, number
			}
		}
		if !found {
			return registers.DecodedValue{}, false
		}
	}
	return best, true
}
