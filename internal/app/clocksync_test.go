// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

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
	}
	return f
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
		f.syncer.check(now, config.ClockSyncConfig{}, stale, drifts)
		if len(f.synced) != 0 {
			t.Fatalf("synced %v", f.synced)
		}
	})

	t.Run("syncs fresh drifts past the limit, once an hour", func(t *testing.T) {
		f := newFakeClockSync()
		f.fail = true
		f.syncer.check(now, on, stale, drifts)
		if want := []string{"main", "behind"}; !slices.Equal(f.synced, want) {
			t.Fatalf("synced %v, want %v", f.synced, want)
		}
		f.syncer.check(now.Add(59*time.Minute), on, stale, drifts)
		if len(f.synced) != 2 {
			t.Fatalf("retried within the hour: %v", f.synced)
		}
		f.syncer.check(now.Add(time.Hour), on, stale, driftsAt(drifts, time.Hour))
		if len(f.synced) != 4 {
			t.Fatalf("did not retry after the hour: %v", f.synced)
		}
	})

	t.Run("custom limit", func(t *testing.T) {
		f := newFakeClockSync()
		f.syncer.check(now, config.ClockSyncConfig{Auto: true, MaxDrift: config.Duration{Duration: 10 * time.Second}}, stale, drifts)
		if want := []string{"main", "charger", "behind"}; !slices.Equal(f.synced, want) {
			t.Fatalf("synced %v, want %v", f.synced, want)
		}
	})

	t.Run("waits for the host clock", func(t *testing.T) {
		f := newFakeClockSync()
		f.host = hostclock.Status{Supported: true, Synced: false}
		f.syncer.check(now, on, stale, drifts)
		f.host = hostclock.Status{Supported: true, Synced: true, MaxError: 15 * time.Second}
		f.syncer.check(now, on, stale, drifts)
		f.host = hostclock.Status{}
		f.syncer.check(now, on, stale, drifts)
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

// driftsAt returns the drifts read again, shift later.
func driftsAt(drifts []clockDrift, shift time.Duration) []clockDrift {
	out := slices.Clone(drifts)
	for i := range out {
		out[i].at = out[i].at.Add(shift)
	}
	return out
}
