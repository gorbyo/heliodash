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

// want is queue 3.1 in Kyiv on 21 December 2026, the same from both sources.
var want = [][2]string{
	{"2026-12-21 00:00", "2026-12-21 00:30"},
	{"2026-12-21 07:30", "2026-12-21 12:30"},
	{"2026-12-21 16:00", "2026-12-21 22:30"},
}

func checkToday(t *testing.T, s Schedule) {
	t.Helper()
	if len(s.Days) == 0 || s.Days[0].Date != "2026-12-21" || s.Days[0].Status != StatusSchedule {
		t.Fatalf("days %+v", s.Days)
	}
	if !s.Days[0].Start.Equal(at("2026-12-21 00:00")) || !s.Days[0].End.Equal(at("2026-12-22 00:00")) {
		t.Errorf("day %s–%s", s.Days[0].Start, s.Days[0].End)
	}
	got := s.Days[0].Outages
	if len(got) != len(want) {
		t.Fatalf("outages %+v", got)
	}
	for i, w := range want {
		if !got[i].Start.Equal(at(w[0])) || !got[i].End.Equal(at(w[1])) || got[i].Possible {
			t.Errorf("outage %d = %s–%s, want %s–%s", i, got[i].Start, got[i].End, w[0], w[1])
		}
	}
}

func TestParseYasno(t *testing.T) {
	data, err := os.ReadFile("testdata/yasno.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseYasno(data, "3.1")
	if err != nil {
		t.Fatal(err)
	}
	checkToday(t, s)
	if len(s.Days) != 2 || s.Days[1].Status != StatusWaiting || s.UpdatedAt == nil {
		t.Errorf("tomorrow %+v, updated %v", s.Days, s.UpdatedAt)
	}
	if _, err := ParseYasno(data, "9.9"); err == nil {
		t.Error("unknown group accepted")
	}
}

func TestParseOutageDataUA(t *testing.T) {
	data, err := os.ReadFile("testdata/outage-data-ua.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseOutageDataUA(data, "3.1", kyiv)
	if err != nil {
		t.Fatal(err)
	}
	checkToday(t, s)
	if s.Notice == "" || s.UpdatedAt == nil {
		t.Errorf("notice %q, updated %v", s.Notice, s.UpdatedAt)
	}
	possible, err := ParseOutageDataUA([]byte(`{"fact":{"data":{"1797804000":{"GPV1.1":{"1":"maybe","2":"mfirst","3":"no","24":"second"}}}}}`), "1.1", kyiv)
	if err != nil {
		t.Fatal(err)
	}
	got := possible.Days[0].Outages
	if len(got) != 3 || !got[0].Possible || !got[0].End.Equal(at("2026-12-21 01:30")) || got[1].Possible || !got[2].Start.Equal(at("2026-12-21 23:30")) {
		t.Errorf("outages %+v", got)
	}
}

func TestNextAndCurrent(t *testing.T) {
	data, _ := os.ReadFile("testdata/yasno.json")
	s, _ := ParseYasno(data, "3.1")
	if iv, ok := s.Current(at("2026-12-21 08:00")); !ok || !iv.End.Equal(at("2026-12-21 12:30")) {
		t.Errorf("current %v %v", iv, ok)
	}
	if _, ok := s.Current(at("2026-12-21 13:00")); ok {
		t.Error("13:00 in an outage")
	}
	if iv, ok := s.Next(at("2026-12-21 13:00")); !ok || !iv.Start.Equal(at("2026-12-21 16:00")) {
		t.Errorf("next %v %v", iv, ok)
	}
	if !s.Within(at("2026-12-21 13:00"), at("2026-12-21 16:30")) || s.Within(at("2026-12-21 22:30"), at("2026-12-22 06:00")) {
		t.Error("within")
	}
}

func TestFetch(t *testing.T) {
	data, _ := os.ReadFile("testdata/yasno.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(data) }))
	defer srv.Close()
	s, err := Fetch(context.Background(), srv.Client(), Config{Source: SourceYasno, Region: "25", DSO: "902", Group: "3.1", URL: srv.URL}, kyiv)
	if err != nil {
		t.Fatal(err)
	}
	checkToday(t, s)
}

func TestValidate(t *testing.T) {
	for _, c := range []Config{
		{Source: SourceYasno, Region: "25", Group: "3.1"},
		{Source: SourceOutageDataUA, Region: "kyiv", Group: "3"},
		{Source: "dtek", Region: "kyiv", Group: "3.1"},
	} {
		if c.Validate() == nil {
			t.Errorf("%+v accepted", c)
		}
	}
	if err := (Config{Source: SourceOutageDataUA, Region: "kyiv", Group: "3.1"}).Validate(); err != nil {
		t.Error(err)
	}
}
