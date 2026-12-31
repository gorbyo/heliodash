// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/outages"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

const (
	// outageMargin is how long before an outage its session is meant to be
	// done, and outageLead how long before it a session may start at the
	// earliest.
	outageMargin = 15 * time.Minute
	outageLead   = 12 * time.Hour
)

func outageChargePath(configPath string) string {
	return configPath + ".outage-charge.yaml"
}

func openOutageCharger(path string) *windowCharger {
	return openWindowCharger("charge before outage", path, stormcharge.TriggerOutage, outageMargin)
}

// outageWindow is the time before the next planned outage, from the lead
// before it up to its start; ok is false without one ahead.
func outageWindow(o outages.Overview, now time.Time) (chargeWindow, outages.Event, bool) {
	next, ok := o.Next(now)
	if !ok {
		return chargeWindow{}, outages.Event{}, false
	}
	return chargeWindow{start: next.Start.Add(-outageLead), end: next.Start, approximate: true}, next, true
}

// checkOutageCharge starts the session before the next planned outage when
// its time comes.
func (a *App) checkOutageCharge(now time.Time) {
	c, manager := a.outageCharger, a.stormManager()
	if c == nil || manager == nil {
		return
	}
	cfg := a.GetConfig()
	if !cfg.StormCharge.BeforeOutage.Enabled || !cfg.Outages.Enabled() || !cfg.WritesAllowed() {
		c.clear()
		return
	}
	target, current := cfg.StormCharge.BeforeOutageTarget()
	if window, _, ok := outageWindow(a.outageOverview(cfg, now), now); ok && !now.Before(window.start) {
		c.setMargin(cfg.StormCharge.BeforeOutage.FinishBefore())
		c.check(a, manager, window, target, current, now)
	} else {
		c.clear()
	}
	// The last outage's time may have passed while the grid was there, and the
	// grid gone for a moment since.
	c.resume(a, manager, target, current, now)
}

// outageChargeStatus is the plan before the next outage for the storm
// charge status.
func (a *App) outageChargeStatus(cfg config.Config, now time.Time) *stormcharge.PlanStatus {
	if !cfg.Outages.Enabled() {
		return nil
	}
	target, current := cfg.StormCharge.BeforeOutageTarget()
	status := &stormcharge.PlanStatus{Enabled: cfg.StormCharge.BeforeOutage.Enabled, TargetSOC: target, MaxCurrentA: current}
	window, _, ok := outageWindow(a.outageOverview(cfg, now), now)
	if ok {
		status.Start, status.End = &window.start, &window.end
	}
	if a.outageCharger != nil {
		a.outageCharger.setMargin(cfg.StormCharge.BeforeOutage.FinishBefore())
		a.outageCharger.plan(a, status, window, ok)
	}
	return status
}
