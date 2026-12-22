// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

func TestNoteTexts(t *testing.T) {
	now := time.Date(2026, 12, 19, 23, 10, 0, 0, time.Local)
	start, end := now.Add(-128*time.Minute), now.Add(-5*time.Minute)
	yes, high, low := true, 78.4, 61.0
	outage := history.Event{Kind: history.EventOutage, Start: start, EventData: history.EventData{StartSOC: &high, EndSOC: &low, Planned: &yes}}
	ended := outage
	ended.End = &end
	fault := history.Event{Kind: history.EventFault, Source: "main", Start: start, EventData: history.EventData{Name: "Main", Detail: "code 19"}}
	silent := history.Event{Kind: history.EventOffline, Source: "main", Start: start, End: &end, EventData: history.EventData{Name: "Main"}}
	charge := func(result string) history.Event {
		return history.Event{Kind: history.EventCharge, Start: start, End: &end, EventData: history.EventData{StartSOC: &low, EndSOC: &high, Result: result}}
	}

	for _, tt := range []struct {
		name     string
		ev       history.Event
		extras   noteExtras
		event    string
		want     string
		priority notify.Priority
	}{
		{"outage", outage, noteExtras{lasts: 560 * time.Minute, plannedEnd: end.Add(time.Hour)}, noteOutageStarted,
			"Світло зникло|З 21:02. Батарея 78%, вистачить приблизно на 9 год 20 хв. За графіком до 20.12 00:05.", notify.Urgent},
		{"outage over", ended, noteExtras{}, noteOutageEnded, "Світло є|З 23:05, не було 2 год 3 хв. Батарея 61%.", notify.Normal},
		{"fault", fault, noteExtras{}, noteFaultStarted,
			"Main: несправність|Пристрій повідомляє про несправність з 21:02. Подробиці в панелі, у розділі «Історія».", notify.Urgent},
		{"answers", silent, noteExtras{}, noteOfflineEnded, "Main знову відповідає|Відповіді не було 2 год 3 хв.", notify.Normal},
		{"charged", charge(stormcharge.ResultReached), noteExtras{}, noteChargeEnded, "Заряд від мережі завершено|Батарея 61% → 78% за 2 год 3 хв.", notify.Quiet},
		{"grid lost", charge(stormcharge.ResultGridLost), noteExtras{}, noteChargeEnded, "Заряд від мережі зупинився|Зникло світло. Батарея 61% → 78% за 2 год 3 хв.", notify.Normal},
	} {
		msg, ok := (noteWriter{lang: "uk", now: now}).event(tt.ev, tt.extras)
		if got := msg.Title + "|" + msg.Text; !ok || got != tt.want || msg.Event != tt.event || msg.Priority != tt.priority {
			t.Errorf("%s: %q %s %s", tt.name, got, msg.Event, msg.Priority)
		}
	}
	if _, ok := (noteWriter{now: now}).event(charge(stormcharge.ResultCancelled), noteExtras{}); ok {
		t.Error("a cancelled charge was told of")
	}
	running := charge("")
	running.End = nil
	if _, ok := (noteWriter{now: now}).event(running, noteExtras{}); ok {
		t.Error("the start of a charge was told of")
	}
}

// TestNoteTextsNeverEmpty also finds a phrase filled with too few or too
// many values.
func TestNoteTextsNeverEmpty(t *testing.T) {
	now := time.Now()
	end, no, soc := now, false, 50.0
	for _, lang := range []string{"", "en", "uk"} {
		w := noteWriter{lang: lang, now: now}
		messages := []notify.Message{w.test(), w.batteryLow(19, time.Hour), w.batteryLow(19, 0)}
		for _, kind := range []string{history.EventOutage, history.EventFault, history.EventOffline, history.EventCharge} {
			for _, result := range []string{"", stormcharge.ResultReached, stormcharge.ResultReachedVoltage, stormcharge.ResultTimeout, stormcharge.ResultGridLost,
				stormcharge.ResultDeviceLost, stormcharge.ResultStartFailed, stormcharge.ResultFault, stormcharge.ResultError} {
				for _, data := range []history.EventData{{Result: result}, {Result: result, StartSOC: &soc, EndSOC: &soc, Planned: &no, StartApprox: true}} {
					ev := history.Event{Kind: kind, Source: "inv", Start: now.Add(-30 * time.Hour), EventData: data}
					for _, ev.End = range []*time.Time{nil, &end} {
						if msg, ok := w.event(ev, noteExtras{}); ok {
							messages = append(messages, msg)
						}
					}
				}
			}
		}
		for _, msg := range messages {
			if msg.Title == "" || msg.Text == "" || strings.Contains(msg.Title+msg.Text, "%!") {
				t.Errorf("%q %s: %q %q", lang, msg.Event, msg.Title, msg.Text)
			}
		}
	}
	for key := range noteTexts["en"] {
		if noteTexts["uk"][key] == "" {
			t.Errorf("no Ukrainian for %s", key)
		}
	}
}

type toldBattery struct{ low bool }

func (b *toldBattery) BatteryLow() bool       { return b.low }
func (b *toldBattery) SetBatteryLow(low bool) { b.low = low }

func TestLowBatteryIsToldOfOnce(t *testing.T) {
	var w noteWatch
	told := &toldBattery{}
	now := time.Now()
	for i, step := range []struct {
		after time.Duration
		soc   float64
		want  bool
	}{
		{0, 0, false},                               // one wrong reading
		{10 * time.Second, 60, false},               //
		{time.Minute, 20, false},                    // low, not yet for long
		{3 * time.Minute, 20, true},                 //
		{4 * time.Minute, 19, false},                // told already
		{5 * time.Minute, 22, false},                // back over the limit, not charged
		{6 * time.Minute, 20, false},                //
		{9 * time.Minute, 20, false},                //
		{10 * time.Minute, 25, false},               // charged
		{11 * time.Minute, 20, false},               //
		{11*time.Minute + batteryLowHold, 20, true}, // low again
	} {
		if got := w.low(now.Add(step.after), step.soc, 20, told); got != step.want {
			t.Errorf("step %d: %t, want %t", i, got, step.want)
		}
	}
}

func TestNoteEventLeavesOutTheOldAndTheSkipped(t *testing.T) {
	a := outageTestApp(t, t.TempDir())
	var sent []string
	a.noteMQTT = func(msg notify.Message) { sent = append(sent, msg.Event) }
	a.notifier = notify.Open(t.TempDir()+"/q.json", func() notify.Config { return notify.Config{} })
	a.cfg.Devices = []config.DeviceConfig{{ID: "main", Name: "Main"}}
	now := time.Now()
	old := now.Add(-noteMaxAge - time.Hour)

	a.noteEvent(history.Event{Kind: history.EventOutage, Start: now})
	a.noteEvent(history.Event{Kind: history.EventOutage, Start: old})
	a.noteEvent(history.Event{Kind: history.EventOutage, Start: old, End: &now})
	a.noteEvent(history.Event{Kind: history.EventOffline, Source: "main", Start: old, End: &now})
	a.noteEvent(history.Event{Kind: history.EventOffline, Source: "gone", Start: old, End: &now})
	a.cfg.Notifications.Skip = []string{notify.KindOutage}
	a.noteEvent(history.Event{Kind: history.EventOutage, Start: now})
	if got := strings.Join(sent, " "); got != "outage_started outage_ended offline_ended" {
		t.Errorf("sent %s", got)
	}
}
