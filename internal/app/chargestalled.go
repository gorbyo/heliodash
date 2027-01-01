// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

// chargeStalledAfter is how long a planned charge that was cut short may fail
// to go on before it is told of.
const chargeStalledAfter = 30 * time.Minute

// stalledCharge is a planned charge that was cut short and cannot go on.
type stalledCharge struct {
	since  time.Time
	soc    float64
	target int
	// noGrid says that the inverter has no grid, though there is one.
	noGrid bool
}

// tellStalledLocked tells once of a session that was cut short and still
// cannot go on: a start of it has just failed with err. Without the grid, or
// with a silent inverter, it waits: those are told of on their own.
func (w *windowCharger) tellStalledLocked(a *App, session stormcharge.Runtime, target int, soc float64, err error, now time.Time) {
	cfg := a.GetConfig()
	if a.notifier == nil || !cfg.Notifications.Sends(notify.KindCharge) ||
		!w.cutShortLocked(session, now) || w.state.Told.Equal(session.StartedAt) {
		return
	}
	if online, known := a.DeviceOnline(a.StormDeviceID()); known && !online {
		return
	}
	state, gridSince := a.grid.status()
	if state != gridOn || now.Sub(gridSince) < chargeStalledAfter || now.Sub(session.UpdatedAt) < chargeStalledAfter {
		return
	}
	w.state.Told = session.StartedAt
	w.saveLocked()
	a.sendNote(noteWriter{lang: cfg.Notifications.Language, now: now}.chargeStalled(stalledCharge{
		since: session.UpdatedAt, soc: soc, target: target, noGrid: errors.Is(err, driver.ErrNoGrid),
	}))
}
