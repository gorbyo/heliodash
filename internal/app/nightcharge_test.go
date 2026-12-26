// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/tariff"
)

func TestNightWindow(t *testing.T) {
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	tr := tariff.Tariff{DayPrice: 4.32, NightPrice: 2.16, NightStart: 23, NightEnd: 7, HasNight: true}
	at := func(s string) time.Time {
		v, _ := time.ParseInLocation("2006-01-02 15:04", s, kyiv)
		return v
	}
	for _, tc := range []struct{ now, start, end string }{
		{"2026-12-21 23:30", "2026-12-21 23:00", "2026-12-22 07:00"},
		{"2026-12-22 03:00", "2026-12-21 23:00", "2026-12-22 07:00"},
	} {
		night, ok := currentNight(tr, at(tc.now))
		if !ok || !night.start.Equal(at(tc.start)) || !night.end.Equal(at(tc.end)) {
			t.Errorf("%s: %v %v-%v", tc.now, ok, night.start, night.end)
		}
	}
	if _, ok := currentNight(tr, at("2026-12-21 12:00")); ok {
		t.Error("noon is in the night")
	}
	next, ok := nextNight(tr, at("2026-12-21 12:00"))
	if !ok || !next.start.Equal(at("2026-12-21 23:00")) || !next.end.Equal(at("2026-12-22 07:00")) {
		t.Errorf("next night %v %v-%v", ok, next.start, next.end)
	}
}

func TestPlannedStart(t *testing.T) {
	night := chargeWindow{
		start: time.Date(2026, 12, 21, 23, 0, 0, 0, time.UTC),
		end:   time.Date(2026, 12, 22, 7, 0, 0, 0, time.UTC),
	}
	// 918 Ah from 70% to 95%: 229.5 Ah at 60 A = 3.825 h x 1.15 = 4.4 h,
	// so 07:00 - 30 min - 4 h 24 min = 02:06.
	got := plannedStart(night, nightMargin, 70, 95, 60, 918)
	if want := time.Date(2026, 12, 22, 2, 6, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("planned %s, want %s", got, want)
	}
	// Without a capacity, or with more to charge than the night holds, at
	// the night's start.
	if got := plannedStart(night, nightMargin, 70, 95, 60, 0); !got.Equal(night.start) {
		t.Errorf("without a capacity %s", got)
	}
	if got := plannedStart(night, nightMargin, 10, 100, 20, 918); !got.Equal(night.start) {
		t.Errorf("long charge %s", got)
	}
	// With an outage ahead, at the night's start however little is missing.
	night.early = true
	if got := plannedStart(night, nightMargin, 95, 100, 60, 918); !got.Equal(night.start) {
		t.Errorf("early night %s", got)
	}
}
