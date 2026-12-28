// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/hostclock"
	"github.com/gorbyo/heliodash/internal/inverterclock"
)

type fakeClockSync struct {
	syncer *clockAutoSync
	host   hostclock.Status
	synced []string
	fail   bool
}

func newFakeClockSync() *fakeClockSync {
	f := &fakeClockSync{host: hostclock.Status{Supported: true, Synced: true, MaxError: time.Second}}
	f.syncer = &clockAutoSync{
		host: func() (hostclock.Status, error) { return f.host, nil },
		sync: func(id string) (inverterclock.DateTime, error) {
			f.synced = append(f.synced, id)
			if f.fail {
				return inverterclock.DateTime{}, errors.New("timeout")
			}
			return inverterclock.DateTime{}, nil
		},
		last: map[string]time.Time{},
		over: map[string]time.Time{},
	}
	return f
}

// checkTwice checks the drifts as read a minute before and as read now.
func (f *fakeClockSync) checkTwice(now time.Time, cfg config.ClockSyncConfig, stale time.Duration, drifts []clockDrift) {
	f.syncer.check(now.Add(-time.Minute), cfg, stale, driftsAt(drifts, -time.Minute))
	f.syncer.check(now, cfg, stale, drifts)
}

func TestClockAutoSync(t *testing.T) {
	now := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	on := config.ClockSyncConfig{Auto: true}
	stale := 5 * time.Minute
	drifts := []clockDrift{
		{device: "main", seconds: 42, at: now.Add(-time.Minute)},
		{device: "charger", seconds: -12, at: now.Add(-time.Minute)},
		{device: "old", seconds: 300, at: now.Add(-10 * time.Minute)},
		{device: "behind", seconds: -31, at: now.Add(-time.Minute)},
	}

	t.Run("off by default", func(t *testing.T) {
		f := newFakeClockSync()
		f.checkTwice(now, config.ClockSyncConfig{}, stale, drifts)
		if len(f.synced) != 0 {
			t.Fatalf("synced %v", f.synced)
		}
	})

	t.Run("syncs fresh drifts past the limit, once an hour", func(t *testing.T) {
		f := newFakeClockSync()
		f.fail = true
		f.checkTwice(now, on, stale, drifts)
		if want := []string{"main", "behind"}; !slices.Equal(f.synced, want) {
			t.Fatalf("synced %v, want %v", f.synced, want)
		}
		f.syncer.check(now.Add(59*time.Minute), on, stale, drifts)
		if len(f.synced) != 2 {
			t.Fatalf("retried within the hour: %v", f.synced)
		}
		f.checkTwice(now.Add(time.Hour), on, stale, driftsAt(drifts, time.Hour))
		if len(f.synced) != 4 {
			t.Fatalf("did not retry after the hour: %v", f.synced)
		}
	})

	t.Run("custom limit", func(t *testing.T) {
		f := newFakeClockSync()
		f.checkTwice(now, config.ClockSyncConfig{Auto: true, MaxDrift: config.Duration{Duration: 10 * time.Second}}, stale, drifts)
		if want := []string{"main", "charger", "behind"}; !slices.Equal(f.synced, want) {
			t.Fatalf("synced %v, want %v", f.synced, want)
		}
	})

	t.Run("waits for the host clock", func(t *testing.T) {
		f := newFakeClockSync()
		f.host = hostclock.Status{Supported: true, Synced: false}
		f.checkTwice(now, on, stale, drifts)
		f.host = hostclock.Status{Supported: true, Synced: true, MaxError: 15 * time.Second}
		f.checkTwice(now, on, stale, drifts)
		f.host = hostclock.Status{}
		f.checkTwice(now, on, stale, drifts)
		if len(f.synced) != 0 {
			t.Fatalf("synced with an untrusted host clock: %v", f.synced)
		}
		// Waiting does not count as a try.
		f.host = hostclock.Status{Supported: true, Synced: true, MaxError: 2 * time.Second}
		f.syncer.check(now.Add(time.Minute), on, stale, driftsAt(drifts, time.Minute))
		if want := []string{"main", "behind"}; !slices.Equal(f.synced, want) {
			t.Fatalf("synced %v, want %v", f.synced, want)
		}
	})
}

// A read as the inverter's minute turns shows its clock a minute behind; on
// srne_main such reads gave -63 s and -68 s for clocks 3 s and 8 s behind.
func TestClockAutoSyncNeedsTwoReads(t *testing.T) {
	start := time.Date(2026, 12, 28, 9, 25, 0, 0, time.UTC)
	on := config.ClockSyncConfig{Auto: true}
	stale := 5 * time.Minute
	type read struct {
		seconds float64
		minute  int // when the clock was read
	}
	for _, tc := range []struct {
		name  string
		reads []read // one for each check, a minute apart
		want  int
	}{
		{"one read a minute behind", []read{{-3, 0}, {-63, 1}, {-3, 2}, {-3, 3}}, 0},
		{"two such reads apart", []read{{-63, 0}, {-3, 1}, {-63, 2}, {-3, 3}}, 0},
		{"the same read checked again", []read{{-63, 0}, {-63, 0}, {-3, 2}}, 0},
		{"a stale read between", []read{{-63, 0}, {-63, -9}, {-63, 2}}, 0},
		{"a clock really off", []read{{-40, 0}, {-40, 1}, {-40, 2}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeClockSync()
			for i, r := range tc.reads {
				drift := clockDrift{device: "main", seconds: r.seconds, at: start.Add(time.Duration(r.minute) * time.Minute)}
				f.syncer.check(start.Add(time.Duration(i)*time.Minute), on, stale, []clockDrift{drift})
			}
			if len(f.synced) != tc.want {
				t.Fatalf("synced %d times, want %d", len(f.synced), tc.want)
			}
		})
	}
}

// driftsAt returns the drifts read again, shift later.
func driftsAt(drifts []clockDrift, shift time.Duration) []clockDrift {
	out := slices.Clone(drifts)
	for i := range out {
		out[i].at = out[i].at.Add(shift)
	}
	return out
}
