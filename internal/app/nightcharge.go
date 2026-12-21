package app

import (
	"context"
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
	"github.com/gorbyo/heliodash/internal/tariff"
)

const (
	// nightCheckEvery is how often the night plan is checked.
	nightCheckEvery = 30 * time.Second
	// nightMargin is how long before the night's end the session is meant
	// to be done, and nightTaper how much longer than at full current a
	// charge takes, as the current falls near the top.
	nightMargin = 30 * time.Minute
	nightTaper  = 1.15
	// nightRetry is the pause after a start that failed, such as without
	// the grid.
	nightRetry = 5 * time.Minute
	// minNightSession is the shortest session worth starting.
	minNightSession = 5 * time.Minute
)

// nightWindow is one night zone.
type nightWindow struct{ start, end time.Time }

// currentNight returns the night zone that holds now, if any.
func currentNight(tr tariff.Tariff, now time.Time) (nightWindow, bool) {
	if !tr.HasNight || tr.Zone(now) != tariff.ZoneNight {
		return nightWindow{}, false
	}
	end := tr.NextChange(now)
	start := time.Date(end.Year(), end.Month(), end.Day(), tr.NightStart, 0, 0, 0, end.Location())
	if !start.Before(end) {
		start = start.AddDate(0, 0, -1)
	}
	return nightWindow{start: start, end: end}, true
}

// nextNight returns the night zone that holds now, else the next one.
func nextNight(tr tariff.Tariff, now time.Time) (nightWindow, bool) {
	if night, ok := currentNight(tr, now); ok {
		return night, true
	}
	if !tr.HasNight {
		return nightWindow{}, false
	}
	return currentNight(tr, tr.NextChange(now))
}

// plannedStart is when a session must start to reach the target by the
// night's end less a margin: from the energy missing and the current, when
// the battery's full capacity is known, else at the night's start.
func plannedStart(night nightWindow, soc float64, target int, currentA, fullAh float64) time.Time {
	if fullAh <= 0 || currentA <= 0 {
		return night.start
	}
	missing := math.Max(float64(target)-soc, 0) / 100 * fullAh
	hours := missing / currentA * nightTaper
	start := night.end.Add(-nightMargin - time.Duration(hours*float64(time.Hour)))
	if start.Before(night.start) {
		return night.start
	}
	return start.Truncate(time.Minute)
}

// nightState is saved so that a restart does not run a night twice.
type nightState struct {
	// Night is the start of the last night handled.
	Night time.Time `yaml:"night"`
	// Result says what happened that night: one of the night results.
	Result string `yaml:"result"`
	// SOC is the battery's then.
	SOC float64   `yaml:"soc"`
	At  time.Time `yaml:"at"`
}

// What happened in a night.
const (
	nightStarted    = "started"
	nightWasRunning = "skipped_running"
	nightWasCharged = "skipped_charged"
	nightTooLate    = "skipped_too_late"
)

// nightCharger starts a storm charge session in the night zone.
type nightCharger struct {
	path string

	mu        sync.Mutex
	state     nightState
	planned   time.Time
	retryAt   time.Time
	lastError string
}

func nightChargePath(configPath string) string {
	return configPath + ".night-charge.yaml"
}

func openNightCharger(path string) *nightCharger {
	n := &nightCharger{path: path}
	data, err := os.ReadFile(path)
	if err == nil {
		if err := yaml.Unmarshal(data, &n.state); err != nil {
			log.Printf("night charge: ignoring %s: %v", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Printf("night charge: %v", err)
	}
	return n
}

func (n *nightCharger) finishLocked(night nightWindow, result string, soc float64, now time.Time) {
	n.state = nightState{Night: night.start, Result: result, SOC: soc, At: now}
	n.planned = time.Time{}
	log.Printf("night charge: %s at %s", result, formatPercent(soc))
	data, err := yaml.Marshal(&n.state)
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(n.path), 0o755); err == nil {
			err = os.WriteFile(n.path, data, 0o600)
		}
	}
	if err != nil {
		log.Printf("night charge: save %s: %v", n.path, err)
	}
}

// nightChargeLoop checks the night plan.
func (a *App) nightChargeLoop(ctx context.Context) error {
	ticker := time.NewTicker(nightCheckEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			a.checkNightCharge(now)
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
	n.mu.Lock()
	defer n.mu.Unlock()
	if !cfg.StormCharge.Night.Enabled || !ok || !inNight {
		n.planned = time.Time{}
		return
	}
	if n.state.Night.Equal(night.start) || now.Before(n.retryAt) {
		return
	}
	target, current := a.nightTarget(cfg, night)
	values := a.SystemTelemetry()
	soc, hasSOC := numberOf(values, metrics.BatterySOC)
	full, _ := numberOf(values, metrics.BatteryFullCapacity)
	if !hasSOC {
		return
	}
	n.planned = plannedStart(night, soc, target, current, full)
	if now.Before(n.planned) {
		return
	}
	if manager.IsActive() {
		n.finishLocked(night, nightWasRunning, soc, now)
		return
	}
	if soc >= float64(target) {
		n.finishLocked(night, nightWasCharged, soc, now)
		return
	}
	timeout := night.end.Sub(now).Truncate(time.Minute)
	if timeout < minNightSession {
		n.finishLocked(night, nightTooLate, soc, now)
		return
	}
	settings := stormcharge.Settings{TargetSOC: target, MaxCurrentA: current, Timeout: config.Duration{Duration: timeout}}
	if err := manager.StartAs(settings, stormcharge.TriggerNight); err != nil {
		// Without the grid, or with the BMS limiting the current, try again
		// later in the night.
		n.retryAt = now.Add(nightRetry)
		if err.Error() != n.lastError {
			log.Printf("night charge could not start, trying again every %s: %v", nightRetry, err)
			n.lastError = err.Error()
		}
		return
	}
	n.lastError = ""
	n.finishLocked(night, nightStarted, soc, now)
}

// nightStatus is the night plan for the storm charge status.
func (a *App) nightStatus(cfg config.Config, now time.Time) *stormcharge.NightStatus {
	tr, ok := cfg.Tariff.Tariff()
	if !ok || !tr.HasNight {
		return nil
	}
	night, hasNight := nextNight(tr, now)
	target, current := a.nightTarget(cfg, night)
	status := &stormcharge.NightStatus{Enabled: cfg.StormCharge.Night.Enabled, TargetSOC: target, MaxCurrentA: current}
	status.OutageAhead = hasNight && cfg.StormCharge.Night.FullBeforeOutage && a.outageAhead(cfg, night)
	if hasNight {
		status.NightStart, status.NightEnd = &night.start, &night.end
	}
	if n := a.nightCharger; n != nil {
		n.mu.Lock()
		planned := n.planned
		handled := hasNight && n.state.Night.Equal(night.start)
		// Before the night, an estimate from the battery now.
		if planned.IsZero() && status.Enabled && hasNight && !handled {
			values := a.SystemTelemetry()
			if soc, ok := numberOf(values, metrics.BatterySOC); ok {
				full, _ := numberOf(values, metrics.BatteryFullCapacity)
				planned = plannedStart(night, soc, target, current, full)
			}
		}
		if !planned.IsZero() && !handled {
			status.PlannedStart = &planned
		}
		if !n.state.Night.IsZero() {
			at, soc := n.state.At, n.state.SOC
			status.Last, status.LastAt, status.LastSOC = n.state.Result, &at, &soc
		}
		n.mu.Unlock()
	}
	return status
}

// nightTarget is the night's target SOC and current: the target is 100%
// when asked for before an outage the schedule shows.
func (a *App) nightTarget(cfg config.Config, night nightWindow) (int, float64) {
	target, current := cfg.StormCharge.NightTarget()
	if cfg.StormCharge.Night.FullBeforeOutage && a.outageAhead(cfg, night) {
		target = 100
	}
	return target, current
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
