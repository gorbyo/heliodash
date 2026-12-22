// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package ahcounter

import (
	"math"
	"time"
)

// FullCondition says when a battery is full: at least Voltage, with at most
// CurrentA either way, for Hold, as a battery monitor such as Victron's
// tells it ("charged voltage", "tail current" and "charged detection
// time"). It does not hang on the inverter's charge stage, which on some
// setups ends below a full charge.
type FullCondition struct {
	Voltage  float64
	CurrentA float64
	Hold     time.Duration
}

// FullDetector follows a FullCondition over the readings.
type FullDetector struct {
	since time.Time
}

// Observe takes a reading and reports whether the condition has held for
// its time. A missing reading, or a gap longer than the hold, starts over.
func (d *FullDetector) Observe(now time.Time, cond FullCondition, voltage, current float64, ok bool) bool {
	if !ok || math.IsNaN(voltage) || math.IsNaN(current) || voltage < cond.Voltage || math.Abs(current) > cond.CurrentA {
		d.since = time.Time{}
		return false
	}
	if d.since.IsZero() || now.Before(d.since) {
		d.since = now
	}
	return now.Sub(d.since) >= cond.Hold
}

// Since returns when the condition began to hold, zero when it does not.
func (d *FullDetector) Since() time.Time { return d.since }
