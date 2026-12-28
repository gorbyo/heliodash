// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"fmt"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// checkBatteryReadOnly refuses a battery profile that can write. The BMS is
// what protects the cells, so HelioDash never changes its settings, whoever
// wrote the profile.
func (m merged) checkBatteryReadOnly(kind driver.Kind) error {
	if kind != driver.KindBattery {
		return nil
	}
	for _, reg := range m.catalog {
		if reg.Writable || reg.WriteOnly {
			return fmt.Errorf("point %s: a battery is only read, drop writable", reg.ID)
		}
	}
	if len(m.writePrepare) > 0 || m.clock != nil || m.gridCharge != nil {
		return fmt.Errorf("a battery is only read: drop write_prepare, clock and grid_charge")
	}
	return nil
}

// dropWrites leaves a profile that only reads: settings are shown, buttons go,
// and so does what changes the device by itself, the clock and the grid charge.
func (m *merged) dropWrites() {
	drift := ""
	if m.clock != nil {
		drift = m.clock.DriftPoint
	}
	catalog := make([]registers.Register, 0, len(m.catalog))
	for _, reg := range m.catalog {
		if reg.WriteOnly || drift != "" && reg.ID == drift {
			continue
		}
		reg.Writable = false
		reg.WriteMin, reg.WriteMax, reg.WriteStep, reg.InputStep = 0, 0, 0, 0
		reg.ButtonClass, reg.AlsoChanges = "", nil
		catalog = append(catalog, reg)
	}
	m.catalog = catalog
	m.writePrepare, m.writeRules, m.writeConditions = nil, nil, nil
	m.clock, m.gridCharge = nil, nil
}
