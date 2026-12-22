// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/history"
)

const (
	// deviceSilence is how long a device must not answer to be recorded;
	// slow polling makes it longer.
	deviceSilence = 5 * time.Minute
	// faultSettle is how long a device must report no fault for the fault
	// to be over: one that comes and goes is one event.
	faultSettle = 5 * time.Minute
	// deviceSettle is the time after a start in which a change may have
	// come while HelioDash was off, so its time is approximate.
	deviceSettle = 2 * time.Minute
)

// deviceLog records the devices' faults and the times they do not answer as
// events of the history. It is used from one goroutine.
type deviceLog struct {
	ready   bool
	devices map[string]*deviceTrack
	// answers are the last answers before a watchdog restart.
	answers map[string]time.Time
	lastErr string
}

// deviceTrack is what the log follows of one device.
type deviceTrack struct {
	firstSeen  time.Time
	lastAnswer time.Time
	// offline and fault are the events that last, nil without one.
	offline, fault *history.Event
	// faultSeen is set once the fault was reported since the start, and
	// clearSince is when it was last gone.
	faultSeen  bool
	clearSince time.Time
}

// deviceReading is the state of a device at one time.
type deviceReading struct {
	id, name    string
	lastSuccess time.Time
	faults      []string
	known       bool
}

// trackDevices records the devices' faults and silences.
func (a *App) trackDevices(ctx context.Context, now time.Time, cfg config.Config) {
	if a.history == nil {
		return
	}
	readings := make([]deviceReading, 0, len(cfg.Devices))
	for _, dev := range cfg.Devices {
		reading := deviceReading{id: dev.ID, name: dev.Name}
		if snapshot, ok := a.DeviceSnapshot(dev.ID); ok {
			reading.lastSuccess = snapshot.Services["modbus"].LastSuccess
			if reporter, ok := a.DeviceDriver(dev.ID).(driver.FaultReporter); ok {
				reading.faults, reading.known = reporter.Faults(snapshot)
			}
		}
		readings = append(readings, reading)
	}
	if !a.deviceLog.ready {
		a.deviceLog.answers = loadAnswers(answersPath(a.configPath), now)
	}
	err := a.deviceLog.track(ctx, a.history, readings, max(deviceSilence, modbusWatchdogThreshold(cfg)), now)
	switch {
	case err == nil:
		a.deviceLog.lastErr = ""
	case ctx.Err() == nil && err.Error() != a.deviceLog.lastErr:
		a.deviceLog.lastErr = err.Error()
		log.Printf("device log: %v", err)
	}
}

func (l *deviceLog) track(ctx context.Context, store *history.Store, readings []deviceReading, silence time.Duration, now time.Time) error {
	if !l.ready {
		if err := l.load(ctx, store, now); err != nil {
			return err
		}
	}
	for _, r := range readings {
		d := l.devices[r.id]
		if d == nil {
			d = &deviceTrack{firstSeen: now}
			l.devices[r.id] = d
		}
		// Values without a new answer say nothing of the device now.
		answered := r.lastSuccess.After(d.lastAnswer)
		err := d.trackAnswer(ctx, store, r, silence, now)
		if err != nil {
			return err
		}
		if answered && r.known {
			if err := d.trackFault(ctx, store, r, now); err != nil {
				return err
			}
		}
	}
	// A device taken out of the configuration ends its events.
	for id, d := range l.devices {
		if slices.ContainsFunc(readings, func(r deviceReading) bool { return r.id == id }) {
			continue
		}
		for _, open := range []**history.Event{&d.offline, &d.fault} {
			if err := endEvent(ctx, store, open, now, true); err != nil {
				return err
			}
		}
		delete(l.devices, id)
	}
	return nil
}

// load takes up the events that lasted when HelioDash stopped.
func (l *deviceLog) load(ctx context.Context, store *history.Store, now time.Time) error {
	devices := map[string]*deviceTrack{}
	for _, kind := range []string{history.EventOffline, history.EventFault} {
		events, err := store.OpenEvents(ctx, kind)
		if err != nil {
			return err
		}
		for _, ev := range events {
			d := devices[ev.Source]
			if d == nil {
				d = &deviceTrack{firstSeen: now}
				devices[ev.Source] = d
			}
			if kind == history.EventOffline {
				d.offline = &ev
			} else {
				d.fault = &ev
			}
		}
	}
	for id, at := range l.answers {
		if devices[id] == nil {
			devices[id] = &deviceTrack{firstSeen: now}
		}
		devices[id].lastAnswer = at
	}
	l.devices, l.ready = devices, true
	return nil
}

// trackAnswer records a silence once it is long enough, from the last answer
// on, and its end.
func (d *deviceTrack) trackAnswer(ctx context.Context, store *history.Store, r deviceReading, silence time.Duration, now time.Time) error {
	if r.lastSuccess.After(d.lastAnswer) {
		d.lastAnswer = r.lastSuccess
	}
	since, approx := d.lastAnswer, false
	if since.IsZero() {
		since, approx = d.firstSeen, true
	}
	if now.Sub(since) > silence {
		if d.offline != nil {
			return nil
		}
		ev, err := store.AddEvent(ctx, history.Event{
			Kind: history.EventOffline, Source: r.id, Start: since,
			EventData: history.EventData{Name: r.name, StartApprox: approx},
		})
		if err == nil {
			d.offline = &ev
		}
		return err
	}
	if d.lastAnswer.IsZero() {
		return nil
	}
	return endEvent(ctx, store, &d.offline, d.lastAnswer, now.Sub(d.firstSeen) < deviceSettle)
}

// trackFault records a fault while the device reports one, with its codes
// for the owner.
func (d *deviceTrack) trackFault(ctx context.Context, store *history.Store, r deviceReading, now time.Time) error {
	if len(r.faults) == 0 {
		if d.fault == nil {
			return nil
		}
		if d.clearSince.IsZero() {
			d.clearSince = now
		}
		if now.Sub(d.clearSince) < faultSettle {
			return nil
		}
		return endEvent(ctx, store, &d.fault, d.clearSince, !d.faultSeen)
	}
	d.clearSince, d.faultSeen = time.Time{}, true
	if d.fault == nil {
		ev, err := store.AddEvent(ctx, history.Event{
			Kind: history.EventFault, Source: r.id, Start: now,
			EventData: history.EventData{Name: r.name, Detail: strings.Join(r.faults, ", "), StartApprox: now.Sub(d.firstSeen) < deviceSettle},
		})
		if err == nil {
			d.fault = &ev
		}
		return err
	}
	ev := *d.fault
	codes := strings.Split(ev.Detail, ", ")
	for _, fault := range r.faults {
		if !slices.Contains(codes, fault) {
			codes = append(codes, fault)
		}
	}
	if ev.Detail = strings.Join(codes, ", "); ev.Detail == d.fault.Detail {
		return nil
	}
	if err := store.UpdateEvent(ctx, ev); err != nil {
		return err
	}
	d.fault = &ev
	return nil
}

// endEvent ends the event open points to, if there is one.
func endEvent(ctx context.Context, store *history.Store, open **history.Event, at time.Time, approx bool) error {
	if *open == nil {
		return nil
	}
	ev := **open
	ev.End, ev.EndApprox = &at, approx
	if err := store.UpdateEvent(ctx, ev); err != nil {
		return err
	}
	*open = nil
	return nil
}
