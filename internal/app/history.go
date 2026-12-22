// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"context"
	"log"
	"strconv"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/httpapi"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/system"
)

// historySampleInterval is how often the history takes the latest values;
// they are averaged over each minute.
const historySampleInterval = 10 * time.Second

// historyFlushTimeout is how long an exit waits for the history to be
// written.
const historyFlushTimeout = 5 * time.Second

// energyCounters are the total energy counters whose daily increase the
// history reports.
var energyCounters = []string{
	metrics.PVEnergyTotal,
	metrics.LoadEnergyTotal,
	metrics.GridImportEnergyTotal,
	metrics.GridExportEnergyTotal,
	metrics.BatteryChargeEnergy,
	metrics.BatteryDischargeEnergy,
}

// historyStaleAfter is how old a value may be and still be recorded: three
// slow cycles, so energy counters read in the slow cycle count, and at least
// two minutes.
func historyStaleAfter(cfg config.Config) time.Duration {
	return max(3*cfg.Polling.SlowInterval.Duration, 2*time.Minute)
}

// historyLoop records the telemetry of every device and of the system view
// until ctx ends, and drops minute averages past the retention period once
// an hour. Database errors are logged, not returned: the history must not
// stop the polling.
func (a *App) historyLoop(ctx context.Context, store *history.Store) error {
	recorder := history.NewRecorder(store, historyStaleAfter(a.GetConfig()))
	ticker := time.NewTicker(historySampleInterval)
	defer ticker.Stop()

	var lastErr string
	report := func(what string, err error) {
		if err == nil {
			lastErr = ""
			return
		}
		// A failing database fails every minute; log each new error once.
		if msg := what + ": " + err.Error(); msg != lastErr {
			log.Printf("history: %s", msg)
			lastErr = msg
		}
	}

	flush := func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), historyFlushTimeout)
		defer cancel()
		report("store the last minutes", recorder.Flush(flushCtx))
	}

	nextPrune := time.Now()
	for {
		select {
		case <-ctx.Done():
			flush()
			return nil
		case done := <-a.historyFlush:
			flush()
			close(done)
		case now := <-ticker.C:
			report("record", recorder.Record(ctx, now, a.historySources()))
			if now.Before(nextPrune) {
				continue
			}
			nextPrune = now.Add(time.Hour)
			cutoff := now.Add(-a.GetConfig().History.MinuteRetention())
			_, err := store.Prune(ctx, cutoff)
			report("drop old minutes", err)
		}
	}
}

// flushHistory has the history loop write the minutes it holds in memory and
// reports whether it did within timeout. The watchdog calls it, since its
// exit skips the write of an ordinary stop.
func (a *App) flushHistory(ctx context.Context, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	done := make(chan struct{})
	select {
	case a.historyFlush <- done:
	case <-ctx.Done():
		return false
	}
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// historySources returns the latest telemetry of every device and of the
// system view.
func (a *App) historySources() []history.Source {
	cfg := a.GetConfig()
	sources := make([]history.Source, 0, len(cfg.Devices)+1)
	for _, dev := range cfg.Devices {
		if snapshot, ok := a.DeviceSnapshot(dev.ID); ok {
			sources = append(sources, history.Source{Name: dev.ID, Values: snapshot.Telemetry})
		}
	}
	return append(sources, history.Source{Name: history.System, Values: a.SystemTelemetry()})
}

func (a *App) historyStore() (*history.Store, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.history == nil {
		return nil, httpapi.ErrHistoryDisabled
	}
	return a.history, nil
}

// HistoryPoints returns the averages of a source's metrics over steps
// between from and to; the source is a device ID or history.System.
func (a *App) HistoryPoints(ctx context.Context, source string, ids []string, from, to time.Time, step time.Duration) (map[string]httpapi.HistorySeries, error) {
	store, err := a.historyStore()
	if err != nil {
		return nil, err
	}
	points, err := store.Points(ctx, source, ids, from, to, step)
	if err != nil {
		return nil, err
	}
	out := make(map[string]httpapi.HistorySeries, len(points))
	for id, p := range points {
		spec, _ := metrics.Lookup(id)
		out[id] = httpapi.HistorySeries{Unit: spec.Unit, Points: p}
	}
	return out, nil
}

// HistoryEnergy returns the energy of each day in days, which start at local
// midnights; the last day ends at end. A device's energy is the increase of
// its total counters. The system's is combined from the devices' by the
// rules of the system view, so a device that is missing for a moment does
// not make the system counters jump.
func (a *App) HistoryEnergy(ctx context.Context, source string, days []time.Time, end time.Time) ([]map[string]float64, error) {
	store, err := a.historyStore()
	if err != nil {
		return nil, err
	}
	out := make([]map[string]float64, len(days))
	for i := range out {
		out[i] = map[string]float64{}
	}
	if source != history.System {
		increase, err := store.Increase(ctx, source, energyCounters, days, end)
		if err != nil {
			return nil, err
		}
		for id, values := range increase {
			for i, v := range values {
				if v != nil {
					out[i][id] = *v
				}
			}
		}
		return out, nil
	}

	cfg := a.GetConfig()
	perDay := make([][]system.Device, len(days))
	for _, dev := range cfg.Devices {
		increase, err := store.Increase(ctx, dev.ID, energyCounters, days, end)
		if err != nil {
			return nil, err
		}
		battery := driver.KindOf(a.DeviceDriver(dev.ID)) == driver.KindBattery
		for i := range days {
			var values []registers.DecodedValue
			for id, daily := range increase {
				if v := daily[i]; v != nil {
					values = append(values, registers.DecodedValue{
						ID: id, Canonical: id, Value: *v, Rendered: strconv.FormatFloat(*v, 'f', 3, 64),
					})
				}
			}
			if len(values) > 0 {
				perDay[i] = append(perDay[i], system.Device{ID: dev.ID, Battery: battery, Telemetry: values})
			}
		}
	}
	for i, devices := range perDay {
		for _, value := range system.Combine(devices, cfg.System) {
			if v, ok := value.Float(); ok {
				out[i][value.ID] = v
			}
		}
	}
	return out, nil
}

// HistorySources lists the sources the history knows by name: the system
// view and the configured devices.
func (a *App) HistorySources() []string {
	cfg := a.GetConfig()
	sources := make([]string, 0, len(cfg.Devices)+1)
	sources = append(sources, history.System)
	for _, dev := range cfg.Devices {
		sources = append(sources, dev.ID)
	}
	return sources
}
