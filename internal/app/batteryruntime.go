// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/ahcounter"
	"github.com/gorbyo/heliodash/internal/batteryruntime"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// batteryCounter holds the ampere-hour counter and its latest count.
type batteryCounter struct {
	counter *ahcounter.Counter
	// full follows the full condition, when one is set.
	full ahcounter.FullDetector

	mu     sync.Mutex
	status ahcounter.Status
	ok     bool
}

// newBatteryCounter starts from the saved count, so that the system view does
// not show the inverters' state of charge until the first step.
func newBatteryCounter(counter *ahcounter.Counter, capacityAh float64) *batteryCounter {
	b := &batteryCounter{counter: counter}
	b.status, b.ok = counter.Saved(capacityAh)
	return b
}

func (b *batteryCounter) latest() (ahcounter.Status, bool) {
	if b == nil {
		return ahcounter.Status{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status, b.ok
}

// batteryRuntimeLoop moves the ampere-hour count, samples the system view
// for the battery runtime and follows whether the grid is there and whether
// the batteries of a group work evenly.
func (a *App) batteryRuntimeLoop(ctx context.Context) error {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			cfg := a.GetConfig()
			values := a.combinedSystem(cfg)
			a.stepBatteryCounter(now, cfg, values)
			a.batteryRuntime.Observe(now, a.withBatteryCounter(cfg, values))
			a.observeChargeDrain(now, values)
			a.observeGrid(now, cfg)
			a.trackOutage(ctx, now, cfg)
			a.trackCharge(ctx, now)
			a.trackDevices(ctx, now, cfg)
			a.observeBalance(now, cfg)
			a.watchLowBattery(now, cfg)
			a.watchOverdue(now, cfg)
		}
	}
}

// stepBatteryCounter moves the count by the system battery current.
func (a *App) stepBatteryCounter(now time.Time, cfg config.Config, values []registers.DecodedValue) {
	a.mu.RLock()
	counter := a.batteryCounter
	a.mu.RUnlock()
	if counter == nil || !cfg.System.CounterEnabled() {
		return
	}
	var reading ahcounter.Reading
	voltage, hasVoltage, hasCurrent := 0.0, false, false
	for _, value := range values {
		number, ok := value.Float()
		if !ok || math.IsNaN(number) {
			continue
		}
		switch value.Canonical {
		case metrics.BatteryCurrent:
			reading.Current, reading.CurrentAt, hasCurrent = number, value.UpdatedAt, true
		case metrics.BatterySOC:
			reading.SOC, reading.HasSOC = number, true
		case metrics.BatteryVoltage:
			voltage, hasVoltage = number, true
		}
	}
	// The full condition, when set, tells a full battery by its voltage and
	// current; else the inverters' charge stage does.
	if v, current, hold, ok := cfg.System.FullCondition(); ok {
		cond := ahcounter.FullCondition{Voltage: v, CurrentA: current, Hold: hold}
		reading.Full = counter.full.Observe(now, cond, voltage, reading.Current, hasVoltage && hasCurrent)
	} else {
		reading.Full = a.anyBatteryFull(cfg)
	}
	status, ok := counter.counter.Step(now, cfg.System.BatteryCapacityAh, reading)
	counter.mu.Lock()
	counter.status, counter.ok = status, ok
	counter.mu.Unlock()
}

// anyBatteryFull reports whether a device on the system battery says it has
// charged the battery full.
func (a *App) anyBatteryFull(cfg config.Config) bool {
	sources := map[string]bool{}
	for _, id := range cfg.System.Battery {
		sources[id] = true
	}
	for _, dev := range cfg.StationDevices() {
		if len(sources) > 0 && !sources[dev.ID] {
			continue
		}
		reporter, ok := a.DeviceDriver(dev.ID).(driver.BatteryFullReporter)
		if !ok {
			continue
		}
		snapshot, ok := a.DeviceSnapshot(dev.ID)
		if !ok {
			continue
		}
		if full, known := reporter.BatteryFull(snapshot); known && full {
			return true
		}
	}
	return false
}

// withBatteryCounter gives the system view the counted state of charge and
// capacities while the counter runs.
func (a *App) withBatteryCounter(cfg config.Config, values []registers.DecodedValue) []registers.DecodedValue {
	if !cfg.System.CounterEnabled() {
		return values
	}
	a.mu.RLock()
	counter := a.batteryCounter
	a.mu.RUnlock()
	status, ok := counter.latest()
	if !ok {
		return values
	}
	name := "Battery state of charge, counted"
	if status.Approximate {
		name += " (approximate until the next full charge)"
	}
	counted := []registers.DecodedValue{
		countedValue(metrics.BatterySOC, name, status.SOC, 1, status.UpdatedAt),
		countedValue(metrics.BatteryRemainingCapacity, "Battery remaining capacity, counted", status.Ah, 1, status.UpdatedAt),
		countedValue(metrics.BatteryFullCapacity, "Battery capacity, configured", status.CapacityAh, 0, status.UpdatedAt),
	}
	out := make([]registers.DecodedValue, 0, len(values)+len(counted))
	for _, value := range values {
		switch value.Canonical {
		case metrics.BatterySOC, metrics.BatteryRemainingCapacity, metrics.BatteryFullCapacity:
			continue
		}
		out = append(out, value)
	}
	return append(out, counted...)
}

func countedValue(metric, name string, v float64, places int, at time.Time) registers.DecodedValue {
	spec, _ := metrics.Lookup(metric)
	pow := math.Pow10(places)
	rounded := math.Round(v*pow) / pow
	return registers.DecodedValue{
		ID: metric, Canonical: metric, Name: name,
		Group: registers.GroupFast, Component: "sensor", Synthetic: true,
		Unit: spec.Unit, UpdatedAt: at, Value: rounded,
		Rendered: strconv.FormatFloat(rounded, 'f', places, 64),
	}
}

// BatteryCounterStatus returns the ampere-hour count while it runs, for
// the status API.
func (a *App) BatteryCounterStatus() (ahcounter.Status, bool) {
	if !a.GetConfig().System.CounterEnabled() {
		return ahcounter.Status{}, false
	}
	a.mu.RLock()
	counter := a.batteryCounter
	a.mu.RUnlock()
	return counter.latest()
}

func batteryRuntimeParams(cfg config.Config) batteryruntime.Params {
	return batteryruntime.Params{
		ReserveSOC: cfg.System.ReserveSOC(),
		CapacityAh: cfg.System.BatteryCapacityAh,
	}
}
