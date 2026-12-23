// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestSinceStart(t *testing.T) {
	counter := func(metric string, value float64) registers.DecodedValue {
		return registers.DecodedValue{ID: metric, Canonical: metric, Value: value}
	}
	start := map[counterKey]counterStart{
		{"main", metrics.PVEnergyTotal}:         {value: 1000},
		{"main", metrics.GridImportEnergyTotal}: {value: 500},
		{"other", metrics.LoadEnergyTotal}:      {value: 1},
	}
	got := sinceStart("main", []registers.DecodedValue{
		counter(metrics.PVEnergyTotal, 1012.5),
		counter(metrics.GridImportEnergyTotal, 499), // went back: a new inverter
		counter(metrics.LoadEnergyTotal, 700),       // no start known for this device
		counter(metrics.GridExportEnergyTotal, 0),   // never exported
		counter(metrics.PVEnergyToday, 3),           // not a total
	}, start)
	if len(got) != 2 {
		t.Fatalf("got %d values, want PV and export: %#v", len(got), got)
	}
	if got[0].Canonical != metrics.PVEnergyTotal || got[0].Rendered != "12.5" {
		t.Errorf("PV: %s %s", got[0].Canonical, got[0].Rendered)
	}
	if got[1].Canonical != metrics.GridExportEnergyTotal || got[1].Rendered != "0.0" {
		t.Errorf("export: %s %s", got[1].Canonical, got[1].Rendered)
	}
}

func TestMonthStart(t *testing.T) {
	zone := time.FixedZone("EET", 2*3600)
	got := monthStart(time.Date(2026, 12, 24, 0, 45, 0, 0, zone))
	if want := time.Date(2026, 12, 1, 0, 0, 0, 0, zone); !got.Equal(want) {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// TestEnergyMonth counts the month of two inverters from a history that
// covers the start of the month, and from one that begins within it.
func TestEnergyMonth(t *testing.T) {
	ctx := context.Background()
	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	now := month.AddDate(0, 0, 20).Add(12 * time.Hour)
	reading := func(value float64, at time.Time) []registers.DecodedValue {
		return []registers.DecodedValue{{
			ID: "total_load_consumption", Canonical: metrics.LoadEnergyTotal, Unit: "kWh", Value: value, UpdatedAt: at,
		}}
	}
	for _, c := range []struct {
		name  string
		first time.Time
		since time.Time
	}{
		{"whole month", month.Add(-30 * time.Minute), time.Time{}},
		{"from the 16th", month.AddDate(0, 0, 15), month.AddDate(0, 0, 15)},
	} {
		t.Run(c.name, func(t *testing.T) {
			app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
			if err := app.UpdateConfig(twoDeviceConfig()); err != nil {
				t.Fatal(err)
			}
			store, err := history.Open(filepath.Join(t.TempDir(), "history.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			recorder := history.NewRecorder(store, 2*time.Minute)
			for _, at := range []time.Time{c.first, c.first.Add(time.Minute), c.first.Add(48 * time.Hour)} {
				grown := at.Sub(c.first).Hours()
				if err := recorder.Record(ctx, at, []history.Source{
					{Name: "inverter", Values: reading(1000+grown, at)},
					{Name: "second", Values: reading(200+grown, at)},
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := recorder.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			app.devices["inverter"].state.UpsertTelemetry(reading(1100, now))
			app.devices["second"].state.UpsertTelemetry(reading(250, now))

			if got := app.energyMonthValues(app.GetConfig(), now); got != nil {
				t.Fatalf("values before the start is known: %#v", got)
			}
			if err := app.loadEnergyMonth(ctx, store, now); err != nil {
				t.Fatal(err)
			}
			got := app.energyMonthValues(app.GetConfig(), now)
			if len(got) != 1 || got[0].Canonical != metrics.LoadEnergyMonth {
				t.Fatalf("got %#v, want the load alone", got)
			}
			if value, _ := got[0].Float(); value < 149.9 || value > 150.1 {
				t.Errorf("load of the month = %v, want 150", value)
			}
			if since, partial := app.EnergyMonthSince(); partial == c.since.IsZero() || !since.Equal(c.since) {
				t.Errorf("since = %v %v, want %v", since, partial, c.since)
			}
			if got := app.energyMonthValues(app.GetConfig(), now.AddDate(0, 1, 0)); got != nil {
				t.Errorf("last month's start used in the next: %#v", got)
			}
		})
	}
}
