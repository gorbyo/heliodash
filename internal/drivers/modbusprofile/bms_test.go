// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// decodeAll decodes the points of a driver from a register map.
func decodeAll(t *testing.T, drv driver.Driver, words map[uint16]uint16) map[string]registers.DecodedValue {
	t.Helper()
	out := map[string]registers.DecodedValue{}
	for _, reg := range drv.Catalog() {
		if reg.Synthetic {
			continue
		}
		raw := make([]uint16, reg.Count)
		for i := range raw {
			raw[i] = words[reg.Address+uint16(i)]
		}
		value, err := reg.Decode(raw, time.Unix(0, 0))
		if err != nil {
			t.Fatalf("decode %s: %v", reg.ID, err)
		}
		out[reg.ID] = value
	}
	return out
}

func expectRendered(t *testing.T, got map[string]registers.DecodedValue, want map[string]string) {
	t.Helper()
	for id, rendered := range want {
		if got[id].Rendered != rendered {
			t.Errorf("%s = %q, want %q", id, got[id].Rendered, rendered)
		}
	}
}

// TestSeplosBMSDecodesProtocolExample decodes the PIA and PIB responses
// shown in the Seplos protocol's communication examples.
func TestSeplosBMSDecodesProtocolExample(t *testing.T) {
	drv, err := OpenDevice("seplos/bms_v3")
	if err != nil {
		t.Fatal(err)
	}
	if driver.KindOf(drv) != driver.KindBattery {
		t.Fatalf("kind = %q, want battery", driver.KindOf(drv))
	}
	words := map[uint16]uint16{}
	pia := []uint16{0x14A1, 0x0000, 0x4E20, 0x4E20, 0x0000, 0x03E8, 0x03E8, 0x0000, 0x0CE4, 0x0B80,
		0x0CE6, 0x0CE4, 0x0B82, 0x0B7F, 0x0000, 0x00B4, 0x00B4, 0x03E8}
	for i, w := range pia {
		words[0x1000+uint16(i)] = w
	}
	pib := []uint16{0x0CE6, 0x0CE4, 0x0CE5, 0x0CE4, 0x0CE4, 0x0CE5, 0x0CE5, 0x0CE4,
		0x0CE4, 0x0CE4, 0x0CE5, 0x0CE5, 0x0CE4, 0x0CE5, 0x0CE4, 0x0CE4,
		0x0B81, 0x0B82, 0x0B7F, 0x0B7F, 0x0AAB, 0x0AAB, 0x0AAB, 0x0AAB, 0x0B91, 0x0B83}
	for i, w := range pib {
		words[0x1100+uint16(i)] = w
	}
	// A charging current of 12.34 A, positive on the BMS.
	words[0x1001] = 1234

	expectRendered(t, decodeAll(t, drv, words), map[string]string{
		"battery_voltage":            "52.81",
		"battery_current":            "-12.34",
		"battery_remaining_capacity": "200.00",
		"battery_full_capacity":      "200.00",
		"battery_soc":                "100.0",
		"battery_soh":                "100.0",
		"battery_temperature":        "21.3",
		"cell_voltage_max":           "3.302",
		"cell_voltage_min":           "3.300",
		"cell_temperature_max":       "21.5",
		"charge_current_limit":       "180",
		"cell_1_voltage":             "3.302",
		"cell_temperature_1":         "21.4",
		"environment_temperature":    "23.0",
		"power_temperature":          "21.6",
	})
}

func TestRFNBMSDecodes(t *testing.T) {
	drv, err := OpenDevice("rfn/bms")
	if err != nil {
		t.Fatal(err)
	}
	if driver.KindOf(drv) != driver.KindBattery {
		t.Fatalf("kind = %q, want battery", driver.KindOf(drv))
	}
	words := map[uint16]uint16{
		0:  uint16(0x10000 - 2500), // -25.00 A on the BMS: discharging
		1:  5312,
		2:  87,
		3:  99,
		4:  8700,
		5:  10000,
		7:  42,
		11: 1<<9 | 1<<10 | 1<<11,
		15: 3321,
		31: uint16(0x10000 - 52), // -5.2 °C
		38: 1000,
	}
	expectRendered(t, decodeAll(t, drv, words), map[string]string{
		"battery_current":            "25.00",
		"battery_voltage":            "53.12",
		"battery_soc":                "87",
		"battery_soh":                "99",
		"battery_remaining_capacity": "87.00",
		"battery_full_capacity":      "100.00",
		"battery_cycles":             "42",
		"bms_status":                 "Discharging, Charge MOSFET on, Discharge MOSFET on",
		"cell_1_voltage":             "3.321",
		"cell_temperature_1":         "-5.2",
		"charge_current_limit":       "100.0",
	})
}

// TestSeplosBMSSystemDecodes decodes the EMS blocks of a group of two
// 200 Ah packs while discharging at 36.8 A. 32-bit values put the low word
// first.
func TestSeplosBMSSystemDecodes(t *testing.T) {
	drv, err := OpenDevice("seplos/bms_v3_system")
	if err != nil {
		t.Fatal(err)
	}
	if driver.KindOf(drv) != driver.KindBattery {
		t.Fatalf("kind = %q, want battery", driver.KindOf(drv))
	}
	current := uint32(0x100000000 - 368) // -36.8 A on the BMS
	words := map[uint16]uint16{
		0x2000: 5294, 0x2001: 0, // 52.94 V
		0x2002: uint16(current), 0x2003: uint16(current >> 16),
		0x2004: uint16(34200), 0x2005: 0, // 342.00 Ah
		0x2006: uint16(40000 & 0xFFFF), 0x2007: 0, // 400.00 Ah
		0x200A: uint16(40000 & 0xFFFF), 0x200B: 0,
		0x2010: 2000, // 200.0 A
		0x2012: 1600, // 160.0 A
		0x2014: 576,  // 57.6 V
		0x2016: 2,
		0x2017: 57,
		0x2018: 855,
		0x2019: 1000,
		0x2100: 3312,
		0x2101: 3301,
		0x2104: 5296,
		0x210A: 213,
		0x2109: uint16(0x10000 - 15), // -1.5 °C
	}
	expectRendered(t, decodeAll(t, drv, words), map[string]string{
		"battery_voltage":            "52.94",
		"battery_current":            "36.8",
		"battery_remaining_capacity": "342.00",
		"battery_full_capacity":      "400.00",
		"battery_rated_capacity":     "400",
		"discharge_current_limit":    "200.0",
		"charge_current_limit":       "160.0",
		"suggested_overvoltage":      "57.6",
		"pack_count":                 "2",
		"battery_cycles":             "57",
		"battery_soc":                "85.5",
		"battery_soh":                "100.0",
		"cell_voltage_max":           "3.312",
		"cell_voltage_min":           "3.301",
		"pack_voltage_max":           "52.96",
		"battery_temperature":        "21.3",
		"cell_temperature_min":       "-1.5",
	})
}

// TestSeplosBMSSystemDecodesCapture decodes EIA and EIB as two POLO L packs
// in parallel sent them over Bluetooth while discharging.
func TestSeplosBMSSystemDecodesCapture(t *testing.T) {
	drv, err := OpenDevice("seplos/bms_v3_system")
	if err != nil {
		t.Fatal(err)
	}
	words := map[uint16]uint16{}
	load := func(start uint16, hex string) {
		var b []byte
		for f := range strings.FieldsSeq(hex) {
			v, err := strconv.ParseUint(f, 16, 8)
			if err != nil {
				t.Fatal(err)
			}
			b = append(b, byte(v))
		}
		for i := 0; i+1 < len(b); i += 2 {
			words[start+uint16(i/2)] = uint16(b[i])<<8 | uint16(b[i+1])
		}
	}
	load(0x2000, "14 9B 00 00 FF 34 FF FF 88 2C 00 00 A2 80 00 00 00 00 00 00 A2 80 00 00 00 03 00 00 "+
		"00 00 00 00 06 40 00 00 06 40 00 00 02 40 01 D0 00 02 00 CE 03 46 03 D4")
	load(0x2100, "0C E5 0C E1 00 10 00 13 14 9F 14 9E 00 01 00 00 00 8A 00 7C 00 83 00 01 00 10 "+
		"03 4B 03 40 00 D4 03 4B 00 8A 00 86 00 88 00 10 00 00")
	expectRendered(t, decodeAll(t, drv, words), map[string]string{
		"battery_voltage":            "52.75",
		"battery_current":            "20.4",
		"battery_remaining_capacity": "348.60",
		"battery_full_capacity":      "416.00",
		"discharge_current_limit":    "160.0",
		"charge_current_limit":       "160.0",
		"suggested_overvoltage":      "57.6",
		"suggested_undervoltage":     "46.4",
		"pack_count":                 "2",
		"battery_cycles":             "206",
		"battery_soc":                "83.8",
		"battery_soh":                "98.0",
		"cell_voltage_max":           "3.301",
		"cell_voltage_min":           "3.297",
		"pack_voltage_max":           "52.79",
		"cell_temperature_max":       "13.8",
		"battery_temperature":        "13.1",
		"pack_soc_min":               "83.2",
		"power_temperature_min":      "13.4",
	})
}
