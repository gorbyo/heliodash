// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"context"
	"log"
	"time"

	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

// chargeLog records the storm charge sessions as events of the history. It
// follows the manager's present or last session, so one that ended while
// HelioDash was off is still recorded. It is used from one goroutine.
type chargeLog struct {
	ready bool
	last  *history.Event // the last session recorded
	// skipped is the start of a session left out, see track.
	skipped time.Time
	lastErr string
}

// trackCharge records the start or end of a storm charge session.
func (a *App) trackCharge(ctx context.Context, now time.Time) {
	manager := a.stormManager()
	if a.history == nil || manager == nil {
		return
	}
	err := a.chargeLog.track(ctx, a, manager.Session(), now)
	switch {
	case err == nil:
		a.chargeLog.lastErr = ""
	case ctx.Err() == nil && err.Error() != a.chargeLog.lastErr:
		a.chargeLog.lastErr = err.Error()
		log.Printf("storm charge log: %v", err)
	}
}

func (l *chargeLog) track(ctx context.Context, a *App, session stormcharge.Runtime, now time.Time) error {
	if !l.ready {
		last, err := a.history.LastEvent(ctx, history.EventCharge)
		if err != nil {
			return err
		}
		l.last, l.ready = last, true
	}
	// Events keep whole seconds.
	started := session.StartedAt.Truncate(time.Second)
	known := l.last != nil && l.last.Start.Equal(started)

	if l.last != nil && l.last.End == nil && (!known || !session.Active) {
		ev := *l.last
		if known {
			a.endCharge(ctx, &ev, session, now)
		} else {
			// The session file is gone or holds another session.
			end := now
			if started.After(ev.Start) {
				end = started
			}
			ev.End, ev.EndApprox = &end, true
		}
		if err := a.history.UpdateEvent(ctx, ev); err != nil {
			return err
		}
		l.last = &ev
	}
	if known || session.StartedAt.IsZero() || started.Equal(l.skipped) || (l.last != nil && started.Before(l.last.Start)) {
		return nil
	}

	ev := history.Event{
		Kind: history.EventCharge, Source: a.StormDeviceID(), Start: started,
		EventData: history.EventData{Trigger: session.Trigger, TargetSOC: session.Settings.TargetSOC},
	}
	if session.StartSOC > 0 {
		ev.StartSOC = &session.StartSOC
	}
	if !session.Active {
		a.endCharge(ctx, &ev, session, now)
		// A plan tries a failed start again every few minutes: once is enough.
		if ev.Result == stormcharge.ResultStartFailed && l.last != nil && l.last.Result == ev.Result && l.last.Trigger == ev.Trigger &&
			started.Sub(l.last.Start) < 24*time.Hour {
			l.skipped = started
			return nil
		}
	}
	ev, err := a.history.AddEvent(ctx, ev)
	if err != nil {
		return err
	}
	l.last = &ev
	return nil
}

// endCharge fills in the end of a session that is over.
func (a *App) endCharge(ctx context.Context, ev *history.Event, session stormcharge.Runtime, now time.Time) {
	end := session.UpdatedAt.Truncate(time.Second)
	if end.Before(ev.Start) {
		end = now
	}
	ev.End = &end
	ev.Result, ev.Detail = session.Result()
	if ev.EndSOC = session.EndSOC; ev.EndSOC == nil {
		// Sessions before this version did not keep it.
		ev.EndSOC = a.batterySOCAt(ctx, end, now)
	}
}
