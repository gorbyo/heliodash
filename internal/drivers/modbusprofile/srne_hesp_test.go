// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"math"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// TestHESPReadsEitherPhase gives the one AC phase as phase A, then as C.
func TestHESPReadsEitherPhase(t *testing.T) {
	exporting := int16(-1200)
	common := map[uint16]uint16{0x0100: 80, 0x0101: 532, 0x0109: 900, 0x0111: 600}
	for phase, words := range map[string]map[uint16]uint16{
		"A": {0x0213: 2301, 0x0214: 52, 0x023A: uint16(exporting), 0x0216: 2299, 0x0219: 13, 0x021B: 300, 0x021C: 320},
		"C": {0x022B: 2301, 0x0239: 52, 0x023C: uint16(exporting), 0x022D: 2299, 0x0231: 13, 0x0233: 300, 0x0235: 320},
	} {
		for address, word := range common {
			words[address] = word
		}
		got := deyeValues(t, "srne/hesp", words)
		for id, want := range map[string]float64{
			"grid_voltage": 230.1, "grid_current": 5.2, "grid_power": -1200, "inverter_voltage": 229.9,
			"load_current": 1.3, "load_power": 300, "load_apparent_power": 320,
			"battery_voltage": 53.2, "battery_soc": 80, "pv_power": 1500,
		} {
			if value, ok := got[id]; !ok || math.Abs(value-want) > 1e-6 {
				t.Errorf("phase %s: %s = %v, want %v", phase, id, value, want)
			}
		}
	}
}

func TestHESPOnlyReads(t *testing.T) {
	drv, err := OpenDevice("srne/hesp")
	if err != nil {
		t.Fatal(err)
	}
	for _, reg := range drv.Catalog() {
		if reg.Writable || reg.WriteOnly {
			t.Errorf("%s can be written", reg.ID)
		}
	}
	if driver.HasFeature(drv, driver.FeatureClock) || driver.HasFeature(drv, driver.FeatureStormCharge) {
		t.Error("the clock and the storm charge write")
	}
}

// TestHESPSH3ShowsTheModeItDoesNotSet: mode 3 is read and named, not written.
func TestHESPSH3ShowsTheModeItDoesNotSet(t *testing.T) {
	drv, err := OpenDevice("srne/hesp_sh3")
	if err != nil {
		t.Fatal(err)
	}
	mode, _ := registers.FindByID(drv.Catalog(), "grid_operating_mode")
	if mode.Enum[3] == "" {
		t.Fatal("mode 3 has no name")
	}
	if _, err := mode.EncodeWrite("3"); err == nil {
		t.Error("mode 3 was accepted")
	}
	if raw, err := mode.EncodeWrite("2"); err != nil || raw != 2 {
		t.Errorf("mode 2: %d, %v", raw, err)
	}
}

// TestHESPVoltageSettingsAreFor48V: raw 141 is 14.1 V for the protocol's 12 V
// battery.
func TestHESPVoltageSettingsAreFor48V(t *testing.T) {
	for _, profile := range []string{"srne/hesp", "srne/hesp_sh3"} {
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
