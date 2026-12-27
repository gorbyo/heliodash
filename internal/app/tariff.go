// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"strconv"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/system"
	"github.com/gorbyo/heliodash/internal/tariff"
)

// GridCost returns the cost of the grid energy of the last days, today
// included, and of the current month, in HelioDash's local time.
func (a *App) GridCost(ctx context.Context, days int) (tariff.Report, error) {
	cfg := a.GetConfig()
	tr, ok := cfg.Tariff.Tariff()
	if !ok {
		return tariff.Report{}, tariff.ErrNotConfigured
	}
	store, err := a.historyStore()
	if err != nil {
		return tariff.Report{}, err
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	firstDay := today.AddDate(0, 0, -(days - 1))
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	if firstDay.Before(from) {
		from = firstDay
	}
	periods := tr.Periods(from, now)

	starts := make([]time.Time, len(periods))
	ends := make([]time.Time, len(periods))
	for i, p := range periods {
		starts[i], ends[i] = p.Start, p.End
	}

	// The import of each period on each device, combined by the rules of
	// the system view, so a meter named under system.grid counts alone.
	perPeriod := make([][]system.Device, len(periods))
	partial := make([]bool, len(periods))
	for _, dev := range cfg.StationDevices() {
		// The counter when each period starts, at its first reading inside
		// it when data begins there, and at its last reading inside it.
		atStart, err := store.CounterAt(ctx, dev.ID, metrics.GridImportEnergyTotal, starts)
		if err != nil {
			return tariff.Report{}, err
		}
		last, err := store.CounterLast(ctx, dev.ID, metrics.GridImportEnergyTotal, starts, ends)
		if err != nil {
			return tariff.Report{}, err
		}
		first, err := store.CounterFirst(ctx, dev.ID, metrics.GridImportEnergyTotal, starts, ends)
		if err != nil {
			return tariff.Report{}, err
		}
		battery := driver.KindOf(a.DeviceDriver(dev.ID)) == driver.KindBattery
		for i := range periods {
			start, end := atStart[i], last[i]
			// Data that begins inside the period counts from its first
			// reading; the period is then partial.
			if start == nil && first[i] != nil {
				start, partial[i] = first[i], true
			}
			if start == nil || end == nil || *end < *start {
				continue
			}
			v := *end - *start
			perPeriod[i] = append(perPeriod[i], system.Device{ID: dev.ID, Battery: battery, Telemetry: []registers.DecodedValue{{
				ID: metrics.GridImportEnergyTotal, Canonical: metrics.GridImportEnergyTotal,
				Value: v, Rendered: strconv.FormatFloat(v, 'f', 3, 64),
			}}})
		}
	}
	usage := make([]tariff.Usage, len(periods))
	for i, devices := range perPeriod {
		for _, value := range system.Combine(devices, cfg.System) {
			if v, ok := value.Float(); ok && value.Canonical == metrics.GridImportEnergyTotal {
				usage[i] = tariff.Usage{KWh: v, Known: true, Partial: partial[i]}
			}
		}
	}
	return tr.BuildReport(now, periods, usage, firstDay), nil
}

const (
	// costRefresh is how often the cost of the grid import is worked out
	// again.
	costRefresh = 5 * time.Minute
	// tariffCheck is how often the loop looks for a changed tariff.
	tariffCheck = 5 * time.Second
)

// tariffLoop keeps the cost report of today and the month for the system
// view: worked out at the start, when the tariff changes and every
// costRefresh.
func (a *App) tariffLoop(ctx context.Context) error {
	ticker := time.NewTicker(tariffCheck)
	defer ticker.Stop()
	var last config.TariffConfig
	var at time.Time
	for {
		if current := a.GetConfig().Tariff; current != last || time.Since(at) >= costRefresh {
			last, at = current, time.Now()
			a.refreshCost(ctx)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// refreshCost works out the cost report again; without a tariff, or when
// that fails, there is none.
func (a *App) refreshCost(ctx context.Context) {
	report, err := a.GridCost(ctx, 1)
	if err != nil {
		a.setCostReport(nil)
		return
	}
	a.setCostReport(&report)
}

func (a *App) setCostReport(report *tariff.Report) {
	a.costMu.Lock()
	defer a.costMu.Unlock()
	a.costReport = report
}

// tariffValues returns the tariff zone now and the costs of the last report.
func (a *App) tariffValues(cfg config.Config, now time.Time) []registers.DecodedValue {
	tr, ok := cfg.Tariff.Tariff()
	if !ok {
		return nil
	}
	zone := tr.Zone(now)
	out := []registers.DecodedValue{{
		ID: metrics.TariffZone, Canonical: metrics.TariffZone, Name: "Tariff zone",
		Group: registers.GroupFast, Component: "sensor", Synthetic: true,
		Value: zone, Rendered: zone, UpdatedAt: now,
	}}
	a.costMu.Lock()
	report := a.costReport
	a.costMu.Unlock()
	if report == nil {
		return out
	}
	for _, cost := range []struct {
		metric, name string
		value        float64
	}{
		{metrics.GridCostToday, "Grid cost today", report.Today.Cost},
		{metrics.GridCostMonth, "Grid cost this month", report.Month.Cost},
	} {
		out = append(out, registers.DecodedValue{
			ID: cost.metric, Canonical: cost.metric, Name: cost.name,
			Group: registers.GroupFast, Component: "sensor", Synthetic: true,
			Unit: tr.Currency, Value: cost.value, Rendered: strconv.FormatFloat(cost.value, 'f', 2, 64),
			UpdatedAt: now,
		})
	}
	return out
}
