// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"slices"
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/registers"
)

func TestFaults(t *testing.T) {
	values := func(raw map[string]int64) telemetryMap {
		out := telemetryMap{}
		for id, v := range raw {
			out[id] = registers.DecodedValue{ID: id, Raw: v}
		}
		return out
	}
	for _, tc := range []struct {
		profile string
		raw     map[string]int64
		want    []string
		known   bool
	}{
		{"srne/asp", map[string]int64{"fault_code_1": 0, "fault_code_2": 0, "fault_code_3": 0, "fault_code_4": 0}, nil, true},
		{"srne/asp", map[string]int64{"fault_code_1": 19, "fault_code_2": 0, "fault_code_3": 0, "fault_code_4": 0}, []string{"fault_code_1 19"}, true},
		{"srne/asp", map[string]int64{"fault_code_1": 19}, nil, false}, // not all read yet
		{"srne/asp_sh3", map[string]int64{"fault_code_1": 0, "fault_code_2": 4}, []string{"fault_code_2 4"}, true},
		// Charging with the MOSFETs on, and a full cell, are no faults.
		{"rfn/bms", map[string]int64{"bms_status": 1<<8 | 1<<10 | 1<<11, "bms_protections": 1}, nil, true},
		{"rfn/bms", map[string]int64{"bms_status": 1<<4 | 1<<11, "bms_protections": 1 << 6}, []string{"Cell fault", "Short circuit"}, true},
		{"eastron/sdm120", nil, nil, false},
	} {
		drv, err := Open(tc.profile)
		if err != nil {
			t.Fatal(err)
		}
		got, known := drv.Faults(values(tc.raw))
		if !slices.Equal(got, tc.want) || known != tc.known {
			t.Errorf("%s %v: %v, %v; want %v, %v", tc.profile, tc.raw, got, known, tc.want, tc.known)
		}
	}
}

func TestFaultsAreChecked(t *testing.T) {
	base := `schema: 2
manufacturer: Test
model: Test
points:
  - {id: code, address: 1}
  - {id: flags, address: 2, type: bitfield, bits: {0: Fault}}
`
	for block, want := range map[string]string{
		"faults: [{point: missing}]":          "no point",
		"faults: [{point: flags, bits: [3]}]": "no bit 3",
		"faults: [{point: code, bits: [0]}]":  "no bit 0",
	} {
		if _, err := Parse([]byte(base + block + "\n")); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", block, err, want)
		}
	}
	if _, err := Parse([]byte(base + "faults: [{point: code}, {point: flags, bits: [0]}]\n")); err != nil {
		t.Errorf("valid faults: %v", err)
	}
	// A profile that drops a point of its base drops the fault with it.
	if _, err := Parse([]byte("schema: 2\nextends: srne/base\nmodel: X\nremove: [fault_code_2]\n")); err != nil {
		t.Errorf("without a fault point of the base: %v", err)
	}
}
