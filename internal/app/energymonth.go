// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/system"
)

// monthMetrics are the energies counted by the month: the counter each
// comes from and the name of its value.
var monthMetrics = []struct{ total, month, name string }{
	{metrics.PVEnergyTotal, metrics.PVEnergyMonth, "PV energy this month"},
	{metrics.LoadEnergyTotal, metrics.LoadEnergyMonth, "Load energy this month"},
	{metrics.GridImportEnergyTotal, metrics.GridImportEnergyMonth, "Grid import this month"},
	{metrics.GridExportEnergyTotal, metrics.GridExportEnergyMonth, "Grid export this month"},
}

// counterKey names one energy counter of one device.
type counterKey struct{ device, metric string }

// counterStart is what a counter read when the month began or, with from
// set, at that hour, when its history begins within the month.
type counterStart struct {
	value float64
	from  time.Time
}

// energyMonth holds what the devices' energy counters read when the month
// began, from the history, so that the month's energy follows the live
// counters.
type energyMonth struct {
	mu    sync.Mutex
	month time.Time
	start map[counterKey]counterStart
}

func monthStart(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
}

// energyMonthLoop looks up the counters' readings at the start of the month:
// after the start, in a new month, and while one of them is missing.
func (a *App) energyMonthLoop(ctx context.Context, store *history.Store) error {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		if err := a.loadEnergyMonth(ctx, store, time.Now()); err != nil && ctx.Err() == nil {
			log.Printf("energy of the month: %v", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (a *App) loadEnergyMonth(ctx context.Context, store *history.Store, now time.Time) error {
	month := monthStart(now)
	m := &a.energyMonth
	m.mu.Lock()
	known := map[counterKey]counterStart{}
	if m.month.Equal(month) {
		for key, value := range m.start {
			known[key] = value
		}
	}
	m.mu.Unlock()

	for _, key := range a.energyCounters() {
		if _, ok := known[key]; ok {
			continue
		}
		value, from, err := startOfCounter(ctx, store, key, month, now)
		if err != nil {
			return err
		}
		if value != nil {
			known[key] = counterStart{*value, from}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.month, m.start = month, known
	return nil
}

// startOfCounter returns what a counter read when the month began or, when
// its history begins later, its first reading and that hour.
func startOfCounter(ctx context.Context, store *history.Store, key counterKey, month, now time.Time) (*float64, time.Time, error) {
	at, err := store.CounterAt(ctx, key.device, key.metric, []time.Time{month})
	if err != nil || at[0] != nil {
		return at[0], time.Time{}, err
	}
	return store.CounterBegin(ctx, key.device, key.metric, month, now)
}

// energyCounters lists the devices' counters that read more than 0: one at
// 0 has counted nothing this month either, and is not in the history.
func (a *App) energyCounters() []counterKey {
	var keys []counterKey
	for _, dev := range a.GetConfig().StationDevices() {
		snapshot, ok := a.DeviceSnapshot(dev.ID)
		if !ok {
			continue
		}
		for _, value := range snapshot.Telemetry {
			if number, ok := value.Float(); ok && number > 0 && monthMetric(value.Canonical) {
				keys = append(keys, counterKey{dev.ID, value.Canonical})
			}
		}
	}
	return keys
}

func monthMetric(canonical string) bool {
	for _, metric := range monthMetrics {
		if metric.total == canonical {
			return true
		}
	}
	return false
}

// energyMonthValues returns the energy of the month so far, combined from
// the devices by the rules of the system view.
func (a *App) energyMonthValues(cfg config.Config, now time.Time) []registers.DecodedValue {
	m := &a.energyMonth
	m.mu.Lock()
	start := m.start
	current := m.month.Equal(monthStart(now))
	m.mu.Unlock()
	if !current {
		return nil
	}
	var devices []system.Device
	for _, dev := range cfg.StationDevices() {
		snapshot, ok := a.DeviceSnapshot(dev.ID)
		if !ok {
			continue
		}
		devices = append(devices, system.Device{
			ID:        dev.ID,
			Battery:   driver.KindOf(a.DeviceDriver(dev.ID)) == driver.KindBattery,
			Telemetry: sinceStart(dev.ID, snapshot.Telemetry, start),
		})
	}
	byTotal := map[string]registers.DecodedValue{}
	for _, value := range system.Combine(devices, cfg.System) {
		byTotal[value.Canonical] = value
	}
	var out []registers.DecodedValue
	for _, metric := range monthMetrics {
		if value, ok := byTotal[metric.total]; ok {
			value.ID, value.Canonical, value.Name = metric.month, metric.month, metric.name
			out = append(out, value)
		}
	}
	return out
}

// sinceStart returns a device's energy counters less what they read at the
// start. One without a start, or that reads less than then, is left out.
func sinceStart(device string, telemetry []registers.DecodedValue, start map[counterKey]counterStart) []registers.DecodedValue {
	var out []registers.DecodedValue
	for _, value := range telemetry {
		number, ok := value.Float()
		if !ok || !monthMetric(value.Canonical) {
			continue
		}
		from, known := start[counterKey{device, value.Canonical}]
		if number < from.value || (number > 0 && !known) {
			continue
		}
		value.Value = number - from.value
		value.Rendered = strconv.FormatFloat(number-from.value, 'f', 1, 64)
		out = append(out, value)
	}
	return out
}

// EnergyMonthSince returns the hour the month's energy is counted from when
// the history begins within the month; false when it covers all of it. The
// counter with the longest history decides: another may have started from 0
// later, as the export does.
func (a *App) EnergyMonthSince() (time.Time, bool) {
	m := &a.energyMonth
	m.mu.Lock()
	defer m.mu.Unlock()
	var since time.Time
	for _, start := range m.start {
		if start.from.IsZero() {
			return time.Time{}, false
		}
		if since.IsZero() || start.from.Before(since) {
			since = start.from
		}
	}
	return since, !since.IsZero()
}
