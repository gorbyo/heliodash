// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/outages"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

// The events a message tells of; Home Assistant's event entity lists them.
const (
	noteOutageStarted  = "outage_started"
	noteOutageOverdue  = "outage_overdue"
	noteOutageEnded    = "outage_ended"
	noteChargeEnded    = "charge_ended"
	noteChargeStalled  = "charge_stalled"
	noteFaultStarted   = "fault_started"
	noteFaultEnded     = "fault_ended"
	noteOfflineStarted = "offline_started"
	noteOfflineEnded   = "offline_ended"
	noteBatteryLow     = "battery_low"
	noteTest           = "test"
)

// noteEvents are all of them.
var noteEvents = []string{
	noteOutageStarted, noteOutageOverdue, noteOutageEnded, noteChargeEnded, noteChargeStalled, noteFaultStarted, noteFaultEnded,
	noteOfflineStarted, noteOfflineEnded, noteBatteryLow, noteTest,
}

// noteTexts are the phrases of the messages by language. One missing in a
// language is taken in English; offlineLasted falls back to lasted.
var noteTexts = map[string]map[string]string{
	"en": {
		"outageStarted": "The power is out", "outageEnded": "The power is back",
		"overdue": "The power is not back yet", "dueSchedule": "By the schedule it was due at %s.", "dueEntered": "It was expected by %s.",
		"since": "Since %s.", "sinceAbout": "Since about %s.", "from": "From %s, it was out for %s.",
		"battery": "Battery %s.", "batteryLasts": "Battery %s, enough for about %s.",
		"planned": "By the schedule until %s.", "plannedStart": "It was in the schedule.", "unplanned": "It was not in the schedule.",
		"faultStarted": "%s: a fault", "faultStartedText": "The device reports a fault since %s. The details are in the panel, under History.",
		"faultEnded": "%s: the fault is over", "lasted": "It lasted %s.",
		"offlineStarted": "%s does not answer", "offlineEnded": "%s answers again",
		"batteryLow": "The battery is low", "at": "At %s.",
		"chargeDone": "The grid charge is done", "chargeStopped": "The grid charge stopped", "chargeFailed": "The grid charge did not start",
		"chargeStalled": "The grid charge has not gone on", "chargeCut": "It was cut short at %s. Battery %s, the target is %s.",
		"noGridThere": "The power is on, but the inverter has no grid: check its breaker.", "stillTrying": "HelioDash keeps trying.",
		"chargeRange": "Battery %s → %s, in %s.", "chargeTook": "It took %s.",
		"timeout": "The time ran out before the target.", "grid_lost": "The power went out.",
		"device_lost": "The inverter stopped answering.", "fault": "The inverter reported a fault.",
		"error":   "An error came up: the details are in the panel.",
		"details": "The details are in the panel, under History.",
		"test":    "HelioDash: a test message", "testText": "Notifications work.",
		"day": "d", "hour": "h", "minute": "min", "moment": "less than a minute",
	},
	"uk": {
		"outageStarted": "Світло зникло", "outageEnded": "Світло є",
		"overdue": "Світло ще не повернулося", "dueSchedule": "За графіком мало з'явитися о %s.", "dueEntered": "Очікувалося до %s.",
		"since": "З %s.", "sinceAbout": "Приблизно з %s.", "from": "З %s, не було %s.",
		"battery": "Батарея %s.", "batteryLasts": "Батарея %s, вистачить приблизно на %s.",
		"planned": "За графіком до %s.", "plannedStart": "Відключення було у графіку.", "unplanned": "У графіку цього відключення не було.",
		"faultStarted": "%s: несправність", "faultStartedText": "Пристрій повідомляє про несправність з %s. Подробиці в панелі, у розділі «Історія».",
		"faultEnded": "%s: несправність минула", "lasted": "Тривала %s.",
		"offlineStarted": "%s не відповідає", "offlineEnded": "%s знову відповідає", "offlineLasted": "Відповіді не було %s.",
		"batteryLow": "Низький заряд батареї", "at": "Станом на %s.",
		"chargeDone": "Заряд від мережі завершено", "chargeStopped": "Заряд від мережі зупинився", "chargeFailed": "Заряд від мережі не почався",
		"chargeStalled": "Заряд від мережі не відновився", "chargeCut": "Перервався о %s. Батарея %s, ціль %s.",
		"noGridThere": "Світло є, але інвертор не бачить мережі: перевірте його автомат.", "stillTrying": "HelioDash пробує далі.",
		"chargeRange": "Батарея %s → %s за %s.", "chargeTook": "Тривав %s.",
		"timeout": "Час вийшов раніше, ніж батарея досягла цілі.", "grid_lost": "Зникло світло.",
		"device_lost": "Інвертор перестав відповідати.", "fault": "Інвертор повідомив про несправність.",
		"error":   "Сталася помилка: подробиці в панелі.",
		"details": "Подробиці в панелі, у розділі «Історія».",
		"test":    "HelioDash: перевірка", "testText": "Сповіщення працюють.",
		"day": "д", "hour": "год", "minute": "хв", "moment": "менше хвилини",
	},
}

// noteWriter writes the messages in one language.
type noteWriter struct {
	lang string
	now  time.Time
}

func (w noteWriter) text(key string, args ...any) string {
	phrase, ok := noteTexts[w.lang][key]
	if !ok {
		phrase = noteTexts["en"][key]
	}
	if len(args) == 0 {
		return phrase
	}
	return fmt.Sprintf(phrase, args...)
}

// clock is a time of day, with the date when it is another day's.
func (w noteWriter) clock(t time.Time) string {
	t, now := t.Local(), w.now.Local()
	if t.YearDay() != now.YearDay() || t.Year() != now.Year() {
		return t.Format("02.01 15:04")
	}
	return t.Format("15:04")
}

func (w noteWriter) duration(d time.Duration) string {
	minutes := int(d.Round(time.Minute).Minutes())
	if minutes < 1 {
		return w.text("moment")
	}
	var parts []string
	for _, unit := range []struct {
		size int
		name string
	}{{24 * 60, "day"}, {60, "hour"}, {1, "minute"}} {
		if n := minutes / unit.size; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, w.text(unit.name)))
			minutes %= unit.size
		}
	}
	return strings.Join(parts, " ")
}

func percent(soc float64) string { return fmt.Sprintf("%d%%", int(math.Round(soc))) }

// batteryNote tells the state of charge, and how long it lasts when known.
func (w noteWriter) batteryNote(soc *float64, lasts time.Duration) string {
	switch {
	case soc == nil:
		return ""
	case lasts >= time.Minute:
		return w.text("batteryLasts", percent(*soc), w.duration(lasts))
	}
	return w.text("battery", percent(*soc))
}

// noteExtras is what a message tells besides its event.
type noteExtras struct {
	// lasts is how long the battery carries the load, zero when unknown.
	lasts time.Duration
	// plannedEnd is when the schedule ends the outage, zero when unknown.
	plannedEnd time.Time
}

// event writes the message of an event that began or ended; ok is false
// for one that nobody needs to be told of. A fault's code stays in the
// panel: only the owner sees it there.
func (w noteWriter) event(ev history.Event, extras noteExtras) (msg notify.Message, ok bool) {
	msg = notify.Message{Time: w.now, Priority: notify.Normal}
	name := ev.Name
	if name == "" {
		name = ev.Source
	}
	var parts []string
	since := func() string {
		if ev.StartApprox {
			return w.text("sinceAbout", w.clock(ev.Start))
		}
		return w.text("since", w.clock(ev.Start))
	}
	var lasted time.Duration
	if ev.End != nil {
		lasted = ev.End.Sub(ev.Start)
	}
	switch {
	case ev.Kind == history.EventOutage && ev.End == nil:
		msg.Event, msg.Title, msg.Priority = noteOutageStarted, w.text("outageStarted"), notify.Urgent
		parts = append(parts, since(), w.batteryNote(ev.StartSOC, extras.lasts))
		switch {
		case !extras.plannedEnd.IsZero():
			parts = append(parts, w.text("planned", w.clock(extras.plannedEnd)))
		case ev.Planned != nil && *ev.Planned:
			parts = append(parts, w.text("plannedStart"))
		case ev.Planned != nil:
			parts = append(parts, w.text("unplanned"))
		}
	case ev.Kind == history.EventOutage:
		msg.Event, msg.Title = noteOutageEnded, w.text("outageEnded")
		parts = append(parts, w.text("from", w.clock(*ev.End), w.duration(lasted)), w.batteryNote(ev.EndSOC, 0))
	case ev.Kind == history.EventFault && ev.End == nil:
		msg.Event, msg.Title, msg.Priority = noteFaultStarted, w.text("faultStarted", name), notify.Urgent
		parts = append(parts, w.text("faultStartedText", w.clock(ev.Start)))
	case ev.Kind == history.EventFault:
		msg.Event, msg.Title = noteFaultEnded, w.text("faultEnded", name)
		parts = append(parts, w.text("lasted", w.duration(lasted)))
	case ev.Kind == history.EventOffline && ev.End == nil:
		msg.Event, msg.Title = noteOfflineStarted, w.text("offlineStarted", name)
		parts = append(parts, since())
	case ev.Kind == history.EventOffline:
		msg.Event, msg.Title = noteOfflineEnded, w.text("offlineEnded", name)
		key := "lasted"
		if _, own := noteTexts[w.lang]["offlineLasted"]; own {
			key = "offlineLasted"
		}
		parts = append(parts, w.text(key, w.duration(lasted)))
	case ev.Kind == history.EventCharge && ev.End != nil:
		return w.charge(ev, lasted)
	default:
		return msg, false
	}
	msg.Text = joinNotes(parts)
	return msg, true
}

// charge writes how a grid charge ended. One that someone cancelled they
// know of, and one that started is only news once it is over.
func (w noteWriter) charge(ev history.Event, lasted time.Duration) (notify.Message, bool) {
	msg := notify.Message{Event: noteChargeEnded, Time: w.now, Priority: notify.Normal}
	switch ev.Result {
	case stormcharge.ResultCancelled:
		return msg, false
	case stormcharge.ResultReached, stormcharge.ResultReachedVoltage:
		msg.Title, msg.Priority = w.text("chargeDone"), notify.Quiet
	case stormcharge.ResultStartFailed:
		msg.Title, msg.Text = w.text("chargeFailed"), w.text("details")
		return msg, true
	default:
		msg.Title = w.text("chargeStopped")
	}
	var parts []string
	switch ev.Result {
	case stormcharge.ResultTimeout, stormcharge.ResultGridLost, stormcharge.ResultDeviceLost, stormcharge.ResultFault, stormcharge.ResultError:
		parts = append(parts, w.text(ev.Result))
	}
	if ev.StartSOC != nil && ev.EndSOC != nil {
		parts = append(parts, w.text("chargeRange", percent(*ev.StartSOC), percent(*ev.EndSOC), w.duration(lasted)))
	} else {
		parts = append(parts, w.text("chargeTook", w.duration(lasted)))
	}
	msg.Text = joinNotes(parts)
	return msg, true
}

// chargeStalled writes that a charge that was cut short cannot go on.
func (w noteWriter) chargeStalled(c stalledCharge) notify.Message {
	parts := []string{w.text("chargeCut", w.clock(c.since), percent(c.soc), percent(float64(c.target)))}
	if c.noGrid {
		parts = append(parts, w.text("noGridThere"))
	}
	return notify.Message{
		Event: noteChargeStalled, Title: w.text("chargeStalled"), Priority: notify.Urgent, Time: w.now,
		Text: joinNotes(append(parts, w.text("stillTrying"))),
	}
}

func (w noteWriter) batteryLow(soc float64, lasts time.Duration) notify.Message {
	return notify.Message{
		Event: noteBatteryLow, Title: w.text("batteryLow"), Priority: notify.Urgent, Time: w.now,
		Text: joinNotes([]string{w.batteryNote(&soc, lasts), w.text("at", w.clock(w.now))}),
	}
}

// overdue writes that the power is not back when it was to be.
func (w noteWriter) overdue(end outages.Expected, soc *float64, lasts time.Duration) notify.Message {
	key := "dueSchedule"
	if end.Entered {
		key = "dueEntered"
	}
	return notify.Message{
		Event: noteOutageOverdue, Title: w.text("overdue"), Priority: notify.Urgent, Time: w.now,
		Text: joinNotes([]string{w.text(key, w.clock(end.Until)), w.batteryNote(soc, lasts)}),
	}
}

func (w noteWriter) test() notify.Message {
	return notify.Message{Event: noteTest, Title: w.text("test"), Text: w.text("testText"), Priority: notify.Normal, Time: w.now}
}

func joinNotes(parts []string) string {
	var kept []string
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " ")
}
