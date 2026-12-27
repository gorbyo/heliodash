// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"fmt"

	"github.com/gorbyo/heliodash/internal/driver"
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
