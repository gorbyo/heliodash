// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package outages

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The schedules of Ukrainian queues (черги).
const (
	// TypeYasno is the YASNO app's public API: Kyiv and Dnipro.
	TypeYasno = "yasno"
	// TypeOutageDataUA is the outage-data-ua project's JSON, collected from
	// the DTEK and other operators' pages.
	TypeOutageDataUA = "outage_data_ua"
)

const (
	yasnoURL        = "https://app.yasno.ua/api/blackout-service/public/shutdowns/regions/%s/dsos/%s/planned-outages"
	outageDataUAURL = "https://raw.githubusercontent.com/uapowerguardkit/outage-data-ua/main/data/%s.json"
)

// Region is a region a queue schedule serves.
type Region struct {
	ID   string `json:"id"`
	DSO  string `json:"dso,omitempty"`
	Name string `json:"name"`
}

// Regions known to each queue schedule, for the panel.
var (
	YasnoRegions = []Region{
		{ID: "25", DSO: "902", Name: "Київ (ДТЕК Київські електромережі)"},
		{ID: "3", DSO: "301", Name: "Дніпро (ДнЕМ)"},
		{ID: "3", DSO: "303", Name: "Дніпро (ЦЕК)"},
	}
	OutageDataUARegions = []Region{
		{ID: "kyiv", Name: "Київ (ДТЕК)"},
		{ID: "kyiv-region", Name: "Київщина (ДТЕК)"},
		{ID: "dnipro", Name: "Дніпропетровщина (ДТЕК)"},
		{ID: "odesa", Name: "Одещина (ДТЕК)"},
		{ID: "poltava", Name: "Полтавщина"},
	}
)

func validGroup(group string) bool {
	a, b, ok := strings.Cut(group, ".")
	if !ok {
		return false
	}
	_, errA := strconv.Atoi(a)
	_, errB := strconv.Atoi(b)
	return errA == nil && errB == nil
}

// ParseYasno reads a YASNO planned-outages response for a queue.
func ParseYasno(data []byte, group string) (Result, error) {
	type slot struct {
		Start int    `json:"start"`
		End   int    `json:"end"`
		Type  string `json:"type"`
	}
	type day struct {
		Slots  []slot `json:"slots"`
		Date   string `json:"date"`
		Status string `json:"status"`
	}
	var groups map[string]struct {
		Today     *day   `json:"today"`
		Tomorrow  *day   `json:"tomorrow"`
		UpdatedOn string `json:"updatedOn"`
	}
	if err := json.Unmarshal(data, &groups); err != nil {
		return Result{}, fmt.Errorf("yasno: %w", err)
	}
	g, ok := groups[group]
	if !ok {
		return Result{}, fmt.Errorf("yasno: no queue %s", group)
	}
	r := Result{}
	if t, err := time.Parse(time.RFC3339, g.UpdatedOn); err == nil {
		r.UpdatedAt = &t
	}
	for _, d := range []*day{g.Today, g.Tomorrow} {
		if d == nil {
			continue
		}
		date, err := time.Parse(time.RFC3339, d.Date)
		if err != nil {
			return Result{}, fmt.Errorf("yasno: date %q: %w", d.Date, err)
		}
		var events []Event
		for _, sl := range d.Slots {
			if sl.Type != "Definite" {
				continue
			}
			events = append(events, Event{Kind: KindPlanned, Start: addMinutes(date, sl.Start), End: addMinutes(date, sl.End)})
		}
		events = merge(events)
		status := yasnoStatus(d.Status)
		if status == StatusSchedule && len(events) == 0 {
			status = StatusNoOutages
		}
		r.Days = append(r.Days, DayStatus{Date: date.Format(time.DateOnly), Status: status})
		r.Events = append(r.Events, events...)
	}
	return r, nil
}

func yasnoStatus(status string) string {
	switch status {
	case "ScheduleApplies":
		return StatusSchedule
	case "NoOutages":
		return StatusNoOutages
	case "EmergencyShutdowns":
		return StatusEmergency
	default:
		return StatusWaiting
	}
}

// addMinutes is a minute of a local day; across a clock change it keeps
// to the wall clock.
func addMinutes(day time.Time, minutes int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, minutes, 0, 0, day.Location())
}

// ParseOutageDataUA reads an outage-data-ua region file: per day, keyed by
// the day's start as Unix seconds, and per queue GPV<queue>, each hour 1..24
// of the day as yes (power), no (outage), first or second (an outage in
// the first or second half of the hour), and maybe, mfirst or msecond for
// a possible one.
func ParseOutageDataUA(data []byte, group string, loc *time.Location) (Result, error) {
	var file struct {
		Fact *struct {
			Data   map[string]map[string]map[string]string `json:"data"`
			Update string                                  `json:"update"`
		} `json:"fact"`
		Attention *struct {
			Text string `json:"text"`
		} `json:"attention"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return Result{}, fmt.Errorf("outage-data-ua: %w", err)
	}
	r := Result{}
	if file.Attention != nil {
		r.Notice = strings.TrimSpace(file.Attention.Text)
	}
	if file.Fact == nil {
		return r, nil
	}
	if t, err := time.ParseInLocation("02.01.2006 15:04", file.Fact.Update, loc); err == nil {
		r.UpdatedAt = &t
	}
	keys := make([]string, 0, len(file.Fact.Data))
	for key := range file.Fact.Data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	found := false
	for _, key := range keys {
		unix, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			continue
		}
		date := time.Unix(unix, 0).In(loc)
		date = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)
		hours, ok := file.Fact.Data[key]["GPV"+group]
		if !ok {
			continue
		}
		found = true
		var events []Event
		add := func(kind string, from, to int) {
			events = append(events, Event{Kind: kind, Start: addMinutes(date, from), End: addMinutes(date, to)})
		}
		for hour := 1; hour <= 24; hour++ {
			start, mid, end := (hour-1)*60, (hour-1)*60+30, hour*60
			switch hours[strconv.Itoa(hour)] {
			case "no":
				add(KindPlanned, start, end)
			case "first":
				add(KindPlanned, start, mid)
			case "second":
				add(KindPlanned, mid, end)
			case "maybe":
				add(KindPossible, start, end)
			case "mfirst":
				add(KindPossible, start, mid)
			case "msecond":
				add(KindPossible, mid, end)
			}
		}
		events = merge(events)
		status := StatusSchedule
		if len(events) == 0 {
			status = StatusNoOutages
		}
		r.Days = append(r.Days, DayStatus{Date: date.Format(time.DateOnly), Status: status})
		r.Events = append(r.Events, events...)
	}
	if !found && len(keys) > 0 {
		return Result{}, fmt.Errorf("outage-data-ua: no queue GPV%s", group)
	}
	return r, nil
}

// merge joins events in order that touch and are of a kind.
func merge(in []Event) []Event {
	var out []Event
	for _, ev := range in {
		if n := len(out); n > 0 && !out[n-1].End.Before(ev.Start) && out[n-1].Kind == ev.Kind {
			if ev.End.After(out[n-1].End) {
				out[n-1].End = ev.End
			}
			continue
		}
		out = append(out, ev)
	}
	return out
}
