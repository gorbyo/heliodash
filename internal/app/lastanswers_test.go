// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/history"
)

// The watchdog restarts HelioDash before a silence is long enough to be
// recorded; the event still begins at the last answer.
func TestSilenceAcrossAWatchdogRestart(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	answered := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	a := watchdogApp("error", answered)
	a.configPath = filepath.Join(dir, "config.yaml")
	id := a.GetConfig().Devices[0].ID
	restart := answered.Add(2 * time.Minute)
	a.saveAnswers(restart)

	path := answersPath(a.configPath)
	if got := loadAnswers(path, restart.Add(time.Hour)); got != nil {
		t.Errorf("after a long pause: %v", got)
	}
	if got := loadAnswers(filepath.Join(dir, "none"), restart); got != nil {
		t.Errorf("without a file: %v", got)
	}

	store, err := history.Open(filepath.Join(dir, "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	// An open fault of the device does not get in the way.
	if _, err := store.AddEvent(ctx, history.Event{Kind: history.EventFault, Source: id, Start: answered}); err != nil {
		t.Fatal(err)
	}
	l := &deviceLog{answers: takeAnswers(path, restart.Add(5*time.Second))}
	if got := takeAnswers(path, restart.Add(10*time.Second)); got != nil {
		t.Errorf("the answers are there for a second restart: %v", got)
	}
	silent := []deviceReading{{id: id, name: "Main"}}
	for _, after := range []time.Duration{10 * time.Second, 2 * time.Minute, 4 * time.Minute} {
		if err := l.track(ctx, store, silent, deviceSilence, restart.Add(after)); err != nil {
			t.Fatal(err)
		}
	}
	events, err := store.OpenEvents(ctx, history.EventOffline)
	if err != nil || len(events) != 1 || !events[0].Start.Equal(answered) || events[0].StartApprox {
		t.Fatalf("events = %+v, %v", events, err)
	}
}
