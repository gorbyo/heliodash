// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// FaultPoint is a point that reports a fault while it is not zero, or, with
// Bits, while one of these bits is set.
type FaultPoint struct {
	Point string `yaml:"point"`
	Bits  []int  `yaml:"bits,omitempty,flow"`
}

func checkFaults(faults []FaultPoint, catalog []registers.Register) error {
	for _, fault := range faults {
		point, ok := registers.FindByID(catalog, fault.Point)
		if !ok {
			return fmt.Errorf("faults: the profile has no point %q", fault.Point)
		}
		for _, bit := range fault.Bits {
			if _, ok := point.Bits[bit]; !ok {
				return fmt.Errorf("faults: %s names no bit %d", fault.Point, bit)
			}
		}
	}
	return nil
}

var _ driver.FaultReporter = (*Driver)(nil)

// Faults returns the faults the device reports now, by their codes or the
// names of their bits; known is false when the profile names no fault
// points or one has no value yet.
func (d *Driver) Faults(t driver.Telemetry) (faults []string, known bool) {
	for _, fault := range d.profile.Faults {
		value, ok := t.Value(fault.Point)
		if !ok {
			return nil, false
		}
		if len(fault.Bits) == 0 {
			if value.Raw != 0 {
				faults = append(faults, fault.Point+" "+strconv.FormatInt(value.Raw, 10))
			}
			continue
		}
		point, _ := registers.FindByID(d.profile.Catalog, fault.Point)
		for _, bit := range fault.Bits {
			if name := point.Bits[bit]; value.Raw&(1<<bit) != 0 && !slices.Contains(faults, name) {
				faults = append(faults, name)
			}
		}
	}
	return faults, len(d.profile.Faults) > 0
}
