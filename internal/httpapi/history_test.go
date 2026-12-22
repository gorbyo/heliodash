// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/history"
)

type fakeHistory struct {
	from, to time.Time
	step     time.Duration
	metrics  []string
	days     []time.Time
	end      time.Time
}

func (f *fakeHistory) HistoryPoints(_ context.Context, _ string, metrics []string, from, to time.Time, step time.Duration) (map[string]HistorySeries, error) {
	f.metrics, f.from, f.to, f.step = metrics, from, to, step
	return map[string]HistorySeries{"pv_power": {Unit: "W", Points: []history.Point{{T: from.Unix(), V: 1500}}}}, nil
}

func (f *fakeHistory) HistoryEnergy(_ context.Context, _ string, days []time.Time, end time.Time) ([]map[string]float64, error) {
	f.days, f.end = days, end
	out := make([]map[string]float64, len(days))
	for i := range out {
		out[i] = map[string]float64{"pv_energy_total": float64(i)}
	}
	return out, nil
}

func (f *fakeHistory) HistorySources() []string { return []string{"system", "srne_main"} }

func serve(t *testing.T, h *Handler, url string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	return rec
}

func TestHistoryPicksARoundStep(t *testing.T) {
	fake := &fakeHistory{}
	h := (&Handler{}).WithHistory(fake)

	rec := serve(t, h, "/api/v1/history?metrics=pv_power,load_power,pv_power&from=1765756800&to=1765843200")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	// 24 hours in at most 720 points: 2-minute steps.
	if fake.step != 2*time.Minute || len(fake.metrics) != 2 {
		t.Fatalf("step %v, metrics %v", fake.step, fake.metrics)
	}
	var body struct {
		Step   int64 `json:"step"`
		Series map[string]struct {
			Unit   string       `json:"unit"`
			Points [][2]float64 `json:"points"`
		} `json:"series"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Step != 120 || body.Series["pv_power"].Points[0] != [2]float64{1765756800, 1500} {
		t.Fatalf("body = %s", rec.Body)
	}

	// A week in at most 200 points: an hour.
	serve(t, h, "/api/v1/history?metrics=pv_power&from=2026-12-08T00:00:00Z&to=2026-12-15T00:00:00Z&points=200")
	if fake.step != time.Hour {
		t.Fatalf("week step = %v", fake.step)
	}
}

func TestHistoryRejectsBadQueries(t *testing.T) {
	h := (&Handler{}).WithHistory(&fakeHistory{})
	for url, want := range map[string]int{
		"/api/v1/history": http.StatusBadRequest,
		"/api/v1/history?metrics=pv_power&source=nope":       http.StatusNotFound,
		"/api/v1/history?metrics=pv_power&from=yesterday":    http.StatusBadRequest,
		"/api/v1/history?metrics=pv_power&from=200&to=100":   http.StatusBadRequest,
		"/api/v1/history?metrics=pv_power&points=3":          http.StatusBadRequest,
		"/api/v1/history/energy?days=0":                      http.StatusBadRequest,
		"/api/v1/history/energy?tz=Mars/Olympus":             http.StatusBadRequest,
		"/api/v1/history?metrics=pv_power&source=srne_main":  http.StatusOK,
		"/api/v1/history/energy?source=srne_main&tz=Etc/UTC": http.StatusOK,
	} {
		if rec := serve(t, h, url); rec.Code != want {
			t.Errorf("%s: status %d, want %d: %s", url, rec.Code, want, rec.Body)
		}
	}

	if rec := serve(t, &Handler{}, "/api/v1/history?metrics=pv_power"); rec.Code != http.StatusNotFound {
		t.Errorf("history off: status %d, want 404", rec.Code)
	}
}

func TestHistoryEnergyDaysStartAtLocalMidnight(t *testing.T) {
	fake := &fakeHistory{}
	h := (&Handler{}).WithHistory(fake)

	rec := serve(t, h, "/api/v1/history/energy?days=3&tz=Europe/Kyiv")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if len(fake.days) != 3 {
		t.Fatalf("days = %v", fake.days)
	}
	for _, day := range append(fake.days, fake.end) {
		if day.Hour() != 0 || day.Minute() != 0 || day.Location().String() != "Europe/Kyiv" {
			t.Errorf("day start %v is not a Kyiv midnight", day)
		}
	}
	var body struct {
		TimeZone string `json:"timeZone"`
		Days     []struct {
			Date   string             `json:"date"`
			Energy map[string]float64 `json:"energy"`
		} `json:"days"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(fake.days[0].Location()).Format(time.DateOnly)
	if body.TimeZone != "Europe/Kyiv" || body.Days[2].Date != today || body.Days[2].Energy["pv_energy_total"] != 2 {
		t.Fatalf("body = %s", rec.Body)
	}
}
