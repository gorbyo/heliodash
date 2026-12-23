// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package history

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/registers"
)

func openStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "history.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store, path
}

func metric(canonical string, v float64, at time.Time) registers.DecodedValue {
	return registers.DecodedValue{ID: "x_" + canonical, Canonical: canonical, Value: v, UpdatedAt: at}
}

// record feeds one value per call at the given times.
func record(t *testing.T, r *Recorder, source, canonical string, at time.Time, v float64) {
	t.Helper()
	if err := r.Record(context.Background(), at, []Source{{Name: source, Values: []registers.DecodedValue{metric(canonical, v, at)}}}); err != nil {
		t.Fatal(err)
	}
}

var base = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

func TestRecorderAveragesEachMinute(t *testing.T) {
	ctx := context.Background()
	store, _ := openStore(t)
	r := NewRecorder(store, 2*time.Minute)

	record(t, r, "inv", "pv_power", base.Add(10*time.Second), 1000)
	record(t, r, "inv", "pv_power", base.Add(40*time.Second), 2000)
	record(t, r, "inv", "pv_power", base.Add(70*time.Second), 400)
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	points, err := store.Points(ctx, "inv", []string{"pv_power", "load_power"}, base, base.Add(time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	got := points["pv_power"]
	if len(got) != 2 || got[0] != (Point{base.Unix(), 1500}) || got[1] != (Point{base.Unix() + 60, 400}) {
		t.Fatalf("pv_power points = %v", got)
	}
	if _, ok := points["load_power"]; ok {
		t.Fatal("a metric without data must have no entry")
	}

	// Two-minute steps average the minutes.
	points, err = store.Points(ctx, "inv", []string{"pv_power"}, base, base.Add(time.Hour), 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got := points["pv_power"]; len(got) != 1 || got[0].V != 950 {
		t.Fatalf("2-minute points = %v", got)
	}
}

func TestRecorderSkipsStaleValuesAndZeroTotals(t *testing.T) {
	ctx := context.Background()
	store, _ := openStore(t)
	r := NewRecorder(store, 2*time.Minute)

	now := base.Add(5 * time.Second)
	err := r.Record(ctx, now, []Source{{Name: "inv", Values: []registers.DecodedValue{
		metric("pv_power", 900, now.Add(-5*time.Minute)), // stale
		metric("pv_energy_total", 0, now),                // failed read
		metric("grid_power", 0, now),                     // a real zero
		metric("pv_energy_month", 12, now),               // counted from the history
		{ID: "mode", Value: "SBU", Rendered: "SBU", UpdatedAt: now},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	points, err := store.Points(ctx, "inv", []string{"pv_power", "pv_energy_total", "pv_energy_month", "grid_power"}, base, base.Add(time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 1 || len(points["grid_power"]) != 1 {
		t.Fatalf("points = %v, want grid_power only", points)
	}
}

func TestRecorderKeepsTheHourAcrossRestarts(t *testing.T) {
	ctx := context.Background()
	store, path := openStore(t)
	first := NewRecorder(store, 2*time.Minute)
	record(t, first, "inv", "pv_power", base.Add(5*time.Second), 100)
	if err := first.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	store.Close()

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	second := NewRecorder(reopened, 2*time.Minute)
	record(t, second, "inv", "pv_power", base.Add(3*time.Minute), 300)
	if err := second.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	points, err := reopened.Points(ctx, "inv", []string{"pv_power"}, base, base.Add(time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got := points["pv_power"]; len(got) != 2 || got[0].V != 100 || got[1].V != 300 {
		t.Fatalf("points after restart = %v, want the minutes of both runs", got)
	}
}

func TestPrunedHoursFallBackToHourlyAverages(t *testing.T) {
	ctx := context.Background()
	store, _ := openStore(t)
	r := NewRecorder(store, 2*time.Minute)
	record(t, r, "system", "battery_soc", base.Add(5*time.Second), 40)
	record(t, r, "system", "battery_soc", base.Add(65*time.Second), 60)
	record(t, r, "system", "battery_soc", base.Add(time.Hour+5*time.Second), 80)
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	pruned, err := store.Prune(ctx, base.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if pruned != 1 {
		t.Fatalf("pruned %d hours, want 1", pruned)
	}
	points, err := store.Points(ctx, System, []string{"battery_soc"}, base, base.Add(2*time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	want := []Point{{base.Unix(), 50}, {base.Unix() + 3600, 80}}
	if got := points["battery_soc"]; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("points = %v, want %v", got, want)
	}
}

func TestIncreasePerDay(t *testing.T) {
	ctx := context.Background()
	store, _ := openStore(t)
	r := NewRecorder(store, 2*time.Minute)
	kyiv := time.FixedZone("EET", 2*3600)
	day1 := time.Date(2026, 12, 14, 0, 0, 0, 0, kyiv)
	day2 := day1.AddDate(0, 0, 1)
	day3 := day2.AddDate(0, 0, 1)

	// Day 1 runs from 6000 to 6010.5 kWh; 23:30 local belongs to day 1,
	// 00:30 to day 2.
	for _, s := range []struct {
		at time.Time
		v  float64
	}{
		{day1.Add(8 * time.Hour), 6000},
		{day1.Add(14 * time.Hour), 6008},
		{day1.Add(23*time.Hour + 30*time.Minute), 6010.5},
		{day2.Add(30 * time.Minute), 6010.5},
		{day2.Add(13 * time.Hour), 6014},
	} {
		record(t, r, "inv", "pv_energy_total", s.at, s.v)
	}
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	got, err := store.Increase(ctx, "inv", []string{"pv_energy_total", "load_energy_total"}, []time.Time{day1, day2, day3}, day3.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	pv := got["pv_energy_total"]
	if len(pv) != 3 || pv[0] == nil || *pv[0] != 10.5 || pv[1] == nil || *pv[1] != 3.5 || pv[2] != nil {
		t.Fatalf("pv increase = %v", describe(pv))
	}
	if _, ok := got["load_energy_total"]; ok {
		t.Fatal("a counter without data must have no entry")
	}
}

func describe(values []*float64) []any {
	out := make([]any, len(values))
	for i, v := range values {
		if v != nil {
			out[i] = *v
		}
	}
	return out
}

func TestPointEncodesAsPair(t *testing.T) {
	data, err := json.Marshal([]Point{{T: 1765792800, V: 1234.56789}})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "[[1765792800,1234.5679]]" {
		t.Fatalf("json = %s", data)
	}
}

func TestCounterAt(t *testing.T) {
	ctx := context.Background()
	store, _ := openStore(t)
	r := NewRecorder(store, 2*time.Minute)
	base := time.Date(2026, 12, 20, 21, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		at time.Time
		v  float64
	}{
		{base.Add(10 * time.Minute), 100},
		{base.Add(50 * time.Minute), 101},
		{base.Add(time.Hour + 20*time.Minute), 102.5},
		{base.Add(5*time.Hour + 5*time.Minute), 104},
	} {
		record(t, r, "inv", "grid_import_energy_total", s.at, s.v)
	}
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	moments := []time.Time{
		base,                                   // no hour before it
		base.Add(time.Hour),                    // end of the first hour
		base.Add(2 * time.Hour),                // after the second
		base.Add(4 * time.Hour),                // a gap: the last hour with data
		base.Add(5*time.Hour + 30*time.Minute), // inside an hour: that hour
		base.Add(12 * time.Hour),               // more than 6 hours after the data
	}
	got, err := store.CounterAt(ctx, "inv", "grid_import_energy_total", moments)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{nil, 101.0, 102.5, 102.5, 104.0, nil}
	if d := describe(got); len(d) != len(want) {
		t.Fatalf("got %v", d)
	} else {
		for i := range want {
			if d[i] != want[i] {
				t.Errorf("moment %d: %v, want %v", i, d[i], want[i])
			}
		}
	}
	if got, _ := store.CounterAt(ctx, "none", "grid_import_energy_total", moments); len(got) != len(moments) || got[1] != nil {
		t.Errorf("unknown series: %v", describe(got))
	}
}

func TestCounterFirstAndLast(t *testing.T) {
	ctx := context.Background()
	store, _ := openStore(t)
	r := NewRecorder(store, 2*time.Minute)
	base := time.Date(2026, 12, 20, 5, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		at time.Time
		v  float64
	}{
		{base.Add(90 * time.Minute), 200},  // 06:30
		{base.Add(150 * time.Minute), 201}, // 07:30
		{base.Add(8*time.Hour + 30*time.Minute), 205},
	} {
		record(t, r, "inv", "grid_import_energy_total", s.at, s.v)
	}
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	from := []time.Time{base, base.Add(3 * time.Hour), base.Add(20 * time.Hour)}
	to := []time.Time{base.Add(3 * time.Hour), base.Add(18 * time.Hour), base.Add(22 * time.Hour)}
	first, err := store.CounterFirst(ctx, "inv", "grid_import_energy_total", from, to)
	if err != nil {
		t.Fatal(err)
	}
	last, err := store.CounterLast(ctx, "inv", "grid_import_energy_total", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if d := describe(first); d[0] != 200.0 || d[1] != 205.0 || d[2] != nil {
		t.Errorf("first %v", d)
	}
	if d := describe(last); d[0] != 201.0 || d[1] != 205.0 || d[2] != nil {
		t.Errorf("last %v", d)
	}
}

// storedRows counts the hours in the database, not in memory.
func storedRows(t *testing.T, store *Store) int {
	t.Helper()
	var n int
	if err := store.db.QueryRow(`SELECT count(*) FROM hours`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRecorderWritesEveryTenMinutes(t *testing.T) {
	ctx := context.Background()
	store, path := openStore(t)
	r := NewRecorder(store, 2*time.Minute)

	// Five minutes are read back before any of them is written.
	for i := range 5 {
		record(t, r, "inv", "pv_power", base.Add(time.Duration(i)*time.Minute+10*time.Second), float64(100*(i+1)))
	}
	if n := storedRows(t, store); n != 0 {
		t.Fatalf("%d hours written within the first minutes", n)
	}
	points, err := store.Points(ctx, "inv", []string{"pv_power"}, base, base.Add(time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got := points["pv_power"]; len(got) != 4 || got[3] != (Point{base.Unix() + 180, 400}) {
		t.Fatalf("points before the write = %v", got)
	}
	last, err := store.CounterLast(ctx, "inv", "pv_power", []time.Time{base}, []time.Time{base.Add(time.Hour)})
	if err != nil || last[0] == nil || *last[0] != 400 {
		t.Fatalf("CounterLast before the write = %v, %v", last, err)
	}

	// Ten minutes after the first, the hour is written.
	for i := 5; i <= 11; i++ {
		record(t, r, "inv", "pv_power", base.Add(time.Duration(i)*time.Minute+10*time.Second), 50)
	}
	if n := storedRows(t, store); n != 1 {
		t.Fatalf("%d hours written after ten minutes, want 1", n)
	}

	// A restart: what the flush on shutdown wrote is there.
	record(t, r, "inv", "pv_power", base.Add(12*time.Minute+10*time.Second), 70)
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	store.Close()
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	points, err = reopened.Points(ctx, "inv", []string{"pv_power"}, base, base.Add(time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got := points["pv_power"]; len(got) != 13 || got[12] != (Point{base.Unix() + 720, 70}) {
		t.Fatalf("points after a restart = %v", got)
	}
}

func TestMinuteMax(t *testing.T) {
	ctx := context.Background()
	store, _ := openStore(t)
	r := NewRecorder(store, 2*time.Minute)
	for i, v := range []float64{230, 0, 0} {
		at := base.Add(time.Duration(i)*time.Minute + 10*time.Second)
		if err := r.Record(ctx, at, []Source{
			{Name: "main", Values: []registers.DecodedValue{metric("grid_voltage", v, at)}},
			{Name: "charger", Values: []registers.DecodedValue{metric("grid_voltage", v/2, at)}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := store.MinuteMax(ctx, []string{"main", "charger", "missing"}, []string{"grid_voltage"}, base, base.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]float64{base.Unix(): 230, base.Unix() + 60: 0, base.Unix() + 120: 0}
	if len(got) != len(want) {
		t.Fatalf("MinuteMax = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("MinuteMax = %v, want %v", got, want)
		}
	}
}
