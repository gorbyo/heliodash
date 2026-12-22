// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package tariff

import (
	"testing"
	"time"
)

var kyiv, _ = time.LoadLocation("Europe/Kyiv")

func twoZone() Tariff {
	return Tariff{Currency: "UAH", DayPrice: 4.32, NightPrice: 2.16, NightStart: 23, NightEnd: 7, HasNight: true}
}

func TestZoneAndNextChange(t *testing.T) {
	tr := twoZone()
	for _, tc := range []struct {
		at   string
		zone string
		next string
	}{
		{"2026-12-21 06:59", ZoneNight, "2026-12-21 07:00"},
		{"2026-12-21 07:00", ZoneDay, "2026-12-21 23:00"},
		{"2026-12-21 22:30", ZoneDay, "2026-12-21 23:00"},
		{"2026-12-21 23:00", ZoneNight, "2026-12-22 07:00"},
		{"2026-12-22 00:10", ZoneNight, "2026-12-22 07:00"},
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", tc.at, kyiv)
		if got := tr.Zone(at); got != tc.zone {
			t.Errorf("%s: zone %s, want %s", tc.at, got, tc.zone)
		}
		if got := tr.NextChange(at).Format("2006-01-02 15:04"); got != tc.next {
			t.Errorf("%s: next %s, want %s", tc.at, got, tc.next)
		}
	}
	// A night zone that does not cross midnight.
	day := Tariff{DayPrice: 1, NightPrice: 0.5, NightStart: 1, NightEnd: 5, HasNight: true}
	if z := day.Zone(time.Date(2026, 1, 1, 0, 30, 0, 0, kyiv)); z != ZoneDay {
		t.Errorf("00:30 in a 01-05 night: %s", z)
	}
	if !(Tariff{DayPrice: 4}).NextChange(time.Now()).IsZero() {
		t.Error("a single price has a zone change")
	}
}

func TestPeriods(t *testing.T) {
	from := time.Date(2026, 12, 20, 22, 0, 0, 0, kyiv)
	to := time.Date(2026, 12, 21, 8, 30, 0, 0, kyiv)
	got := twoZone().Periods(from, to)
	want := []string{"20 22:00-23:00 day", "20 23:00-00:00 night", "21 00:00-07:00 night", "21 07:00-08:30 day"}
	if len(got) != len(want) {
		t.Fatalf("got %d periods: %v", len(got), got)
	}
	for i, p := range got {
		s := p.Start.Format("02 15:04") + "-" + p.End.Format("15:04") + " " + p.Zone
		if s != want[i] {
			t.Errorf("period %d: %s, want %s", i, s, want[i])
		}
	}
}

func TestParseHour(t *testing.T) {
	if h, ok, err := ParseHour("23:00"); h != 23 || !ok || err != nil {
		t.Errorf("23:00: %d %v %v", h, ok, err)
	}
	if _, ok, err := ParseHour(""); ok || err != nil {
		t.Errorf("empty: %v %v", ok, err)
	}
	for _, bad := range []string{"23:30", "24:00", "7", "ab:00"} {
		if _, _, err := ParseHour(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestBuildReport(t *testing.T) {
	tr := twoZone()
	now := time.Date(2026, 12, 21, 8, 30, 0, 0, kyiv)
	from := time.Date(2026, 12, 20, 0, 0, 0, 0, kyiv)
	periods := tr.Periods(from, now)
	// 20th: day 00-07 night, 07-23 day, 23-24 night; 21st: 00-07 night, 07-08:30 day.
	kwh := []float64{3, 10, 0.5, 6, 1}
	if len(periods) != len(kwh) {
		t.Fatalf("periods %v", periods)
	}
	usage := make([]Usage, len(kwh))
	for i, v := range kwh {
		usage[i] = Usage{KWh: v, Known: true}
	}
	usage[4].Known = false
	r := tr.BuildReport(now, periods, usage, time.Date(2026, 12, 21, 0, 0, 0, 0, kyiv))
	if len(r.Days) != 1 || r.Days[0].Date != "2026-12-21" || r.Days[0].NightKWh != 6 || r.Days[0].DayKWh != 1 || !r.Days[0].Partial || r.Days[0].NoData {
		t.Fatalf("days %+v", r.Days)
	}
	empty := tr.BuildReport(now, periods, make([]Usage, len(periods)), time.Date(2026, 12, 20, 0, 0, 0, 0, kyiv))
	if len(empty.Days) != 2 || !empty.Days[0].NoData || !empty.Days[1].NoData {
		t.Fatalf("days without data %+v", empty.Days)
	}
	// Today: 6*2.16 + 1*4.32 = 17.28.
	if r.Today.Cost != 17.28 {
		t.Errorf("today %+v", r.Today)
	}
	// Month: night 9.5, day 11; 9.5*2.16 + 11*4.32 = 20.52 + 47.52 = 68.04.
	if r.Month.NightKWh != 9.5 || r.Month.DayKWh != 11 || r.Month.Cost != 68.04 {
		t.Errorf("month %+v", r.Month)
	}
	if r.Zone != ZoneDay || r.NextChange == nil || r.NextChange.Hour() != 23 {
		t.Errorf("zone %s next %v", r.Zone, r.NextChange)
	}
}
