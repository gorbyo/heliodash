// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"context"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

func TestChargeLog(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	a := outageTestApp(t, dir)
	t0 := time.Date(2026, 12, 22, 21, 0, 0, 5e8, time.UTC)
	track := func(session stormcharge.Runtime, now time.Time) []history.Event {
		t.Helper()
		if err := a.chargeLog.track(ctx, a, session, now); err != nil {
			t.Fatal(err)
		}
		events, err := a.history.Events(ctx, t0.Add(-time.Hour), t0.Add(48*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	if events := track(stormcharge.Runtime{Phase: stormcharge.PhaseIdle}, t0); len(events) != 0 {
		t.Fatalf("without a session: %+v", events)
	}

	session := stormcharge.Runtime{
		Active: true, Phase: stormcharge.PhaseCharging, Trigger: stormcharge.TriggerNight,
		Settings: stormcharge.Settings{TargetSOC: 95}, StartedAt: t0, StartSOC: 60, UpdatedAt: t0,
	}
	track(session, t0.Add(time.Second))
	events := track(session, t0.Add(11*time.Second))
	if len(events) != 1 || events[0].End != nil || *events[0].StartSOC != 60 || events[0].Trigger != "night" || events[0].TargetSOC != 95 {
		t.Fatalf("started: %+v", events)
	}

	// It ends while the panel is off, and is still recorded once.
	a.history.Close()
	a = outageTestApp(t, dir)
	soc := 95.0
	session.Active, session.Phase, session.Reason = false, stormcharge.PhaseCompleted, "target_reached"
	session.EndSOC, session.UpdatedAt = &soc, t0.Add(2*time.Hour)
	track(session, t0.Add(3*time.Hour))
	events = track(session, t0.Add(4*time.Hour))
	if len(events) != 1 || events[0].End == nil || !events[0].End.Equal(t0.Add(2*time.Hour).Truncate(time.Second)) ||
		*events[0].EndSOC != 95 || events[0].Result != stormcharge.ResultReached {
		t.Fatalf("ended: %+v", events)
	}

	// A start that fails again and again is one event.
	for i := range 3 {
		at := t0.Add(5*time.Hour + time.Duration(i)*5*time.Minute)
		failed := stormcharge.Runtime{Phase: stormcharge.PhaseError, Reason: "start_failed", Trigger: stormcharge.TriggerNight, StartedAt: at, UpdatedAt: at}
		track(failed, at)
		events = track(failed, at.Add(10*time.Second))
	}
	if len(events) != 2 || events[0].Result != stormcharge.ResultStartFailed || events[0].End == nil {
		t.Fatalf("failed starts: %+v", events)
	}
}
