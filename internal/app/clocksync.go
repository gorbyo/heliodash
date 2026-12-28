// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"log"
	"math"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/hostclock"
	"github.com/gorbyo/heliodash/internal/inverterclock"
)

const (
	// clockSyncCheckInterval is how often the drifts are checked. The drift
	// is read at the slow poll, a minute by default.
	clockSyncCheckInterval = time.Minute
	// clockSyncRetry is the least time between two automatic syncs of one
	// device, whether the last one worked or not: a clock that drifts again
	// at once, or a sync that fails, is not retried every minute.
	clockSyncRetry = time.Hour
	// clockSyncMinStale is the least age at which a drift is too old to act
	// on; a longer slow poll raises it to three polls.
	clockSyncMinStale = 5 * time.Minute
	// clockSyncHostError caps the host clock's error bound that a sync
	// accepts, besides half the drift limit.
	clockSyncHostError = 10 * time.Second
)

// clockDrift is the latest drift of one device's clock.
type clockDrift struct {
	device  string
	seconds float64
	at      time.Time
}

// clockAutoSync corrects device clocks that two reads in a row show further
// off than the limit, only while the host clock is kept by NTP. One read is
// not enough: SRNE inverters now and then give a clock a whole minute behind,
// as if read when the seconds had turned to 00 and the minute had not.
type clockAutoSync struct {
	host func() (hostclock.Status, error)
	sync func(deviceID string) (inverterclock.DateTime, error)

	// last is when each device was last synced or tried.
	last map[string]time.Time
	// over is when the first of the reads past the limit was taken, for each
	// device whose latest read is past it.
	over map[string]time.Time
	// hostProblem is the last reason the host clock was not trusted, so it
	// is logged once and not every minute.
	hostProblem string
}

func newClockAutoSync(sync func(string) (inverterclock.DateTime, error)) *clockAutoSync {
	return &clockAutoSync{host: hostclock.Read, sync: sync, last: map[string]time.Time{}, over: map[string]time.Time{}}
}

// check syncs the devices whose fresh drift passes the limit for the second
// read in a row.
func (c *clockAutoSync) check(now time.Time, cfg config.ClockSyncConfig, staleAfter time.Duration, drifts []clockDrift) {
	if !cfg.Auto {
		return
	}
	limit := cfg.MaxDriftOrDefault()
	var due []clockDrift
	for _, drift := range drifts {
		if now.Sub(drift.at) > staleAfter || math.Abs(drift.seconds) <= limit.Seconds() {
			delete(c.over, drift.device)
			continue
		}
		first, seen := c.over[drift.device]
		if !seen {
			c.over[drift.device] = drift.at
			continue
		}
		if !drift.at.After(first) {
			continue // the same read as before
		}
		if last, ok := c.last[drift.device]; ok && now.Sub(last) < clockSyncRetry {
			continue
		}
		due = append(due, drift)
	}
	if len(due) == 0 {
		return
	}

	status, err := c.host()
	if err == nil {
		err = hostclock.Check(status, min(limit/2, clockSyncHostError))
	}
	if err != nil {
		if problem := err.Error(); problem != c.hostProblem {
			log.Printf("automatic clock sync waits: %s", problem)
			c.hostProblem = problem
		}
		return
	}
	if c.hostProblem != "" {
		log.Printf("automatic clock sync: the host clock is synchronised again")
		c.hostProblem = ""
	}

	for _, drift := range due {
		c.last[drift.device] = now
		log.Printf("automatic clock sync of %s: the clock is %+.0f s off, more than %s", drift.device, drift.seconds, limit)
		if _, err := c.sync(drift.device); err != nil {
			log.Printf("automatic clock sync of %s failed, next try in %s: %v", drift.device, clockSyncRetry, err)
		}
	}
}

// clockSyncLoop checks the device clocks every minute.
func (a *App) clockSyncLoop(ctx context.Context) error {
	syncer := newClockAutoSync(func(deviceID string) (inverterclock.DateTime, error) {
		return a.syncInverterClock(originClockSync, deviceID)
	})
	ticker := time.NewTicker(clockSyncCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		cfg := a.GetConfig()
		if !cfg.ClockSync.Auto {
			continue
		}
		staleAfter := max(3*cfg.Polling.SlowInterval.Duration, clockSyncMinStale)
		if cfg.WritesAllowed() {
			syncer.check(time.Now(), cfg.ClockSync, staleAfter, a.clockDrifts(cfg))
		}
	}
}

// clockDrifts returns the drift of each device that can sync its clock and
// reports the drift.
func (a *App) clockDrifts(cfg config.Config) []clockDrift {
	var drifts []clockDrift
	for _, dev := range cfg.Devices {
		drv := a.DeviceDriver(dev.ID)
		if _, ok := drv.(driver.ClockController); !ok || !driver.HasFeature(drv, driver.FeatureClock) {
			continue
		}
		reporter, ok := drv.(driver.ClockDriftReporter)
		if !ok || reporter.ClockDriftPoint() == "" {
			continue
		}
		snapshot, ok := a.DeviceSnapshot(dev.ID)
		if !ok {
			continue
		}
		value, ok := snapshot.Value(reporter.ClockDriftPoint())
		if !ok || value.UpdatedAt.IsZero() {
			continue
		}
		seconds, ok := value.Float()
		if !ok || math.IsNaN(seconds) {
			continue
		}
		drifts = append(drifts, clockDrift{device: dev.ID, seconds: seconds, at: value.UpdatedAt})
	}
	return drifts
}
