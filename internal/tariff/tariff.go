// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

// Package tariff describes the price of grid energy: one price, or a day
// and a night zone with prices of their own. Zones start on whole hours of
// local time, as Ukrainian two-zone tariffs do (night 23:00-07:00), because
// the history keeps the energy counters by the hour.
package tariff

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// ErrNotConfigured marks a cost query without a configured tariff.
var ErrNotConfigured = errors.New("no tariff is configured")

// Zones of a two-zone tariff.
const (
	ZoneDay   = "day"
	ZoneNight = "night"
)

// Tariff is a configured tariff.
type Tariff struct {
	Currency   string
	DayPrice   float64
	NightPrice float64
	// NightStart and NightEnd are the hours the night zone starts and ends;
	// HasNight is false for a single price.
	NightStart, NightEnd int
	HasNight             bool
}

// ParseHour reads a whole hour such as "23:00", or "" for none.
func ParseHour(text string) (int, bool, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, false, nil
	}
	hour, minute, ok := strings.Cut(text, ":")
	h, errH := strconv.Atoi(hour)
	if !ok || errH != nil || minute != "00" || h < 0 || h > 23 {
		return 0, false, fmt.Errorf("%q is not a whole hour such as 23:00", text)
	}
	return h, true, nil
}

// Zone returns the zone of the moment t, in t's location.
func (t Tariff) Zone(at time.Time) string {
	if !t.HasNight {
		return ZoneDay
	}
	h := at.Hour()
	night := h >= t.NightStart || h < t.NightEnd
	if t.NightStart < t.NightEnd {
		night = h >= t.NightStart && h < t.NightEnd
	}
	if night {
		return ZoneNight
	}
	return ZoneDay
}

// Price returns the price of the zone.
func (t Tariff) Price(zone string) float64 {
	if zone == ZoneNight {
		return t.NightPrice
	}
	return t.DayPrice
}

// NextChange returns the start of the next zone after at, or the zero time
// with one price.
func (t Tariff) NextChange(at time.Time) time.Time {
	if !t.HasNight {
		return time.Time{}
	}
	zone := t.Zone(at)
	// The next whole hour; zones change only on whole hours.
	next := time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), 0, 0, 0, at.Location()).Add(time.Hour)
	for i := 0; i < 25; i++ {
		if t.Zone(next) != zone {
			return next
		}
		next = next.Add(time.Hour)
	}
	return time.Time{}
}

// Period is a span of one zone within one local day.
type Period struct {
	Start, End time.Time
	Zone       string
}

// Periods splits [from, to) at the zone changes and at local midnights.
func (t Tariff) Periods(from, to time.Time) []Period {
	var out []Period
	for start := from; start.Before(to); {
		end := to
		if change := t.NextChange(start); !change.IsZero() && change.Before(end) {
			end = change
		}
		midnight := time.Date(start.Year(), start.Month(), start.Day()+1, 0, 0, 0, 0, start.Location())
		if midnight.Before(end) {
			end = midnight
		}
		out = append(out, Period{Start: start, End: end, Zone: t.Zone(start)})
		start = end
	}
	return out
}

// Day is the grid import and its cost on one local day.
type Day struct {
	Date     string  `json:"date"`
	DayKWh   float64 `json:"dayKwh"`
	NightKWh float64 `json:"nightKwh"`
	Cost     float64 `json:"cost"`
	// Partial is set when some hours of the day have no counter data, and
	// NoData when none have.
	Partial bool `json:"partial,omitempty"`
	NoData  bool `json:"noData,omitempty"`
}

// Total is the grid import and its cost over several days.
type Total struct {
	DayKWh   float64 `json:"dayKwh"`
	NightKWh float64 `json:"nightKwh"`
	Cost     float64 `json:"cost"`
}

// Report is the cost of the grid energy of the last days and of the month.
type Report struct {
	Currency   string     `json:"currency"`
	HasNight   bool       `json:"hasNight"`
	Zone       string     `json:"zone"`
	NextChange *time.Time `json:"nextChange,omitempty"`
	Days       []Day      `json:"days"`
	Today      Total      `json:"today"`
	Month      Total      `json:"month"`
}

// Usage is the import of one period. Known is false when there is no data;
// Partial is set when the data covers only part of the period.
type Usage struct {
	KWh     float64
	Known   bool
	Partial bool
}

// BuildReport adds up the import of each period, from Periods(from, now),
// into days, today and the month of now. Days older than firstDay are only
// counted for the month.
func (t Tariff) BuildReport(now time.Time, periods []Period, usage []Usage, firstDay time.Time) Report {
	r := Report{Currency: t.Currency, HasNight: t.HasNight, Zone: t.Zone(now)}
	if next := t.NextChange(now); !next.IsZero() {
		r.NextChange = &next
	}
	today := now.Format(time.DateOnly)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	index := map[string]int{}
	for i, p := range periods {
		date := p.Start.Format(time.DateOnly)
		u := usage[i]
		cost := u.KWh * t.Price(p.Zone)
		add := func(total *Total) {
			if p.Zone == ZoneNight {
				total.NightKWh += u.KWh
			} else {
				total.DayKWh += u.KWh
			}
			total.Cost += cost
		}
		if !p.Start.Before(monthStart) {
			add(&r.Month)
		}
		if date == today {
			add(&r.Today)
		}
		if p.Start.Before(firstDay) {
			continue
		}
		k, ok := index[date]
		if !ok {
			k = len(r.Days)
			index[date] = k
			r.Days = append(r.Days, Day{Date: date, NoData: true})
		}
		day := &r.Days[k]
		if !u.Known || u.Partial {
			day.Partial = true
		}
		if u.Known {
			day.NoData = false
		}
		if p.Zone == ZoneNight {
			day.NightKWh += u.KWh
		} else {
			day.DayKWh += u.KWh
		}
		day.Cost += cost
	}
	for i := range r.Days {
		d := &r.Days[i]
		d.DayKWh, d.NightKWh, d.Cost = round(d.DayKWh, 2), round(d.NightKWh, 2), round(d.Cost, 2)
	}
	for _, total := range []*Total{&r.Today, &r.Month} {
		total.DayKWh, total.NightKWh, total.Cost = round(total.DayKWh, 2), round(total.NightKWh, 2), round(total.Cost, 2)
	}
	return r
}

func round(v float64, places int) float64 {
	pow := math.Pow10(places)
	return math.Round(v*pow) / pow
}
