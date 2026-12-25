// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"math"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

const (
	// drainWindow is what the drain is averaged over, so that a kettle does
	// not move a charge plan.
	drainWindow = 30 * time.Minute
	// drainCoverage is how much of it must have samples, as after a start.
	drainCoverage = 5 * time.Minute
	// drainStale is the age at which a current is too old to sample.
	drainStale = 2 * time.Minute
	// minChargeShare is the least share of the charge current a plan counts
	// on, so that a short heavy load does not start it hours early.
	minChargeShare = 0.5
)

type drainSample struct {
	at    time.Time
	drain float64
}

// chargeDrain follows the current that inverters other than the charging one
// take from the battery. They go on taking it during a charge, so the
// battery gets that much less than the charge current.
type chargeDrain struct {
	mu      sync.Mutex
	samples []drainSample
}

// observe takes a sample: the current the battery gives, less what it gives
// to the charging device. Both are positive while discharging, so this holds
// during a charge too.
func (d *chargeDrain) observe(now time.Time, system, charger []registers.DecodedValue) {
	total, ok := freshCurrent(system, now)
	if !ok {
		return
	}
	own, ok := freshCurrent(charger, now)
	if !ok {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	cut := 0
	for cut < len(d.samples) && now.Sub(d.samples[cut].at) > drainWindow {
		cut++
	}
	d.samples = append(d.samples[cut:], drainSample{at: now, drain: total - own})
}

// average returns the drain over the window, 0 when unknown or when the
// others charge the battery.
func (d *chargeDrain) average(now time.Time) float64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	var sum float64
	var count int
	var first time.Time
	for _, s := range d.samples {
		if now.Sub(s.at) > drainWindow {
			continue
		}
		if count == 0 {
			first = s.at
		}
		sum += s.drain
		count++
	}
	if count == 0 || now.Sub(first) < drainCoverage {
		return 0
	}
	return math.Max(sum/float64(count), 0)
}

// netChargeCurrent is what reaches the battery of a charge current.
func netChargeCurrent(current, drain float64) float64 {
	return math.Max(current-drain, current*minChargeShare)
}

// freshCurrent returns the battery current among the values when recent.
func freshCurrent(values []registers.DecodedValue, now time.Time) (float64, bool) {
	for _, value := range values {
		if value.Canonical == metrics.BatteryCurrent {
			v, ok := value.Float()
			return v, ok && !math.IsNaN(v) && now.Sub(value.UpdatedAt) <= drainStale
		}
	}
	return 0, false
}

// observeChargeDrain samples the drain beside the device that charges.
func (a *App) observeChargeDrain(now time.Time, system []registers.DecodedValue) {
	if snapshot, ok := a.DeviceSnapshot(a.StormDeviceID()); ok {
		a.chargeDrain.observe(now, system, snapshot.Telemetry)
	}
}
