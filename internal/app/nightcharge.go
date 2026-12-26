// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/stormcharge"
	"github.com/gorbyo/heliodash/internal/tariff"
)

const (
	// chargeCheckEvery is how often the charge plans are checked.
	chargeCheckEvery = 30 * time.Second
	// nightMargin is how long before the night's end its session is meant
	// to be done.
	nightMargin = 30 * time.Minute
)

// currentNight returns the night zone that holds now, if any.
func currentNight(tr tariff.Tariff, now time.Time) (chargeWindow, bool) {
	if !tr.HasNight || tr.Zone(now) != tariff.ZoneNight {
		return chargeWindow{}, false
	}
	end := tr.NextChange(now)
	start := time.Date(end.Year(), end.Month(), end.Day(), tr.NightStart, 0, 0, 0, end.Location())
	if !start.Before(end) {
		start = start.AddDate(0, 0, -1)
	}
	return chargeWindow{start: start, end: end}, true
}

// nextNight returns the night zone that holds now, else the next one.
func nextNight(tr tariff.Tariff, now time.Time) (chargeWindow, bool) {
	if night, ok := currentNight(tr, now); ok {
		return night, true
	}
	if !tr.HasNight {
		return chargeWindow{}, false
	}
	return currentNight(tr, tr.NextChange(now))
}

func nightChargePath(configPath string) string {
	return configPath + ".night-charge.yaml"
}

func openNightCharger(path string) *windowCharger {
	return openWindowCharger("night charge", path, stormcharge.TriggerNight, nightMargin)
}

// chargePlanLoop checks the night and before-outage charge plans.
func (a *App) chargePlanLoop(ctx context.Context) error {
	ticker := time.NewTicker(chargeCheckEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			a.checkNightCharge(now)
			a.checkOutageCharge(now)
		}
	}
}

// checkNightCharge starts tonight's session when its time comes.
func (a *App) checkNightCharge(now time.Time) {
	n, manager := a.nightCharger, a.stormManager()
	if n == nil || manager == nil {
		return
	}
	cfg := a.GetConfig()
	tr, ok := cfg.Tariff.Tariff()
	night, inNight := currentNight(tr, now)
	if !cfg.StormCharge.Night.Enabled || !ok || !inNight || !cfg.WritesAllowed() {
		n.clear()
		return
	}
	night, target, current := a.nightPlan(cfg, night)
	n.check(a, manager, night, target, current, now)
}

// nightStatus is the night plan for the storm charge status.
func (a *App) nightStatus(cfg config.Config, now time.Time) *stormcharge.PlanStatus {
	tr, ok := cfg.Tariff.Tariff()
	if !ok || !tr.HasNight {
		return nil
	}
	night, hasNight := nextNight(tr, now)
	night, target, current := a.nightPlan(cfg, night)
	status := &stormcharge.PlanStatus{Enabled: cfg.StormCharge.Night.Enabled, TargetSOC: target, MaxCurrentA: current}
	status.OutageAhead = hasNight && night.early
	if hasNight {
		status.Start, status.End = &night.start, &night.end
	}
	if a.nightCharger != nil {
		a.nightCharger.plan(a, status, night, hasNight)
	}
	return status
}

// nightPlan is the night with its target SOC and current. When asked for
// before an outage the schedule shows, the target is 100% and the charge
// starts with the night: the price is the same all night, and an outage may
// come hours before its time.
func (a *App) nightPlan(cfg config.Config, night chargeWindow) (chargeWindow, int, float64) {
	target, current := cfg.StormCharge.NightTarget()
	if cfg.StormCharge.Night.FullBeforeOutage && a.outageAhead(cfg, night) {
		night.early, target = true, 100
	}
	return night, target, current
}
