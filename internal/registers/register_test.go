// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only or commercial license (see LICENSE, NOTICE, COMMERCIAL.md).

package registers

import (
	"testing"
	"time"
)

func TestDecodeScaledUint16(t *testing.T) {
	t.Parallel()

	reg := Register{
		ID:        "battery_voltage",
		Name:      "Battery Voltage",
		Address:   0x0101,
		Count:     1,
		Type:      TypeUint16,
		Scale:     0.1,
		Precision: 1,
		Group:     GroupFast,
	}

	value, err := reg.Decode([]uint16{523}, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}

	if got, ok := value.Value.(float64); !ok || got != 52.3 {
		t.Fatalf("unexpected decoded value: %#v", value.Value)
	}
}

func TestDecodeSignedGridPowerUsesPositiveImport(t *testing.T) {
	t.Parallel()

	reg := Register{
		ID:        "grid_power",
		Name:      "Grid Power",
		Address:   0x023A,
		Count:     1,
		Type:      TypeInt16,
		Scale:     -1,
		Precision: 0,
		Group:     GroupSlow,
	}

	value, err := reg.Decode([]uint16{0xFE0C}, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}

	if got, ok := value.Value.(int64); !ok || got != 500 {
		t.Fatalf("unexpected decoded value: %#v", value.Value)
	}
}

func TestDecodeScaledUint32LowWordFirst(t *testing.T) {
	t.Parallel()

	reg := Register{
		ID:        "total_load_consumption",
		Name:      "Total Load Consumption",
		Address:   0xF03A,
		Count:     2,
		Type:      TypeUint32,
		WordOrder: WordOrderLowHigh,
		Scale:     0.1,
		Precision: 1,
		Group:     GroupSlow,
	}

	value, err := reg.Decode([]uint16{0x7642, 0x0000}, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}

	if got, ok := value.Value.(float64); !ok || got != 3027.4 {
		t.Fatalf("unexpected decoded value: %#v", value.Value)
	}
}

func TestDecodeEnum(t *testing.T) {
	t.Parallel()

	reg := Register{
		ID:      "machine_state",
		Name:    "Machine State",
		Address: 0x0210,
		Count:   1,
		Type:    TypeUint16,
		Group:   GroupSlow,
		Enum: map[int64]string{
			4: "AC Power Operation",
		},
	}

	value, err := reg.Decode([]uint16{4}, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}

	if got, ok := value.Value.(string); !ok || got != "AC Power Operation" {
		t.Fatalf("unexpected enum value: %#v", value.Value)
	}
}

func TestEncodeWriteNumeric(t *testing.T) {
	t.Parallel()

	reg := Register{
		ID:        "pv_charge_current_setup",
		Count:     1,
		Type:      TypeUint16,
		Scale:     0.1,
		Writable:  true,
		WriteMin:  0,
		WriteMax:  100,
		WriteStep: 0.1,
	}

	raw, err := reg.EncodeWrite("60.0")
	if err != nil {
		t.Fatalf("EncodeWrite() error = %v", err)
	}

	if raw != 600 {
		t.Fatalf("unexpected raw value: got %d want 600", raw)
	}
}

func TestEncodeWriteEnum(t *testing.T) {
	t.Parallel()

	reg := Register{
		ID:       "output_source_priority",
		Count:    1,
		Type:     TypeUint16,
		Writable: true,
		Enum: map[int64]string{
			0: "Solar",
			1: "Utility",
		},
	}

	raw, err := reg.EncodeWrite("Utility")
	if err != nil {
		t.Fatalf("EncodeWrite() error = %v", err)
	}

	if raw != 1 {
		t.Fatalf("unexpected raw value: got %d want 1", raw)
	}
}

func TestEnumAcceptsRawValueAsText(t *testing.T) {
	t.Parallel()

	reg := Register{
		ID:       "output_priority",
		Count:    1,
		Type:     TypeUint16,
		Writable: true,
		Enum:     map[int64]string{0: "Solar", 1: "Utility", 2: "SBU"},
	}

	raw, err := reg.EncodeWrite(" 2 ")
	if err != nil {
		t.Fatalf("EncodeWrite(\" 2 \") error = %v", err)
	}
	if raw != 2 {
		t.Fatalf("EncodeWrite(\" 2 \") = %d, want 2", raw)
	}
	for _, input := range []string{"3", "-1", "70000", "99999999999999999999", "x"} {
		if _, err := reg.EncodeWrite(input); err == nil {
			t.Fatalf("EncodeWrite(%q) succeeded, want an error", input)
		}
	}
}

func TestPackedTimeIsWrittenAsHoursAndMinutes(t *testing.T) {
	t.Parallel()

	reg := Register{
		ID:       "timed_charge_slot_1_start",
		Name:     "Slot 1 Start",
		Address:  0xE026,
		Count:    1,
		Type:     TypePackedTime,
		Group:    GroupSlow,
		Writable: true,
	}
	if err := reg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	for input, want := range map[string]uint16{
		"06:00":    0x0600,
		"6:05":     0x0605,
		"00:00":    0x0000,
		"23:59":    0x173B,
		" 23:10 ":  0x170A,
		"19:00:00": 0x1300,
	} {
		got, err := reg.EncodeWrite(input)
		if err != nil || got != want {
			t.Errorf("EncodeWrite(%q) = 0x%04X, %v; want 0x%04X", input, got, err, want)
		}
		decoded, err := reg.Decode([]uint16{got}, time.Now())
		if err != nil {
			t.Fatalf("Decode(0x%04X) error = %v", got, err)
		}
		if decoded.ValueType != TypePackedTime {
			t.Errorf("ValueType = %q", decoded.ValueType)
		}
	}

	for _, input := range []any{"24:00", "12:60", "12:30:15", "noon", "12", "123:00", ":30", "-1:00", 600, 6.5} {
		if got, err := reg.EncodeWrite(input); err == nil {
			t.Errorf("EncodeWrite(%v) = 0x%04X, want an error", input, got)
		}
	}
}

func TestPackedTimeCannotHaveAnEnum(t *testing.T) {
	t.Parallel()

	reg := Register{
		ID: "slot", Name: "Slot", Address: 0xE026, Count: 1, Type: TypePackedTime,
		Group: GroupSlow, Writable: true, Enum: map[int64]string{0: "Off"},
	}
	if err := reg.Validate(); err == nil {
		t.Fatal("Validate() accepted a writable packed_time point with an enum")
	}
}
