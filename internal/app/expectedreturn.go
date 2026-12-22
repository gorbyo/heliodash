// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/outages"
)

// overdueAfter is how long after the time the power was to come back an
// outage that goes on is told of: the times are approximate.
const overdueAfter = 15 * time.Minute

// expectedReturn keeps what is known of the end of the outage that is on:
// when the owner said the power comes back, and which time was already told
// of as overdue. Both end with the outage.
type expectedReturn struct {
	path string

	mu    sync.Mutex
	saved expectedSaved
}

type expectedSaved struct {
	Entered *outages.Expected `json:"entered,omitempty"`
	Told    time.Time         `json:"told,omitzero"`
}

func expectedPath(configPath string) string { return configPath + ".expected-return.json" }

func openExpectedReturn(path string) *expectedReturn {
	e := &expectedReturn{path: path}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &e.saved)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("outages: ignoring %s: %v", path, err)
		e.saved = expectedSaved{}
	}
	return e
}

func (e *expectedReturn) get() expectedSaved {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.saved
}

// change applies fn and writes the file when that changed something.
func (e *expectedReturn) change(fn func(*expectedSaved)) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	before := e.saved
	fn(&e.saved)
	if e.saved == before {
		return nil
	}
	data, err := json.Marshal(e.saved)
	if err == nil {
		err = os.WriteFile(e.path, data, 0o600)
	}
	return err
}

// expectedEnd returns when the power is to come back in the outage that
// began at since: what the owner entered, else the end of the schedule's
// last outage that has begun, or was about to when the power went.
func (a *App) expectedEnd(cfg config.Config, since, now time.Time) (outages.Expected, bool) {
	if a.expected != nil {
		if entered := a.expected.get().Entered; entered != nil {
			return *entered, true
		}
	}
	if since.IsZero() {
		since = now
	}
	// The overview as of the start still has the outages over since.
	o := a.outageOverview(cfg, since)
	ev, found := o.Current(since)
	for t := since; ; {
		next, ok := o.Next(t)
		if !ok || (next.Start.After(now) && next.Start.Sub(since) > outageScheduleSlack) {
			break
		}
		ev, found, t = next, true, next.Start
	}
	return outages.Expected{Until: ev.End}, found
}

// watchOverdue tells once of an outage that goes on after the power was to
// be back.
func (a *App) watchOverdue(now time.Time, cfg config.Config) {
	if a.expected == nil || a.grid == nil {
		return
	}
	state, since := a.grid.status()
	var err error
	switch state {
	case gridOn:
		err = a.expected.change(func(s *expectedSaved) { *s = expectedSaved{} })
	case gridOff:
		end, ok := a.expectedEnd(cfg, since, now)
		if !ok || now.Sub(end.Until) < overdueAfter || a.expected.get().Told.Equal(end.Until) {
			return
		}
		err = a.expected.change(func(s *expectedSaved) { s.Told = end.Until })
		if a.notifier == nil || !cfg.Notifications.Sends(notify.KindOutage) {
			break
		}
		values := a.SystemTelemetry()
		var soc *float64
		if v, ok := freshMetric(values, metrics.BatterySOC, now); ok {
			soc = &v
		}
		a.sendNote(noteWriter{lang: cfg.Notifications.Language, now: now}.overdue(end, soc, batteryLasts(values, now)))
	}
	if err != nil {
		log.Printf("outages: save the expected return: %v", err)
	}
}

// ExpectReturn keeps when the power comes back, read from text; an empty
// text forgets it. It holds for the outage that is on.
func (a *App) ExpectReturn(text string) error {
	if text == "" {
		return a.expected.change(func(s *expectedSaved) { s.Entered = nil })
	}
	if state, _ := a.grid.status(); state != gridOff {
		return errors.New("the power is not out now")
	}
	entered, err := outages.ParseNotice(text, time.Now(), time.Local)
	if err != nil {
		return err
	}
	return a.expected.change(func(s *expectedSaved) { s.Entered = &entered })
}
