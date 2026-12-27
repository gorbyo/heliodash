// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package registers

import (
	"math"
	"testing"
	"time"
)

func TestDecodeFloat32(t *testing.T) {
	reg := Register{ID: "p", Count: 2, Type: TypeFloat32, Precision: 1, Group: GroupFast}
	// -1234.56 is 0xC49A51EC.
	value, err := reg.Decode([]uint16{0xC49A, 0x51EC}, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if value.Value != -1234.6 || value.Rendered != "-1234.6" || value.Raw != 0xC49A51EC {
		t.Fatalf("decoded %+v", value)
	}

	reg.WordOrder = WordOrderLowHigh
	reg.Scale = 0.001
	reg.Precision = 3
	value, err = reg.Decode([]uint16{0x51EC, 0xC49A}, time.Unix(0, 0))
	if err != nil || value.Value != -1.235 {
		t.Fatalf("low-high scaled: %+v, %v", value.Value, err)
	}

	// A whole number without decimals is an integer, as for other types.
	reg = Register{ID: "w", Count: 2, Type: TypeFloat32}
	if value, _ := reg.Decode([]uint16{0x4348, 0x0000}, time.Unix(0, 0)); value.Value != int64(200) {
		t.Fatalf("200.0 decoded as %#v", value.Value)
	}

	nan := math.Float32bits(float32(math.NaN()))
	if _, err := reg.Decode([]uint16{uint16(nan >> 16), uint16(nan)}, time.Unix(0, 0)); err == nil {
		t.Fatal("NaN should be an error")
	}
}

func TestDecodeString(t *testing.T) {
	reg := Register{ID: "serial", Count: 4, Type: TypeString}
	value, err := reg.Decode([]uint16{0x4142, 0x3132, 0x3300, 0x0000}, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if value.Value != "AB123" || value.Rendered != "AB123" {
		t.Fatalf("decoded %+v", value)
	}
}

func TestDecodeBitfield(t *testing.T) {
	reg := Register{ID: "faults", Count: 1, Type: TypeBitfield, Bits: map[int]string{0: "Overvoltage", 3: "Overheat"}}
	cases := map[uint16]string{
		0x0000: NoFlags,
		0x0001: "Overvoltage",
		0x0009: "Overvoltage, Overheat",
		0x8008: "Overheat, Bit 15",
	}
	for raw, want := range cases {
		value, err := reg.Decode([]uint16{raw}, time.Unix(0, 0))
		if err != nil || value.Rendered != want || value.Raw != int64(raw) {
			t.Errorf("0x%04X: %+v, %v; want %q", raw, value.Rendered, err, want)
		}
	}

	wide := Register{ID: "alarms", Count: 2, Type: TypeBitfield, WordOrder: WordOrderLowHigh, Bits: map[int]string{17: "Fan"}}
	value, err := wide.Decode([]uint16{0x0000, 0x0002}, time.Unix(0, 0))
	if err != nil || value.Rendered != "Fan" {
		t.Fatalf("32-bit field: %+v, %v", value.Rendered, err)
	}
}

func TestReadPlanSplitsTablesAndCapsSize(t *testing.T) {
	regs := []Register{
		{ID: "h1", Address: 0, Count: 1, Type: TypeUint16},
		{ID: "i1", Address: 1, Count: 1, Type: TypeUint16, Table: TableInput},
		{ID: "h2", Address: 1, Count: 1, Type: TypeUint16, Table: TableHolding},
		{ID: "i2", Address: 2, Count: 2, Type: TypeFloat32, Table: TableInput},
	}
	plan := BuildReadPlanForRegisters(regs)
	if len(plan) != 2 ||
		plan[0].Table != TableHolding || plan[0].Start != 0 || plan[0].Count != 2 ||
		plan[1].Table != TableInput || plan[1].Start != 1 || plan[1].Count != 3 {
		t.Fatalf("plan = %+v", plan)
	}

	long := make([]Register, 0, 130)
	for i := range 130 {
		long = append(long, Register{ID: "r", Address: uint16(i), Count: 1, Type: TypeUint16})
	}
	plan = BuildReadPlanForRegisters(long)
	if len(plan) != 2 || plan[0].Count != MaxReadWords || plan[1].Start != MaxReadWords || plan[1].Count != 5 {
		t.Fatalf("long plan = %+v", plan)
	}
}

func TestReadPlanWithGap(t *testing.T) {
	regs := []Register{
		{ID: "a", Address: 0x00, Count: 2, Type: TypeFloat32},
		{ID: "b", Address: 0x06, Count: 2, Type: TypeFloat32},
		{ID: "c", Address: 0x46, Count: 2, Type: TypeFloat32},
	}
	if plan := BuildReadPlanWithGap(regs, 3); len(plan) != 3 {
		t.Fatalf("gap 3: %+v", plan)
	}
	if plan := BuildReadPlanWithGap(regs, 4); len(plan) != 2 || plan[0].Count != 8 {
		t.Fatalf("gap 4: %+v", plan)
	}
	if plan := BuildReadPlanWithGap(regs, 100); len(plan) != 1 || plan[0].Count != 0x48 {
		t.Fatalf("gap 100: %+v", plan)
	}
}

func TestEncodeWriteInt16(t *testing.T) {
	reg := Register{ID: "limit", Count: 1, Type: TypeInt16, Writable: true, WriteMin: -100, WriteMax: 100, WriteStep: 1, Group: GroupSlow}
	encoded, err := reg.EncodeWrite("-50")
	if err != nil || encoded != 0xFFCE {
		t.Fatalf("EncodeWrite(-50) = 0x%04X, %v", encoded, err)
	}
	decoded, err := reg.Decode([]uint16{encoded}, time.Unix(0, 0))
	if err != nil || decoded.Value != int64(-50) {
		t.Fatalf("round trip = %+v, %v", decoded.Value, err)
	}
	if err := reg.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}

	unsigned := Register{ID: "u", Count: 1, Type: TypeUint16, Writable: true, WriteMin: -10, WriteMax: 10}
	if _, err := unsigned.EncodeWrite(-1); err == nil {
		t.Fatal("negative uint16 write should fail")
	}
}

func TestSignExtend16(t *testing.T) {
	t.Parallel()

	for word, want := range map[uint16]int64{0: 0, 1: 1, 0x7FFF: 32767, 0x8000: -32768, 0xFFFF: -1, 0xFF9C: -100} {
		if got := signExtend16(word); got != want {
			t.Fatalf("signExtend16(%#04x) = %d, want %d", word, got, want)
		}
	}
}

func TestDecodeBytes(t *testing.T) {
	for _, tc := range []struct {
		kind  ValueType
		scale float64
		want  string
	}{
		{TypeUint8High, 1, "2"},
		{TypeUint8Low, 1, "200"},
		{TypeUint8Low, 0.5, "100"},
	} {
		reg := Register{ID: "part", Address: 1, Count: 1, Type: tc.kind, Scale: tc.scale, Group: GroupFast}
		if err := reg.Validate(); err != nil {
			t.Fatal(err)
		}
		value, err := reg.Decode([]uint16{0x02C8}, time.Unix(0, 0))
		if err != nil || value.Rendered != tc.want {
			t.Errorf("%s × %v = %q, %v; want %s", tc.kind, tc.scale, value.Rendered, err, tc.want)
		}
	}
	// Writing one byte would need the other one too.
	reg := Register{ID: "part", Address: 1, Count: 1, Type: TypeUint8Low, Group: GroupFast, Writable: true, WriteMax: 100}
	if reg.Validate() == nil {
		t.Error("a writable byte was accepted")
	}
}
