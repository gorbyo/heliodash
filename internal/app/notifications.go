// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/registers"
)

const (
	// noteMaxAge is how old an event may be when it is recorded and still
	// be told of: one from while HelioDash was off may be long past.
	noteMaxAge = 6 * time.Hour
	// batteryLowHold is how long the state of charge must stay low to
	// count, so that one wrong reading does not.
	batteryLowHold = 2 * time.Minute
	// batteryLowRise is how much above the limit, in percent, the battery
	// must charge to be told of again.
	batteryLowRise = 5
)

// noteWatch follows the battery for the message of a low one. It is used
// from one goroutine.
type noteWatch struct {
	lowSince time.Time
}

// noteEvent sends the message of an event of the history that began or
// ended.
func (a *App) noteEvent(ev history.Event) {
	cfg, now := a.GetConfig(), time.Now()
	at := ev.Start
	if ev.End != nil {
		at = *ev.End
	}
	if a.notifier == nil || !cfg.Notifications.Sends(ev.Kind) || now.Sub(at) > noteMaxAge {
		return
	}
	if ev.Kind == history.EventFault || ev.Kind == history.EventOffline {
		// Taking a device out of the configuration ends its events, which
		// does not mean that it answers.
		if _, ok := cfg.Device(ev.Source); !ok {
			return
		}
	}
	var extras noteExtras
	if ev.Kind == history.EventOutage && ev.End == nil {
		extras.lasts = batteryLasts(a.SystemTelemetry(), now)
		if ev.Planned != nil && *ev.Planned {
			extras.plannedEnd = a.plannedOutageEnd(cfg, now)
		}
	}
	if msg, ok := (noteWriter{lang: cfg.Notifications.Language, now: now}).event(ev, extras); ok {
		a.sendNote(msg)
	}
}

// sendNote hands a message to the channels and to Home Assistant.
func (a *App) sendNote(msg notify.Message) {
	a.notifier.Send(msg)
	if a.noteMQTT != nil {
		a.noteMQTT(msg)
	}
}

// plannedOutageEnd returns when the schedule ends the outage that is on, or
// about to be, zero without one.
func (a *App) plannedOutageEnd(cfg config.Config, now time.Time) time.Time {
	o := a.outageOverview(cfg, now)
	if ev, ok := o.Current(now); ok {
		return ev.End
	}
	if ev, ok := o.Next(now); ok && ev.Start.Sub(now) <= outageScheduleSlack {
		return ev.End
	}
	return time.Time{}
}

// batteryLasts returns the estimate of the battery's runtime, zero without.
func batteryLasts(values []registers.DecodedValue, now time.Time) time.Duration {
	minutes, ok := freshMetric(values, metrics.BatteryRuntime, now)
	if !ok {
		return 0
	}
	return time.Duration(minutes) * time.Minute
}

func freshMetric(values []registers.DecodedValue, metric string, now time.Time) (float64, bool) {
	i := slices.IndexFunc(values, func(v registers.DecodedValue) bool { return v.Canonical == metric })
	if i < 0 || now.Sub(values[i].UpdatedAt) > gridStaleAfter {
		return 0, false
	}
	number, ok := values[i].Float()
	return number, ok && !math.IsNaN(number)
}

// watchLowBattery tells once of a battery that is low.
func (a *App) watchLowBattery(now time.Time, cfg config.Config) {
	if a.notifier == nil || !cfg.Notifications.Sends(notify.KindLowBattery) {
		return
	}
	values := a.SystemTelemetry()
	soc, ok := freshMetric(values, metrics.BatterySOC, now)
	if !ok {
		a.noteWatch.lowSince = time.Time{}
		return
	}
	if a.noteWatch.low(now, soc, float64(cfg.Notifications.LowSOCOrDefault()), a.notifier) {
		a.sendNote(noteWriter{lang: cfg.Notifications.Language, now: now}.batteryLow(soc, batteryLasts(values, now)))
	}
}

// low reports whether the battery became low, once until it is charged.
func (w *noteWatch) low(now time.Time, soc, limit float64, told interface {
	BatteryLow() bool
	SetBatteryLow(bool)
}) bool {
	if soc > limit {
		w.lowSince = time.Time{}
		if soc >= math.Min(limit+batteryLowRise, 100) {
			told.SetBatteryLow(false)
		}
		return false
	}
	if w.lowSince.IsZero() {
		w.lowSince = now
	}
	if told.BatteryLow() || now.Sub(w.lowSince) < batteryLowHold {
		return false
	}
	told.SetBatteryLow(true)
	return true
}

// NotificationStatus returns how the notification channels do.
func (a *App) NotificationStatus() []notify.Status { return a.notifier.Status() }

// TestNotification sends a test message by cfg, which need not be saved.
func (a *App) TestNotification(ctx context.Context, cfg notify.Config) []notify.Result {
	return notify.Test(ctx, cfg, noteWriter{lang: cfg.Language, now: time.Now()}.test())
}
