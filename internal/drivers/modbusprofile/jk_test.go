// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"testing"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// TestJKBMSDecodes decodes made-up values at the addresses of Jikong's
// document: 53.12 V, charging at 25 A, balancing by discharge at 87 %.
func TestJKBMSDecodes(t *testing.T) {
	drv, err := OpenDevice("jk/pb")
	if err != nil {
		t.Fatal(err)
	}
	if driver.KindOf(drv) != driver.KindBattery {
		t.Fatalf("kind = %q, want battery", driver.KindOf(drv))
	}
	expectRendered(t, decodeAll(t, drv, map[uint16]uint16{
		0x1291: 53120,
		0x1299: 25000,
		0x12A6: 2<<8 | 87,
		0x12A9: 27000,
		0x12AD: 31000,
		0x12B1: 42,
		0x12B8: 99<<8 | 1,
		0x129C: uint16(0x10000 - 52), // -5.2 °C
		0x12A0: 1 << 5,               // bit 21
		0x12A1: 1 << 4,
		0x121E: 3321,
	}), map[string]string{
		"battery_voltage":            "53.12",
		"battery_current":            "-25.00",
		"battery_soc":                "87",
		"battery_soh":                "99",
		"battery_remaining_capacity": "27.0",
		"battery_full_capacity":      "31.0",
		"battery_cycles":             "42",
		"battery_temperature_1":      "-5.2",
		"bms_alarms":                 "Cell overvoltage, Battery over temperature",
		"cell_16_voltage":            "3.321",
	})
}

// TestJKBMSReadsPointByPoint: the BMS counts addresses in bytes, so a read
// over two points would take the second from a wrong place.
func TestJKBMSReadsPointByPoint(t *testing.T) {
	drv, err := OpenDevice("jk/pb")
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
			if len(read.Registers) != 1 {
				t.Errorf("a read at 0x%04X takes %d points", read.Start, len(read.Registers))
			}
		}
	}
}
