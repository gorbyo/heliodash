// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"math"
	"regexp"
	"strconv"
	"time"

	"github.com/gorbyo/heliodash/internal/batterybalance"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

const (
	// designCapacityPoint is the point with the capacity a battery was made
	// with.
	designCapacityPoint = "battery_design_capacity"
	// firstMaxSize is how much larger than the others the first battery may
	// come out: with twice the size, another battery is missing among them.
	firstMaxSize = 1.5
	// firstCurrentSkew is how far apart the group and the other batteries may
	// be read for their currents to be taken from each other.
	firstCurrentSkew = time.Minute
)

// firstOwnPoint matches what the group reports of its first battery alone.
var firstOwnPoint = regexp.MustCompile(`^cell_(\d+_voltage|temperature_\d+)$`)

// FirstBattery returns the values of a group's first battery, which cannot be
// read on its own; ok is false for other devices, and while the batteries read
// leave more or less than one.
func (a *App) FirstBattery(groupID string) ([]registers.DecodedValue, bool) {
	cfg := a.GetConfig()
	return a.firstBattery(time.Now(), cfg, groupID, balanceStaleAfter(cfg))
}

func (a *App) firstBattery(now time.Time, cfg config.Config, groupID string, staleAfter time.Duration) ([]registers.DecodedValue, bool) {
	drv := a.DeviceDriver(groupID)
	if drv == nil || !drv.Info().FirstIsRemainder {
		return nil, false
	}
	var others []state.Snapshot
	for _, dev := range cfg.Devices {
		if dev.PartOf == groupID {
			snapshot, _ := a.DeviceSnapshot(dev.ID)
			others = append(others, snapshot)
		}
	}
	group, _ := a.DeviceSnapshot(groupID)
	if !leavesOneBattery(group, others) {
		return nil, false
	}
	return remainingBattery(now, group, others, staleAfter), true
}

// firstBatteryReading is the first battery for the balance, named by the
// group's ID. It answers as long as the group does: a silence of another
// battery is not its.
func (a *App) firstBatteryReading(now time.Time, cfg config.Config, groupID string, staleAfter time.Duration) (batterybalance.Reading, bool) {
	values, ok := a.firstBattery(now, cfg, groupID, staleAfter)
	if !ok {
		return batterybalance.Reading{}, false
	}
	group, _ := a.DeviceSnapshot(groupID)
	reading := balanceReading(now, groupID, state.Snapshot{Telemetry: values}, staleAfter)
	reading.Answers = balanceReading(now, groupID, group, staleAfter).Answers
	return reading, true
}

// leavesOneBattery reports whether the others leave about one battery of the
// group. The capacities by design do not change, so old ones will do.
func leavesOneBattery(group state.Snapshot, others []state.Snapshot) bool {
	left, ok := numberAt(group, designCapacityPoint)
	largest := 0.0
	for _, other := range others {
		size, known := numberAt(other, designCapacityPoint)
		ok = ok && known
		left -= size
		largest = max(largest, size)
	}
	return ok && largest > 0 && left > 0 && left <= firstMaxSize*largest
}

func numberAt(snapshot state.Snapshot, id string) (float64, bool) {
	value, ok := snapshot.Value(id)
	if !ok {
		return 0, false
	}
	return value.Float()
}

// remainingBattery works out what the others leave of the group. Values that
// are not fresh are left out.
func remainingBattery(now time.Time, group state.Snapshot, others []state.Snapshot, staleAfter time.Duration) []registers.DecodedValue {
	var out []registers.DecodedValue
	fresh := func(value registers.DecodedValue) bool { return now.Sub(value.UpdatedAt) <= staleAfter }

	// less takes the others' values off the group's.
	less := func(group registers.DecodedValue, find func(state.Snapshot) (registers.DecodedValue, bool), skew time.Duration) (registers.DecodedValue, bool) {
		left, ok := group.Float()
		if !ok || !fresh(group) {
			return registers.DecodedValue{}, false
		}
		for _, other := range others {
			value, ok := find(other)
			number, isNumber := value.Float()
			if !ok || !isNumber || !fresh(value) || group.UpdatedAt.Sub(value.UpdatedAt).Abs() > skew {
				return registers.DecodedValue{}, false
			}
			left -= number
			if value.UpdatedAt.Before(group.UpdatedAt) {
				group.UpdatedAt = value.UpdatedAt
			}
		}
		return withNumber(group, left, 2), true
	}
	remainder := func(metric string, skew time.Duration) (registers.DecodedValue, bool) {
		value, ok := group.Canonical(metric)
		if !ok {
			return value, false
		}
		return less(value, func(s state.Snapshot) (registers.DecodedValue, bool) { return s.Canonical(metric) }, skew)
	}
	// percent gives a part of a whole the look of one of the group's points.
	// The BMS cuts the fraction off.
	percent := func(metric string, part, whole registers.DecodedValue) {
		look, ok := group.Canonical(metric)
		a, _ := part.Float()
		b, _ := whole.Float()
		if !ok || b <= 0 || a < 0 {
			return
		}
		look.UpdatedAt = part.UpdatedAt
		out = append(out, withNumber(look, min(math.Floor(a/b*100+1e-9), 100), 0))
	}

	if current, ok := remainder(metrics.BatteryCurrent, firstCurrentSkew); ok {
		out = append(out, current)
	}
	full, fullKnown := remainder(metrics.BatteryFullCapacity, staleAfter)
	if fullKnown {
		out = append(out, full)
	}
	if remaining, ok := remainder(metrics.BatteryRemainingCapacity, staleAfter); ok {
		out = append(out, remaining)
		if fullKnown {
			percent(metrics.BatterySOC, remaining, full)
		}
	}
	if design, ok := group.Value(designCapacityPoint); ok && fullKnown {
		if design, ok := less(design, func(s state.Snapshot) (registers.DecodedValue, bool) { return s.Value(designCapacityPoint) }, staleAfter); ok {
			percent(metrics.BatterySOH, full, design)
		}
	}
	for _, value := range group.Telemetry {
		// Side by side, the batteries share the voltage.
		own := value.Canonical == metrics.BatteryVoltage || value.Canonical == metrics.BatteryTemperature || firstOwnPoint.MatchString(value.ID)
		if own && fresh(value) {
			out = append(out, value)
		}
	}
	return out
}

// withNumber returns the value with another number.
func withNumber(value registers.DecodedValue, number float64, digits int) registers.DecodedValue {
	value.Rendered = strconv.FormatFloat(number, 'f', digits, 64)
	value.Value, _ = strconv.ParseFloat(value.Rendered, 64)
	value.Raw, value.RawWords = 0, nil
	return value
}
