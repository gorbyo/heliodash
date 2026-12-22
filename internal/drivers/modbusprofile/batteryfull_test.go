// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/registers"
)

type telemetryMap map[string]registers.DecodedValue

func (m telemetryMap) Value(id string) (registers.DecodedValue, bool) {
	v, ok := m[id]
	return v, ok
}

func TestSRNEReportsAFullBatteryInFloat(t *testing.T) {
	drv := mustDriver(t, "asp")
	reg := mustRegister(t, drv, "charge_state")
	for raw, want := range map[uint16]bool{2: false, 4: true, 8: true, 0: false} {
		value, err := reg.Decode([]uint16{raw}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		full, known := drv.BatteryFull(telemetryMap{"charge_state": value})
		if !known || full != want {
			t.Errorf("charge_state %d (%s): full=%v known=%v, want %v", raw, value.Rendered, full, known, want)
		}
	}
	if _, known := drv.BatteryFull(telemetryMap{}); known {
		t.Error("known without a charge state")
	}
}

func TestBatteryFullIsChecked(t *testing.T) {
	base := `schema: 2
manufacturer: Test
model: Test
points:
  - {id: stage, address: 1, enum: {0: Bulk, 1: Float}}
  - {id: volts, address: 2, scale: 0.1, unit: V}
`
	for block, want := range map[string]string{
		"battery_full: {point: missing, values: [Float]}": "no point",
		"battery_full: {point: volts, values: [Float]}":   "enum point",
		"battery_full: {point: stage, values: [Absorb]}":  "no value",
		"battery_full: {point: stage}":                    "at least one",
	} {
		_, err := Parse([]byte(base + block + "\n"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", block, err, want)
		}
	}
	if _, err := Parse([]byte(base + "battery_full: {point: stage, values: [Float]}\n")); err != nil {
		t.Errorf("valid battery_full: %v", err)
	}
}
