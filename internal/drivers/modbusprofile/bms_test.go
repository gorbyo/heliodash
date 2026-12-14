package modbusprofile

import (
	"testing"
	"time"

	"github.com/gorbyo/solargo/internal/driver"
	"github.com/gorbyo/solargo/internal/registers"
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
	drv, err := driver.Open(Name, "seplos_bms_v3")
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
	drv, err := driver.Open(Name, "rfn_bms")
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
	drv, err := driver.Open(Name, "seplos_bms_v3_system")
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
