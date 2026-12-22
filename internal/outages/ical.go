// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package outages

import (
	"bufio"
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// TypeICal is a calendar (iCalendar, .ics) at a URL, such as a utility's
// outage calendar or one kept by hand.
const TypeICal = "ical"

// ParseICal reads the events of an iCalendar file as outages of a kind,
// planned when empty. Events that repeat (RRULE) count once, and
// cancelled ones not at all.
func ParseICal(data []byte, kind string, loc *time.Location) (Result, error) {
	if kind == "" {
		kind = KindPlanned
	}
	lines := unfold(data)
	if len(lines) == 0 || !strings.EqualFold(lines[0], "BEGIN:VCALENDAR") {
		return Result{}, fmt.Errorf("ical: not a calendar")
	}
	r := Result{Events: []Event{}}
	var ev *icalEvent
	for _, line := range lines {
		name, params, value := splitICalLine(line)
		switch {
		case name == "BEGIN" && strings.EqualFold(value, "VEVENT"):
			ev = &icalEvent{}
		case name == "END" && strings.EqualFold(value, "VEVENT"):
			if ev != nil && !ev.cancelled && !ev.start.IsZero() {
				end := ev.end
				switch {
				case !end.IsZero():
				case ev.duration > 0:
					end = ev.start.Add(ev.duration)
				case ev.allDay:
					end = ev.start.AddDate(0, 0, 1)
				default:
					end = ev.start
				}
				if end.After(ev.start) {
					r.Events = append(r.Events, Event{Start: ev.start, End: end, Kind: kind, Title: ev.summary})
				}
			}
			ev = nil
		case ev == nil:
		case name == "DTSTART":
			t, allDay, err := parseICalTime(value, params, loc)
			if err != nil {
				return Result{}, fmt.Errorf("ical: DTSTART %q: %w", value, err)
			}
			ev.start, ev.allDay = t, allDay
		case name == "DTEND":
			t, _, err := parseICalTime(value, params, loc)
			if err != nil {
				return Result{}, fmt.Errorf("ical: DTEND %q: %w", value, err)
			}
			ev.end = t
		case name == "DURATION":
			ev.duration = parseICalDuration(value)
		case name == "SUMMARY":
			ev.summary = unescapeICal(value)
		case name == "STATUS":
			ev.cancelled = strings.EqualFold(value, "CANCELLED")
		}
	}
	return r, nil
}

type icalEvent struct {
	start, end time.Time
	duration   time.Duration
	allDay     bool
	summary    string
	cancelled  bool
}

// unfold joins the folded lines of an iCalendar file.
func unfold(data []byte) []string {
	var lines []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) && len(lines) > 0 {
			lines[len(lines)-1] += line[1:]
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// splitICalLine splits NAME;PARAM=V;...:VALUE.
func splitICalLine(line string) (string, map[string]string, string) {
	head, value, _ := strings.Cut(line, ":")
	parts := strings.Split(head, ";")
	params := map[string]string{}
	for _, p := range parts[1:] {
		k, v, _ := strings.Cut(p, "=")
		params[strings.ToUpper(k)] = strings.Trim(v, `"`)
	}
	return strings.ToUpper(parts[0]), params, value
}

// parseICalTime reads a date-time in UTC (Z), in a TZID or floating (in
// loc), or a date for a whole day.
func parseICalTime(value string, params map[string]string, loc *time.Location) (time.Time, bool, error) {
	if params["VALUE"] == "DATE" || len(value) == 8 {
		t, err := time.ParseInLocation("20060102", value, loc)
		return t, true, err
	}
	if strings.HasSuffix(value, "Z") {
		t, err := time.Parse("20060102T150405Z", value)
		return t, false, err
	}
	in := loc
	if tzid := params["TZID"]; tzid != "" {
		if l, err := time.LoadLocation(tzid); err == nil {
			in = l
		}
	}
	t, err := time.ParseInLocation("20060102T150405", value, in)
	return t, false, err
}

var icalDuration = regexp.MustCompile(`^([+-])?P(?:(\d+)W)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

// parseICalDuration reads a duration such as PT1H30M, 0 when it cannot.
func parseICalDuration(value string) time.Duration {
	m := icalDuration.FindStringSubmatch(value)
	if m == nil || m[1] == "-" {
		return 0
	}
	n := func(s string) time.Duration {
		v, _ := strconv.Atoi(s)
		return time.Duration(v)
	}
	return n(m[2])*7*24*time.Hour + n(m[3])*24*time.Hour + n(m[4])*time.Hour + n(m[5])*time.Minute + n(m[6])*time.Second
}

func unescapeICal(s string) string {
	return strings.NewReplacer(`\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";", `\\`, `\`).Replace(s)
}
