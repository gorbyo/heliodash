// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestBatteriesAreOnlyRead(t *testing.T) {
	const (
		head     = "schema: 2\nmanufacturer: A\nmodel: B\nkind: battery\n"
		reads    = "points:\n  - {id: a, address: 1}\n"
		writes   = "points:\n  - {id: a, address: 1, writable: true, max: 5}\n"
		prepares = "write_prepare:\n  - {address: 2, value: 1}\n"
	)
	if _, err := Parse([]byte(head + reads)); err != nil {
		t.Fatal(err)
	}
	for _, tail := range []string{writes, prepares + reads} {
		if _, err := Parse([]byte(head + tail)); err == nil || !strings.Contains(err.Error(), "a battery is only read") {
			t.Errorf("%q: %v", tail, err)
		}
	}
	// The rule is for batteries alone.
	if _, err := Parse([]byte(strings.Replace(head, "battery", "meter", 1) + writes)); err != nil {
		t.Error(err)
	}
}

func TestBuiltinBatteriesAreOnlyRead(t *testing.T) {
	batteries := 0
	for _, name := range Profiles() {
		drv, err := OpenDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if driver.KindOf(drv) != driver.KindBattery {
			continue
		}
		batteries++
		for _, reg := range drv.Catalog() {
			if reg.Writable || reg.WriteOnly {
				t.Errorf("%s: %s can be written", name, reg.ID)
			}
		}
	}
	if batteries == 0 {
		t.Error("no battery profiles")
	}
}

func TestReadOnlyDropsTheWritesOfTheBase(t *testing.T) {
	const profile = `schema: 2
extends: srne/hesp_sh3
model: B
read_only: true
`
	parsed, err := Parse([]byte(profile))
	if err != nil {
		t.Fatal(err)
	}
	for _, reg := range parsed.Catalog {
		if reg.Writable || reg.WriteOnly || reg.WriteMax != 0 || reg.ID == "inverter_clock_drift" {
			t.Errorf("%s is left", reg.ID)
		}
	}
	if _, ok := registers.FindByID(parsed.Catalog, "maximum_charge_current"); !ok {
		t.Error("a setting should still be shown")
	}
	if parsed.clock != nil || parsed.GridCharge != nil {
		t.Error("the clock and the grid charge write")
	}
	if _, err := Parse([]byte("schema: 1\nmanufacturer: A\nmodel: B\nread_only: true\npoints:\n  - {id: a, address: 1}\n")); err == nil {
		t.Error("read_only needs schema 2")
	}
}
