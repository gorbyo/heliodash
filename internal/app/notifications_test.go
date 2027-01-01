// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/outages"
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
		messages := []notify.Message{w.test(), w.overdue(outages.Expected{Until: now}, &soc, 0), w.overdue(outages.Expected{Until: now, Entered: true}, nil, 0), w.chargeStalled(stalledCharge{since: now, target: 95, noGrid: true}), w.batteryLow(19, time.Hour), w.batteryLow(19, 0)}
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

func TestOverdueOutage(t *testing.T) {
	a := outageTestApp(t, t.TempDir())
	path := t.TempDir() + "/expected.json"
	a.expected = openExpectedReturn(path)
	a.notifier = notify.Open(t.TempDir()+"/q.json", func() notify.Config { return notify.Config{} })
	var sent []string
	a.noteMQTT = func(msg notify.Message) { sent = append(sent, msg.Event+" "+msg.Text) }
	queue := outages.SourceConfig{Type: outages.TypeOutageDataUA, Region: "kyiv-region", Group: "6.1"}
	cfg := config.Config{Outages: config.OutagesConfig{Sources: []outages.SourceConfig{queue}}}
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
	at := func(hour, minute int) time.Time { return day.Add(time.Duration(hour*60+minute) * time.Minute) }
	a.outages.store(queue, outages.Result{Events: []outages.Event{
		{Kind: outages.KindPlanned, Start: at(14, 0), End: at(16, 30)},
		{Kind: outages.KindPlanned, Start: at(23, 30), End: at(24, 0)},
	}}, at(12, 0))
	step := func(now time.Time, reading string) {
		t.Helper()
		a.grid.observe(now, reading)
		a.watchOverdue(now, cfg)
	}
	off := func(since time.Time) {
		step(since.Add(-time.Minute), gridOn)
		step(since, gridOff)
		step(since.Add(gridSettle), gridOff)
	}
	expect := func(want ...string) {
		t.Helper()
		if strings.Join(sent, "|") != strings.Join(want, "|") {
			t.Errorf("sent %q, want %q", sent, want)
		}
		sent = nil
	}

	// It goes on past the schedule: told once, across a restart too.
	off(at(14, 11))
	step(at(16, 44), gridOff)
	expect()
	step(at(16, 45), gridOff)
	step(at(16, 50), gridOff)
	expect("outage_overdue By the schedule it was due at 16:30.")
	a.expected = openExpectedReturn(path)
	step(at(17, 0), gridOff)
	expect()

	// What the owner enters goes before the schedule.
	entered := outages.Expected{Until: at(20, 30), Entered: true}
	if err := a.expected.change(func(s *expectedSaved) { s.Entered = &entered }); err != nil {
		t.Fatal(err)
	}
	if got, ok := a.expectedEnd(cfg, at(14, 11), at(17, 5)); !ok || got != entered {
		t.Errorf("expected %+v", got)
	}
	step(at(20, 40), gridOff)
	expect()
	step(at(20, 46), gridOff)
	expect("outage_overdue It was expected by 20:30.")

	// It ends with the outage.
	step(at(21, 0), gridOn)
	step(at(21, 1), gridOn)
	if got := openExpectedReturn(path).get(); got != (expectedSaved{}) {
		t.Errorf("kept %+v after the outage", got)
	}

	// One a little before the schedule is the schedule's; another is not.
	if got, ok := a.expectedEnd(cfg, at(13, 45), at(13, 50)); !ok || !got.Until.Equal(at(16, 30)) {
		t.Errorf("early outage: %+v, %t", got, ok)
	}
	if got, ok := a.expectedEnd(cfg, at(12, 0), at(12, 30)); ok {
		t.Errorf("unplanned outage: %+v", got)
	}
}
