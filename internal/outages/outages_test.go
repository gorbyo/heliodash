// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package outages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

var kyiv, _ = time.LoadLocation("Europe/Kyiv")

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, kyiv)
	if err != nil {
		panic(err)
	}
	return t
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// want is queue 3.1 in Kyiv on 21 December 2026, the same from both
// Ukrainian sources.
var want = [][2]string{
	{"2026-12-21 00:00", "2026-12-21 00:30"},
	{"2026-12-21 07:30", "2026-12-21 12:30"},
	{"2026-12-21 16:00", "2026-12-21 22:30"},
}

func checkEvents(t *testing.T, got []Event) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("events %+v", got)
	}
	for i, w := range want {
		if !got[i].Start.Equal(at(w[0])) || !got[i].End.Equal(at(w[1])) || got[i].Kind != KindPlanned {
			t.Errorf("event %d = %s–%s %s, want %s–%s", i, got[i].Start, got[i].End, got[i].Kind, w[0], w[1])
		}
	}
}

func TestParseYasno(t *testing.T) {
	r, err := ParseYasno(read(t, "yasno.json"), "3.1")
	if err != nil {
		t.Fatal(err)
	}
	checkEvents(t, r.Events)
	if len(r.Days) != 2 || r.Days[0].Status != StatusSchedule || r.Days[1].Status != StatusWaiting || r.UpdatedAt == nil {
		t.Errorf("days %+v, updated %v", r.Days, r.UpdatedAt)
	}
	if _, err := ParseYasno(read(t, "yasno.json"), "9.9"); err == nil {
		t.Error("unknown queue accepted")
	}
}

func TestParseOutageDataUA(t *testing.T) {
	r, err := ParseOutageDataUA(read(t, "outage-data-ua.json"), "3.1", kyiv)
	if err != nil {
		t.Fatal(err)
	}
	checkEvents(t, r.Events)
	if r.Notice == "" || r.UpdatedAt == nil || r.Days[0].Date != "2026-12-21" {
		t.Errorf("notice %q, updated %v, days %+v", r.Notice, r.UpdatedAt, r.Days)
	}
	possible, err := ParseOutageDataUA([]byte(`{"fact":{"data":{"1797804000":{"GPV1.1":{"1":"maybe","2":"mfirst","3":"no","24":"second"}}}}}`), "1.1", kyiv)
	if err != nil {
		t.Fatal(err)
	}
	got := possible.Events
	if len(got) != 3 || got[0].Kind != KindPossible || !got[0].End.Equal(at("2026-12-21 01:30")) || got[1].Kind != KindPlanned || !got[2].Start.Equal(at("2026-12-21 23:30")) {
		t.Errorf("events %+v", got)
	}
}

func TestParseICal(t *testing.T) {
	cal := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" +
		"BEGIN:VEVENT\r\nDTSTART:20261221T140000Z\r\nDTEND:20261221T160000Z\r\nSUMMARY:Works on\r\n  the line\\, street 1\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nDTSTART;TZID=Europe/Kyiv:20261222T090000\r\nDURATION:PT1H30M\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nDTSTART:20261223T090000\r\nDTEND:20261223T100000\r\nSTATUS:CANCELLED\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nDTSTART;VALUE=DATE:20261224\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	r, err := ParseICal([]byte(cal), "", kyiv)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Events) != 3 {
		t.Fatalf("events %+v", r.Events)
	}
	if e := r.Events[0]; !e.Start.Equal(at("2026-12-21 16:00")) || !e.End.Equal(at("2026-12-21 18:00")) || e.Title != "Works on the line, street 1" || e.Kind != KindPlanned {
		t.Errorf("first %+v", e)
	}
	if e := r.Events[1]; !e.Start.Equal(at("2026-12-22 09:00")) || !e.End.Equal(at("2026-12-22 10:30")) {
		t.Errorf("duration %+v", e)
	}
	if e := r.Events[2]; !e.Start.Equal(at("2026-12-24 00:00")) || !e.End.Equal(at("2026-12-25 00:00")) {
		t.Errorf("all day %+v", e)
	}
	if _, err := ParseICal([]byte("<html>"), "", kyiv); err == nil {
		t.Error("html accepted")
	}
}

func TestParseMeteoalarm(t *testing.T) {
	data := read(t, "meteoalarm.json")
	city := Site{Latitude: 50.45, Longitude: 30.52}
	now := at("2026-12-19 21:00")
	r, err := ParseMeteoalarm(data, city, "moderate", "uk", now)
	if err != nil {
		t.Fatal(err)
	}
	// Two updates of one fog warning are one event, in Ukrainian.
	if len(r.Events) != 1 || r.Events[0].Title != "Попередження про туман" || r.Events[0].Severity != "moderate" || !r.Events[0].End.Equal(at("2026-12-20 11:00")) {
		t.Fatalf("events %+v", r.Events)
	}
	if r, _ := ParseMeteoalarm(data, city, "", "", now); len(r.Events) != 0 {
		t.Errorf("moderate kept by default: %+v", r.Events)
	}
	if r, _ := ParseMeteoalarm(data, Site{Latitude: 48.0, Longitude: 2.0}, "minor", "", now); len(r.Events) != 0 {
		t.Errorf("outside the areas: %+v", r.Events)
	}
	if r, _ := ParseMeteoalarm(data, city, "minor", "", at("2026-12-20 12:00")); len(r.Events) != 0 {
		t.Errorf("expired kept: %+v", r.Events)
	}
}

func TestParseNWS(t *testing.T) {
	data := read(t, "nws.json")
	r, err := ParseNWS(data, "", time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Events) != 1 || r.Events[0].Title != "Red Flag Warning" || r.Events[0].Kind != KindWeather {
		t.Fatalf("events %+v", r.Events)
	}
	if r, _ := ParseNWS(data, "extreme", time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)); len(r.Events) != 0 {
		t.Errorf("below extreme kept: %+v", r.Events)
	}
}

func TestCombine(t *testing.T) {
	yasno, _ := ParseYasno(read(t, "yasno.json"), "3.1")
	cal := Result{Events: []Event{
		{Start: at("2026-12-21 22:00"), End: at("2026-12-22 02:00"), Kind: KindPlanned, Title: "works"},
		{Start: at("2026-12-21 18:00"), End: at("2026-12-22 06:00"), Kind: KindWeather, Title: "storm", Severity: "severe"},
		{Start: at("2026-12-21 10:00"), End: at("2026-12-21 11:00"), Kind: KindWeather, Title: "fog", Severity: "moderate"},
	}}
	now := at("2026-12-21 08:00")
	o := Combine(now, kyiv, []SourceStatus{{Name: "a"}, {Name: "b"}}, []*Result{&yasno, &cal})
	if !o.Configured || len(o.Days) != 2 || o.Days[0].Status != StatusSchedule || o.Days[1].Status != StatusWaiting {
		t.Fatalf("days %+v", o.Days)
	}
	// The 00:00 outage is over; the works run past midnight, clipped to each day.
	if len(o.Days[0].Outages) != 4 || len(o.Days[1].Outages) != 1 || !o.Days[1].Outages[0].End.Equal(at("2026-12-22 02:00")) {
		t.Errorf("outages %+v / %+v", o.Days[0].Outages, o.Days[1].Outages)
	}
	if ev, ok := o.Current(now); !ok || !ev.End.Equal(at("2026-12-21 12:30")) {
		t.Errorf("current %+v %v", ev, ok)
	}
	// 16:00–22:30 and the works 22:00–02:00 join.
	if ev, ok := o.Next(at("2026-12-21 13:00")); !ok || !ev.Start.Equal(at("2026-12-21 16:00")) || !ev.End.Equal(at("2026-12-22 02:00")) {
		t.Errorf("next %+v %v", ev, ok)
	}
	if !o.Within(at("2026-12-21 23:00"), at("2026-12-22 07:00")) || o.Within(at("2026-12-22 03:00"), at("2026-12-22 07:00")) {
		t.Error("within")
	}
	if w, ok := o.Warning(now, 12*time.Hour); !ok || w.Title != "storm" {
		t.Errorf("warning %+v %v", w, ok)
	}
	if w, ok := o.Warning(now, time.Hour); ok {
		t.Errorf("warning an hour ahead %+v", w)
	}
}

// A day the queue schedule leaves out is not a day without outages.
func TestCombineDayNotOut(t *testing.T) {
	now := at("2026-12-21 08:00")
	today := &Result{Days: []DayStatus{{Date: "2026-12-21", Status: StatusNoOutages}}}
	for _, c := range []struct {
		name            string
		source          SourceStatus
		result          *Result
		today, tomorrow string
	}{
		{"today only", SourceStatus{Type: TypeOutageDataUA, FetchedAt: &now}, today, StatusNoOutages, StatusWaiting},
		{"no days", SourceStatus{Type: TypeOutageDataUA, FetchedAt: &now}, &Result{}, StatusWaiting, StatusWaiting},
		{"not read", SourceStatus{Type: TypeYasno}, nil, "", ""},
		{"calendar", SourceStatus{Type: TypeICal, FetchedAt: &now}, &Result{}, "", ""},
	} {
		o := Combine(now, kyiv, []SourceStatus{c.source}, []*Result{c.result})
		if o.Days[0].Status != c.today || o.Days[1].Status != c.tomorrow {
			t.Errorf("%s: %q, %q", c.name, o.Days[0].Status, o.Days[1].Status)
		}
	}
}

func TestFetch(t *testing.T) {
	data := read(t, "yasno.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			w.WriteHeader(http.StatusForbidden)
		}
		w.Write(data)
	}))
	defer srv.Close()
	c := SourceConfig{Type: TypeYasno, Region: "25", DSO: "902", Group: "3.1", URL: srv.URL}
	r, err := Fetch(context.Background(), srv.Client(), c, Site{}, kyiv, at("2026-12-21 08:00"))
	if err != nil {
		t.Fatal(err)
	}
	checkEvents(t, r.Events)
	if r.Events[0].Source != "YASNO 3.1" {
		t.Errorf("source %q", r.Events[0].Source)
	}
}

func TestValidate(t *testing.T) {
	site := Site{Latitude: 50.45, Longitude: 30.52}
	for _, c := range []SourceConfig{
		{Type: TypeYasno, Region: "25", Group: "3.1"},
		{Type: TypeOutageDataUA, Region: "kyiv", Group: "3"},
		{Type: TypeICal, URL: "file:///etc/passwd"},
		{Type: TypeICal, URL: "https://x/y.ics", Kind: "weather"},
		{Type: TypeMeteoalarm, Country: "ukraine", MinSeverity: "big"},
		{Type: "dtek"},
	} {
		if c.Validate(site) == nil {
			t.Errorf("%+v accepted", c)
		}
	}
	// A weather source without the coordinates saves, and waits for them.
	if err := (SourceConfig{Type: TypeNWS}).Validate(Site{}); err != nil {
		t.Errorf("nws without a site: %v", err)
	}
	if _, err := Fetch(context.Background(), nil, SourceConfig{Type: TypeNWS}, Site{}, time.UTC, time.Now()); err != ErrNoSite {
		t.Errorf("nws without a site read: %v", err)
	}
	if (SourceConfig{Type: TypeMeteoalarm}).Validate(site) == nil {
		t.Error("meteoalarm without a country accepted")
	}
	if err := (SourceConfig{Type: TypeMeteoalarm}).Validate(Site{Country: "DE", Latitude: 52.5, Longitude: 13.4}); err != nil {
		t.Errorf("meteoalarm from the site's country: %v", err)
	}
	if o := OptionsFor("UA"); !o.Queue || !o.Meteoalarm || o.NWS {
		t.Errorf("UA %+v", o)
	}
	if o := OptionsFor("US"); o.Queue || o.Meteoalarm || !o.NWS {
		t.Errorf("US %+v", o)
	}
	for _, c := range []SourceConfig{
		{Type: TypeOutageDataUA, Region: "kyiv", Group: "3.1"},
		{Type: TypeICal, URL: "https://example.com/outages.ics"},
		{Type: TypeMeteoalarm, Country: "ukraine"},
		{Type: TypeNWS},
	} {
		if err := c.Validate(site); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
