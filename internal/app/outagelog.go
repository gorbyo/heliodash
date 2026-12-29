// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"log"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/metrics"
)

const (
	// outageScheduleSlack is how much before its scheduled start an outage
	// still counts as the scheduled one: schedules are approximate.
	outageScheduleSlack = 30 * time.Minute
	// outageScheduleAge is how old a schedule may be to tell that an outage
	// was not in it.
	outageScheduleAge = 24 * time.Hour
	// outageMinuteGap is the longest gap in the minute averages across
	// which a change of the grid still has a known time.
	outageMinuteGap = 5 * time.Minute
	// outageSplitGap is the longest gap an outage in the minute averages
	// is taken to last through.
	outageSplitGap = time.Hour
	// outageSOCWindow is how far from an outage's start or end a state of
	// charge in the history still stands for it.
	outageSOCWindow = 5 * time.Minute
)

// outageLog records the outages as events of the history. It is used from
// one goroutine.
type outageLog struct {
	ready   bool
	open    *history.Event
	lastErr string
}

// trackOutage records the outage's start or end when the grid changed.
func (a *App) trackOutage(ctx context.Context, now time.Time, cfg config.Config) {
	if a.history == nil || a.grid == nil {
		return
	}
	err := a.outageLog.track(ctx, a, now, cfg)
	switch {
	case err == nil:
		a.outageLog.lastErr = ""
	case ctx.Err() == nil && err.Error() != a.outageLog.lastErr:
		// A failing database fails every time; log each new error once.
		a.outageLog.lastErr = err.Error()
		log.Printf("outage log: %v", err)
	}
}

func (l *outageLog) track(ctx context.Context, a *App, now time.Time, cfg config.Config) error {
	if !l.ready {
		if err := a.importOutages(ctx, now, cfg); err != nil {
			return err
		}
		open, err := a.history.OpenEvent(ctx, history.EventOutage)
		if err != nil {
			return err
		}
		l.open, l.ready = open, true
	}
	state, since, approx := a.grid.change()
	switch {
	case l.open != nil && a.grid.neverSeen():
		// Taken for an outage by HelioDash before 0.20.
		if err := a.history.DeleteEvent(ctx, l.open.ID); err != nil {
			return err
		}
		log.Printf("outage: the one since %s removed, as this station never had a grid", l.open.Start.Format(time.DateTime))
		l.open = nil
	case state == gridOff && l.open == nil:
		if since.IsZero() {
			since, approx = now, true
		}
		ev, err := a.history.AddEvent(ctx, history.Event{
			Kind: history.EventOutage, Source: history.System, Start: since,
			EventData: history.EventData{
				StartSOC:    a.batterySOCAt(ctx, since, now),
				Planned:     a.outageWasPlanned(cfg, since, now),
				StartApprox: approx,
			},
		})
		if err != nil {
			return err
		}
		l.open = &ev
	case state == gridOn && l.open != nil:
		if since.IsZero() || since.Before(l.open.Start) {
			since, approx = now, true
		}
		ev := *l.open
		ev.End, ev.EndApprox = &since, approx
		ev.EndSOC = a.batterySOCAt(ctx, since, now)
		if err := a.history.UpdateEvent(ctx, ev); err != nil {
			return err
		}
		l.open = nil
		log.Printf("outage: %s to %s, %s", ev.Start.Format(time.TimeOnly), since.Format(time.TimeOnly), since.Sub(ev.Start).Round(time.Second))
	}
	return nil
}

// outageWasPlanned reports whether a schedule had an outage at start, nil
// without a schedule or for a start long past, whose schedule is gone.
func (a *App) outageWasPlanned(cfg config.Config, start, now time.Time) *bool {
	if !cfg.Outages.Enabled() || now.Sub(start) > outageScheduleSlack {
		return nil
	}
	o := a.outageOverview(cfg, now)
	known := false
	for _, source := range o.Sources {
		known = known || (source.FetchedAt != nil && now.Sub(*source.FetchedAt) <= outageScheduleAge)
	}
	if !known {
		return nil
	}
	_, planned := o.Current(start)
	if !planned {
		next, ok := o.Next(start)
		planned = ok && next.Start.Sub(start) <= outageScheduleSlack
	}
	return &planned
}

// batterySOCAt returns the system battery's state of charge at t: the
// present one for a time just past, else the history's, nil without one.
func (a *App) batterySOCAt(ctx context.Context, t, now time.Time) *float64 {
	if now.Sub(t) <= time.Minute {
		for _, value := range a.SystemTelemetry() {
			if value.Canonical != metrics.BatterySOC {
				continue
			}
			if soc, ok := value.Float(); ok && !math.IsNaN(soc) && now.Sub(value.UpdatedAt) <= gridStaleAfter {
				return &soc
			}
		}
	}
	minutes, err := a.history.MinuteMax(ctx, []string{history.System}, []string{metrics.BatterySOC}, t.Add(-outageSOCWindow), t.Add(outageSOCWindow))
	if err != nil {
		return nil
	}
	return nearestMinute(minutes, t)
}

func nearestMinute(minutes map[int64]float64, t time.Time) *float64 {
	var best *float64
	var distance int64
	for at, v := range minutes {
		if d := max(at-t.Unix(), t.Unix()-at); best == nil || d < distance {
			best, distance = &v, d
		}
	}
	return best
}

// importOutages works out the outages before HelioDash kept them, once,
// from the minute averages of the grid voltage.
func (a *App) importOutages(ctx context.Context, now time.Time, cfg config.Config) error {
	done, err := a.history.EventsImported(ctx)
	if err != nil || done {
		return err
	}
	sources, names := gridVoltageSeries(cfg)
	minutes, err := a.history.MinuteMax(ctx, sources, names, now.Add(-cfg.History.MinuteRetention()), now)
	if err != nil {
		return err
	}
	events := outagesFromMinutes(minutes)
	for i := range events {
		events[i].StartSOC = a.batterySOCAt(ctx, events[i].Start, now)
		if events[i].End != nil {
			events[i].EndSOC = a.batterySOCAt(ctx, *events[i].End, now)
		}
	}
	if err := a.history.ImportEvents(ctx, events); err != nil {
		return err
	}
	if len(events) > 0 {
		log.Printf("outage log: %d past outages found in the history", len(events))
	}
	return nil
}

// outagesFromMinutes finds the outages in the minute averages of the grid
// voltage, by the thresholds of gridReading. The last one has no end when
// the minutes end within it. Without a minute with the grid there is none.
func outagesFromMinutes(minutes map[int64]float64) []history.Event {
	var out []history.Event
	var open *history.Event
	var last, lastOn int64 // the minutes last seen, and last with the grid
	gap := int64(outageMinuteGap / time.Second)
	end := func(t int64, approx bool) {
		at := time.Unix(t, 0)
		open.End, open.EndApprox = &at, approx
		out = append(out, *open)
		open = nil
	}
	for _, t := range slices.Sorted(maps.Keys(minutes)) {
		volts := minutes[t]
		if open != nil && t-last > int64(outageSplitGap/time.Second) {
			end(last+60, true)
		}
		switch {
		case volts >= gridOnVolts:
			if open != nil {
				if t-last > gap {
					end(last+60, true)
				} else {
					end(t, false)
				}
			}
			lastOn = t
		case volts <= gridOffVolts && open == nil:
			// The minute the grid went in averages between the thresholds.
			start, approx := lastOn+60, false
			if lastOn == 0 || t-lastOn > gap {
				start, approx = t, true
			}
			open = &history.Event{
				Kind: history.EventOutage, Source: history.System, Start: time.Unix(start, 0),
				EventData: history.EventData{StartApprox: approx},
			}
		}
		last = t
	}
	if open != nil {
		out = append(out, *open)
	}
	if lastOn == 0 {
		return nil
	}
	return out
}

// HistoryEvents returns the events between from and to, the latest first.
func (a *App) HistoryEvents(ctx context.Context, from, to time.Time) ([]history.Event, error) {
	store, err := a.historyStore()
	if err != nil {
		return nil, err
	}
	return store.Events(ctx, from, to)
}
