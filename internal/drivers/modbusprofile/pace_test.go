// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"testing"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// TestPACEBMSDecodes decodes made-up values at the addresses of PACE's
// document: 53.12 V, charging at 25 A, 87 %.
func TestPACEBMSDecodes(t *testing.T) {
	drv, err := OpenDevice("pace/bms")
	if err != nil {
		t.Fatal(err)
	}
	if driver.KindOf(drv) != driver.KindBattery {
		t.Fatalf("kind = %q, want battery", driver.KindOf(drv))
	}
	expectRendered(t, decodeAll(t, drv, map[uint16]uint16{
		0:  2500,
		1:  5312,
		2:  87,
		3:  99,
		4:  8700,
		5:  10000,
		7:  42,
		9:  1<<0 | 1<<15,
		10: 1 << 12,
		11: 1<<8 | 1<<10,
		15: 3320,
		30: 3321,
		31: uint16(0x10000 - 52),
		35: 315,
	}), map[string]string{
		"battery_current":            "-25.00",
		"battery_voltage":            "53.12",
		"battery_soc":                "87",
		"battery_soh":                "99",
		"battery_remaining_capacity": "87.00",
		"battery_full_capacity":      "100.00",
		"battery_cycles":             "42",
		"bms_warnings":               "Cell overvoltage, SOC low",
		"bms_protections":            "MOSFET high temperature",
		"bms_status":                 "Charging, Charge MOSFET on",
		"cell_1_voltage":             "3.320",
		"cell_16_voltage":            "3.321",
		"cell_temperature_1":         "-5.2",
		"mosfet_temperature":         "31.5",
	})
}

// TestPACEBMSReadsOnlyItsRegisters: PACE's document reserves 8, 13, 14 and
// everything from 37 to 59, and a BMS may refuse a read that touches them.
func TestPACEBMSReadsOnlyItsRegisters(t *testing.T) {
	drv, err := OpenDevice("pace/bms")
	if err != nil {
		t.Fatal(err)
	}
	for _, reg := range drv.Catalog() {
		if reg.Writable {
			t.Errorf("%s is writable", reg.ID)
		}
	}
	for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
		for _, read := range driver.ReadPlan(drv, group) {
			for address := read.Start; address < read.Start+read.Count; address++ {
				if address == 8 || address == 13 || address == 14 || address > 36 {
					t.Errorf("a read at %d/%d touches the reserved register %d", read.Start, read.Count, address)
				}
			}
		}
	}
}
