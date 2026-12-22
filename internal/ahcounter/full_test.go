// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package ahcounter

import (
	"testing"
	"time"
)

func TestFullDetector(t *testing.T) {
	cond := FullCondition{Voltage: 54.8, CurrentA: 18, Hold: 5 * time.Minute}
	start := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	var d FullDetector
	at := func(min int) time.Time { return start.Add(time.Duration(min) * time.Minute) }

	// Charging hard at the voltage is not full.
	if d.Observe(at(0), cond, 55.0, -60, true) {
		t.Fatal("full at 60 A")
	}
	// The current falls under the tail: full after five minutes of it.
	for min := 1; min < 6; min++ {
		if d.Observe(at(min), cond, 55.0, -10, true) {
			t.Fatalf("full after %d min", min-1)
		}
	}
	if !d.Observe(at(6), cond, 55.0, -8, true) {
		t.Fatal("not full after five minutes")
	}
	// A dip under the voltage starts over.
	d.Observe(at(7), cond, 54.4, -2, true)
	if !d.Since().IsZero() {
		t.Error("held below the voltage")
	}
	// A charger holding the bus at 54.3 V with no current is not full.
	for min := 8; min < 30; min++ {
		if d.Observe(at(min), cond, 54.3, 0, true) {
			t.Fatal("full below the voltage")
		}
	}
	// No reading starts over.
	d.Observe(at(30), cond, 55, 0, true)
	d.Observe(at(31), cond, 0, 0, false)
	if !d.Since().IsZero() {
		t.Error("held without a reading")
	}
}
