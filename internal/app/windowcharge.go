// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

const (
	// chargeTaper is how much longer than at full current a charge takes,
	// as the current falls near the top.
	chargeTaper = 1.15
	// chargeRetry is the pause after a start that failed, such as without
	// the grid.
	chargeRetry = 5 * time.Minute
	// minWindowSession is the shortest session worth starting.
	minWindowSession = 5 * time.Minute
	// longestOverrun bounds a session that goes on past an approximate end.
	longestOverrun = 12 * time.Hour
)

// chargeWindow is a span by whose end the battery is to be charged: a
// night, or the time before an outage.
type chargeWindow struct {
	start, end time.Time
	// early charges from the window's start instead of as late as possible.
	early bool
	// approximate says that the end is only foreseen, as an outage is: a
	// session goes on past it while the grid is there.
	approximate bool
}

// chargeTime is how long a charge to the target takes at the current that
// reaches the battery, 0 when it cannot be told.
func chargeTime(soc float64, target int, currentA, fullAh float64) time.Duration {
	if fullAh <= 0 || currentA <= 0 {
		return 0
	}
	missing := math.Max(float64(target)-soc, 0) / 100 * fullAh
	return time.Duration(missing / currentA * chargeTaper * float64(time.Hour))
}

// sessionTimeout is how long a session started now may last: to the window's
// end or, where that is approximate, at least half as long again as the charge
// takes, and half an hour for what no estimate knows.
func sessionTimeout(w chargeWindow, now time.Time, needed time.Duration) time.Duration {
	left := w.end.Sub(now)
	if w.approximate {
		allowed := needed*3/2 + 30*time.Minute
		if needed == 0 {
			allowed = longestOverrun
		}
		left = max(left, min(allowed, longestOverrun))
	}
	return left.Truncate(time.Minute)
}

// plannedStart is when a session must start to reach the target by the
// window's end less a margin: from the energy missing and the current that
// reaches the battery,
// when the battery's full capacity is known, else at the window's start, as
// for an early window.
func plannedStart(w chargeWindow, margin time.Duration, soc float64, target int, currentA, fullAh float64) time.Time {
	if w.early || fullAh <= 0 || currentA <= 0 {
		return w.start
	}
	start := w.end.Add(-margin - chargeTime(soc, target, currentA, fullAh))
	if start.Before(w.start) {
		return w.start
	}
	return start.Truncate(time.Minute)
}

// windowState is saved so that a restart does not handle a window twice.
type windowState struct {
	// Window is the end of the last window handled.
	Window time.Time `yaml:"window"`
	// Result says what happened: one of the window results.
	Result string `yaml:"result"`
	// SOC is the battery's then.
	SOC float64   `yaml:"soc"`
	At  time.Time `yaml:"at"`
	// Until is how long the session started in an approximate window may last,
	// also when the grid or the device goes in between.
	Until time.Time `yaml:"until,omitempty"`
	// Told is the start of the session last told of as stalled.
	Told time.Time `yaml:"told,omitempty"`
}

// What happened in a window.
const (
	windowStarted    = "started"
	windowWasStopped = "skipped_stopped"
	windowWasCharged = "skipped_charged"
	windowTooLate    = "skipped_too_late"
)

// windowCharger starts a storm charge session once in each window, late
// enough to reach the target by the window's end less margin.
type windowCharger struct {
	name    string
	path    string
	trigger string
	margin  time.Duration

	mu      sync.Mutex
	state   windowState
	planned time.Time
	// waitsFor is the start of the running session that the window's charge
	// is due after.
	waitsFor  time.Time
	retryAt   time.Time
	lastError string
}

// setMargin changes the margin, as when the configuration changes it.
func (w *windowCharger) setMargin(margin time.Duration) {
	w.mu.Lock()
	if w.margin != margin {
		w.margin, w.planned = margin, time.Time{}
	}
	w.mu.Unlock()
}

func openWindowCharger(name, path, trigger string, margin time.Duration) *windowCharger {
	w := &windowCharger{name: name, path: path, trigger: trigger, margin: margin}
	data, err := os.ReadFile(path)
	if err == nil {
		if err := yaml.Unmarshal(data, &w.state); err != nil {
			log.Printf("%s: ignoring %s: %v", name, path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Printf("%s: %v", name, err)
	}
	return w
}

func (w *windowCharger) finishLocked(window chargeWindow, result string, soc float64, now time.Time) {
	w.recordLocked(windowState{Window: window.end, Result: result, SOC: soc, At: now})
}

// recordLocked keeps and saves what happened.
func (w *windowCharger) recordLocked(state windowState) {
	w.state = state
	w.planned, w.waitsFor = time.Time{}, time.Time{}
	log.Printf("%s: %s at %s", w.name, state.Result, formatPercent(state.SOC))
	w.saveLocked()
}

func (w *windowCharger) saveLocked() {
	data, err := yaml.Marshal(&w.state)
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(w.path), 0o755); err == nil {
			err = os.WriteFile(w.path, data, 0o600)
		}
	}
	if err != nil {
		log.Printf("%s: save %s: %v", w.name, w.path, err)
	}
}

// handled reports whether the window was handled.
func (w *windowCharger) handledLocked(window chargeWindow) bool {
	return w.state.Window.Equal(window.end)
}

// cutShortLocked reports whether the session the charger started in the
// window ended as the grid went or the device stopped answering, at least
// chargeRetry ago. The state holds the last start, so a session started by
// hand since then is not taken up.
func (w *windowCharger) cutShortLocked(session stormcharge.Runtime, now time.Time) bool {
	return w.state.Result == windowStarted && session.Trigger == w.trigger && session.CutShort() &&
		!session.StartedAt.Before(w.state.At.Add(-time.Minute)) && now.Sub(session.UpdatedAt) >= chargeRetry
}

// endedInLocked reports whether a session that is over ended in the night, or,
// as the time before an outage is long, when that charge was due.
func (w *windowCharger) endedInLocked(window chargeWindow, session stormcharge.Runtime) bool {
	since := window.start
	if window.approximate {
		since = w.planned
	}
	return !session.UpdatedAt.Before(since)
}

// clear forgets the plan, outside a window or with the charger off.
func (w *windowCharger) clear() {
	w.mu.Lock()
	w.planned, w.waitsFor = time.Time{}, time.Time{}
	w.mu.Unlock()
}

// check starts the window's session when its time comes, and again when the
// grid or the device went during it and came back; now lies in the window.
func (w *windowCharger) check(a *App, manager *stormcharge.Manager, window chargeWindow, target int, current float64, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if now.Before(w.retryAt) {
		return
	}
	again := false
	if w.handledLocked(window) {
		if !w.cutShortLocked(manager.Session(), now) {
			return
		}
		// The grid or the connection is unsteady: go on at once.
		again, window.early = true, true
	}
	soc, full, ok := a.batteryLevel()
	if !ok {
		return
	}
	if again && (soc >= float64(target) || window.end.Sub(now) < minWindowSession) {
		return // the window stays as handled
	}
	net := netChargeCurrent(current, a.chargeDrain.average(now))
	w.planned = plannedStart(window, w.margin, soc, target, net, full)
	session := manager.Session()
	if !session.Active {
		waited := !w.waitsFor.IsZero() && session.StartedAt.Equal(w.waitsFor)
		w.waitsFor = time.Time{}
		result, _ := session.Result()
		if result == stormcharge.ResultCancelled && (waited || w.endedInLocked(window, session)) {
			// The user wants no charge now.
			w.finishLocked(window, windowWasStopped, soc, now)
			return
		}
		if result == stormcharge.ResultReachedVoltage && waited {
			w.finishLocked(window, windowWasCharged, soc, now)
			return
		}
	}
	if now.Before(w.planned) {
		return
	}
	if session.Active {
		// Its target may be lower, or the grid may go before it is done: see
		// once it is over what is left to charge.
		w.waitsFor = session.StartedAt
		return
	}
	if soc >= float64(target) {
		w.finishLocked(window, windowWasCharged, soc, now)
		return
	}
	if window.end.Sub(now).Truncate(time.Minute) < minWindowSession {
		w.finishLocked(window, windowTooLate, soc, now)
		return
	}
	timeout := sessionTimeout(window, now, chargeTime(soc, target, net, full))
	if err := w.startLocked(manager, target, current, timeout, now); err != nil {
		w.tellStalledLocked(a, session, target, soc, err, now)
		return
	}
	started := windowState{Window: window.end, Result: windowStarted, SOC: soc, At: now}
	if window.approximate {
		started.Until = now.Add(timeout)
	}
	w.recordLocked(started)
}

// resume goes on with the last session when the grid or the device went during
// it and came back, though its approximate window may be over: up to the time the session
// had from its start. The next window is not touched.
func (w *windowCharger) resume(a *App, manager *stormcharge.Manager, target int, current float64, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	left := w.state.Until.Sub(now).Truncate(time.Minute)
	session := manager.Session()
	if left < minWindowSession || now.Before(w.retryAt) || session.Active || !w.cutShortLocked(session, now) {
		return
	}
	soc, _, ok := a.batteryLevel()
	if !ok || soc >= float64(target) {
		return
	}
	if err := w.startLocked(manager, target, current, left, now); err != nil {
		w.tellStalledLocked(a, session, target, soc, err, now)
		return
	}
	again := w.state
	again.SOC, again.At = soc, now
	w.recordLocked(again)
}

// startLocked starts a session, or sets when to try again.
func (w *windowCharger) startLocked(manager *stormcharge.Manager, target int, current float64, timeout time.Duration, now time.Time) error {
	settings := stormcharge.Settings{TargetSOC: target, MaxCurrentA: current, Timeout: config.Duration{Duration: timeout}}
	if err := manager.StartAs(settings, w.trigger); err != nil {
		// Without the grid, or with the BMS limiting the current, try again
		// later in the window.
		w.retryAt = now.Add(chargeRetry)
		if err.Error() != w.lastError {
			log.Printf("%s could not start, trying again every %s: %v", w.name, chargeRetry, err)
			w.lastError = err.Error()
		}
		return err
	}
	w.lastError = ""
	return nil
}

// plan fills a status with the window's plan and the last window's result;
// before the window, the start is estimated from the battery now.
func (w *windowCharger) plan(a *App, status *stormcharge.PlanStatus, window chargeWindow, hasWindow bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	planned := w.planned
	handled := hasWindow && w.handledLocked(window)
	if planned.IsZero() && status.Enabled && hasWindow && !handled {
		if soc, full, ok := a.batteryLevel(); ok {
			net := netChargeCurrent(status.MaxCurrentA, a.chargeDrain.average(time.Now()))
			planned = plannedStart(window, w.margin, soc, status.TargetSOC, net, full)
		}
	}
	if !planned.IsZero() && !handled {
		status.PlannedStart = &planned
		status.Waiting = !w.waitsFor.IsZero()
	}
	if !w.state.Window.IsZero() {
		at, soc := w.state.At, w.state.SOC
		status.Last, status.LastAt, status.LastSOC = w.state.Result, &at, &soc
	}
}

// batteryLevel returns the system's SOC and the battery's full capacity,
// 0 when unknown.
func (a *App) batteryLevel() (float64, float64, bool) {
	values := a.SystemTelemetry()
	soc, ok := numberOf(values, metrics.BatterySOC)
	full, _ := numberOf(values, metrics.BatteryFullCapacity)
	return soc, full, ok
}

func (a *App) stormManager() *stormcharge.Manager {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.stormCharge
}

func numberOf(values []registers.DecodedValue, metric string) (float64, bool) {
	for _, value := range values {
		if value.Canonical == metric {
			v, ok := value.Float()
			return v, ok && !math.IsNaN(v)
		}
	}
	return 0, false
}

func formatPercent(v float64) string {
	return strconv.FormatFloat(math.Round(v), 'f', 0, 64) + "%"
}
