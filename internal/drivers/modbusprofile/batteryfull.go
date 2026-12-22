// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"fmt"
	"slices"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// BatteryFull names an enum point and the values it takes once the device
// has charged the battery full, such as a charge stage of Float.
type BatteryFull struct {
	Point  string   `yaml:"point"`
	Values []string `yaml:"values"`
}

func checkBatteryFull(full *BatteryFull, catalog []registers.Register) error {
	if full == nil {
		return nil
	}
	point, ok := registers.FindByID(catalog, full.Point)
	if !ok {
		return fmt.Errorf("battery_full: the profile has no point %q", full.Point)
	}
	if len(point.Enum) == 0 {
		return fmt.Errorf("battery_full: %s must be an enum point", full.Point)
	}
	if len(full.Values) == 0 {
		return fmt.Errorf("battery_full: values must name at least one value of %s", full.Point)
	}
	for _, value := range full.Values {
		found := false
		for _, label := range point.Enum {
			found = found || label == value
		}
		if !found {
			return fmt.Errorf("battery_full: %s has no value %q", full.Point, value)
		}
	}
	return nil
}

var _ driver.BatteryFullReporter = (*Driver)(nil)

// BatteryFull reports whether the device says it has charged the battery
// full; known is false when the profile cannot tell or the point has no
// value yet.
func (d *Driver) BatteryFull(t driver.Telemetry) (full, known bool) {
	spec := d.profile.BatteryFull
	if spec == nil {
		return false, false
	}
	value, ok := t.Value(spec.Point)
	if !ok {
		return false, false
	}
	label, ok := value.Value.(string)
	if !ok {
		label = value.Rendered
	}
	return slices.Contains(spec.Values, label), true
}
