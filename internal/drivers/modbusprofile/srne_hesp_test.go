// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/registers"
)

// TestHESPVoltageSettingsAreFor48V: raw 141 is 14.1 V for the protocol's 12 V
// battery.
func TestHESPVoltageSettingsAreFor48V(t *testing.T) {
	for _, profile := range []string{"srne/hesp_sh3"} {
		drv, err := OpenDevice(profile)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"boost_charge_voltage", "float_charge_voltage", "boost_return_voltage"} {
			reg, _ := registers.FindByID(drv.Catalog(), id)
			if value, err := reg.Decode([]uint16{141}, time.Unix(0, 0)); err != nil || value.Rendered != "56.4" {
				t.Errorf("%s %s = %q, %v; want 56.4", profile, id, value.Rendered, err)
			}
		}
	}
}
