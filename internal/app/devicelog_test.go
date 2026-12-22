// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/history"
)

func TestDeviceLog(t *testing.T) {
	ctx := context.Background()
	store, err := history.Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	t0 := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	log := &deviceLog{}
	var answered time.Time
	// step is minute m, with the device answering or not.
	step := func(m int, answers bool, faults ...string) {
		t.Helper()
		now := t0.Add(time.Duration(m) * time.Minute)
		if answers {
			answered = now
		}
		r := deviceReading{id: "main", name: "SRNE Main", lastSuccess: answered, faults: faults, known: !answered.IsZero()}
		if err := log.track(ctx, store, []deviceReading{r}, deviceSilence, now); err != nil {
			t.Fatal(err)
		}
	}
	type want struct {
		kind       string
		start, end int // minutes, end -1 while it lasts
		detail     string
		sApx, eApx bool
	}
	check := func(when string, wants ...want) {
		t.Helper()
		events, err := store.Events(ctx, t0.Add(-time.Hour), t0.Add(24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != len(wants) {
			t.Fatalf("%s: %d events, want %d: %+v", when, len(events), len(wants), events)
		}
		for i, w := range wants {
			ev, end := events[i], -1
			if ev.End != nil {
				end = int(ev.End.Sub(t0) / time.Minute)
			}
			if ev.Kind != w.kind || int(ev.Start.Sub(t0)/time.Minute) != w.start || end != w.end || ev.Detail != w.detail ||
				ev.StartApprox != w.sApx || ev.EndApprox != w.eApx || ev.Name != "SRNE Main" {
				t.Errorf("%s: event %d = %+v, want %+v", when, i, ev, w)
			}
		}
	}

	for m := range 10 {
		step(m, true)
	}
	for m := 10; m < 14; m++ {
		step(m, false) // short: not recorded
	}
	step(14, true)
	check("a short silence")
	for m := 15; m < 30; m++ {
		step(m, false, "fault_code_1 19") // stale values do not count
	}
	step(30, true)
	offline := want{history.EventOffline, 14, 30, "", false, false}
	check("a long silence", offline)

	// A fault that comes and goes is one event, with every code once.
	step(31, true, "fault_code_1 19")
	step(32, true)
	step(33, true, "fault_code_1 19", "fault_code_2 4")
	step(34, true)
	step(38, true)
	check("a fault settling", want{history.EventFault, 31, -1, "fault_code_1 19, fault_code_2 4", false, false}, offline)
	step(39, true)
	fault := want{history.EventFault, 31, 34, "fault_code_1 19, fault_code_2 4", false, false}
	check("a fault over", fault, offline)

	// Both go on across a restart; what changed meanwhile is approximate.
	step(40, true, "fault_code_1 19")
	for m := 41; m < 50; m++ {
		step(m, false)
	}
	log, answered = &deviceLog{}, time.Time{}
	step(60, false)
	check("after a restart", want{history.EventOffline, 40, -1, "", false, false}, want{history.EventFault, 40, -1, "fault_code_1 19", false, false}, fault, offline)
	step(61, true)
	step(66, true)
	check("back after a restart", want{history.EventOffline, 40, 61, "", false, true}, want{history.EventFault, 40, 61, "fault_code_1 19", false, true}, fault, offline)

	// A device taken out ends its events.
	for m := 67; m < 80; m++ {
		step(m, false)
	}
	if err := log.track(ctx, store, nil, deviceSilence, t0.Add(80*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if open, err := store.OpenEvents(ctx, history.EventOffline); err != nil || len(open) != 0 {
		t.Fatalf("a device taken out: %+v, %v", open, err)
	}
}
