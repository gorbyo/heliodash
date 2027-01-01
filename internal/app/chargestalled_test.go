// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

// TestChargeStalled: a charge that was cut short and cannot go on is told of
// once, and not while the outage itself is the reason.
func TestChargeStalled(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name      string
		reason    string
		ended     time.Duration // ago
		gridState string
		gridSince time.Duration // ago
		hasGrid   bool          // at the inverter
		skip      bool
		past      bool // the outage's time is over
		want      bool
	}{
		{name: "the inverter's breaker is off", reason: "modbus_lost", ended: 40 * time.Minute, gridState: gridOn, gridSince: 3 * time.Hour, want: true},
		{name: "past the outage's time", reason: "modbus_lost", ended: 40 * time.Minute, gridState: gridOn, gridSince: 3 * time.Hour, past: true, want: true},
		{name: "after an outage", reason: "grid_lost", ended: 3 * time.Hour, gridState: gridOn, gridSince: 35 * time.Minute, want: true},
		{name: "not long yet", reason: "modbus_lost", ended: 10 * time.Minute, gridState: gridOn, gridSince: 3 * time.Hour},
		{name: "the power is only just back", reason: "grid_lost", ended: 3 * time.Hour, gridState: gridOn, gridSince: 5 * time.Minute},
		{name: "the power is out", reason: "grid_lost", ended: 3 * time.Hour, gridState: gridOff, gridSince: 3 * time.Hour},
		{name: "it goes on", reason: "modbus_lost", ended: 40 * time.Minute, gridState: gridOn, gridSince: 3 * time.Hour, hasGrid: true},
		{name: "stopped by the user", reason: "manual_cancel", ended: 40 * time.Minute, gridState: gridOn, gridSince: 3 * time.Hour},
		{name: "messages on charging are off", reason: "modbus_lost", ended: 40 * time.Minute, gridState: gridOn, gridSince: 3 * time.Hour, skip: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := now.Add(-4 * time.Hour)
			a, manager := endedSession(t, stormcharge.TriggerOutage, tc.reason, started, now.Add(-tc.ended), 82, !tc.hasGrid)
			a.grid.state, a.grid.since, a.grid.fresh, a.grid.seen = tc.gridState, now.Add(-tc.gridSince), true, true
			a.notifier = notify.Open(filepath.Join(t.TempDir(), "queue.json"), func() notify.Config { return notify.Config{} })
			if tc.skip {
				a.cfg.Notifications.Skip = []string{notify.KindCharge}
			}
			var sent []notify.Message
			a.noteMQTT = func(msg notify.Message) { sent = append(sent, msg) }

			path := filepath.Join(t.TempDir(), "outage.yaml")
			window := chargeWindow{start: now.Add(-10 * time.Hour), end: now.Add(2 * time.Hour), approximate: true}
			last := windowState{Window: window.end, Result: windowStarted, SOC: 80, At: started, Until: now.Add(6 * time.Hour)}
			try := func(w *windowCharger, now time.Time) {
				if !tc.past {
					w.check(a, manager, window, 97, 30, now)
				}
				w.resume(a, manager, 97, 30, now)
			}
			w := openOutageCharger(path)
			w.recordLocked(last)
			try(w, now)
			try(w, now.Add(chargeRetry))
			// Nor again after a restart of HelioDash.
			try(openOutageCharger(path), now.Add(2*chargeRetry))

			if !tc.want {
				if len(sent) > 0 {
					t.Fatalf("sent %+v", sent)
				}
				return
			}
			if len(sent) != 1 || sent[0].Event != noteChargeStalled {
				t.Fatalf("sent %+v, want one message", sent)
			}
			for _, part := range []string{"82%", "97%", "breaker"} {
				if !strings.Contains(sent[0].Text, part) {
					t.Errorf("no %q in %q", part, sent[0].Text)
				}
			}
		})
	}
}
