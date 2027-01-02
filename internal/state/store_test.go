// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package state

import (
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

type recordingDeriver struct {
	observed int
	seen     int
}

func (d *recordingDeriver) Observe(current metrics.Values) {
	d.observed++
	d.seen = len(current)
}

func (d *recordingDeriver) Derive(current metrics.Values) []registers.DecodedValue {
	return []registers.DecodedValue{{ID: "derived_total", Canonical: "derived", Address: 0xFFFF, Group: registers.GroupSlow}}
}

func TestSnapshotAddsDerivedValuesAsSynthetic(t *testing.T) {
	t.Parallel()

	store := New()
	deriver := &recordingDeriver{}
	store.SetDeriver(deriver)
	store.UpsertTelemetry([]registers.DecodedValue{
		{ID: "soc", Canonical: metrics.BatterySOC, Group: registers.GroupFast, Value: 55.0, UpdatedAt: time.Unix(0, 0)},
	})

	if deriver.observed != 2 || deriver.seen != 1 {
		t.Fatalf("Observe calls = %d with %d values, want 2 calls (SetDeriver, upsert) with 1 value", deriver.observed, deriver.seen)
	}
	snapshot := store.Snapshot()
	derived, ok := snapshot.Value("derived_total")
	if !ok || !derived.Synthetic {
		t.Fatalf("derived value = %#v, %t; want a synthetic value", derived, ok)
	}
	if measured, _ := snapshot.Value("soc"); measured.Synthetic {
		t.Fatal("measured value must not be marked synthetic")
	}
}

func TestSnapshotCanonicalLooksUpByMetric(t *testing.T) {
	t.Parallel()

	store := New()
	store.UpsertTelemetry([]registers.DecodedValue{
		{ID: "vendor_soc", Canonical: metrics.BatterySOC, Value: 55.0},
		{ID: "vendor_other", Value: 1.0},
	})

	value, ok := store.Snapshot().Canonical(metrics.BatterySOC)
	if !ok || value.ID != "vendor_soc" {
		t.Fatalf("Canonical(battery_soc) = %#v, %t; want vendor_soc", value, ok)
	}
	if _, ok := store.Snapshot().Canonical(metrics.GridPower); ok {
		t.Fatal("Canonical(grid_power) found a value that was never reported")
	}
}

func TestSnapshotWithoutDeriverHasNoSyntheticValues(t *testing.T) {
	t.Parallel()

	store := New()
	store.UpsertTelemetry([]registers.DecodedValue{{ID: "a", Value: 1.0}})
	if got := len(store.Snapshot().Telemetry); got != 1 {
		t.Fatalf("telemetry count = %d, want 1", got)
	}
}

func TestSetCatalogResetsTelemetryAndFiltersOldPoints(t *testing.T) {
	t.Parallel()

	store := New()
	store.UpsertTelemetry([]registers.DecodedValue{{ID: "kept"}, {ID: "removed"}})
	deriver := &recordingDeriver{}
	store.SetCatalog([]registers.Register{{ID: "kept"}, {ID: "total", Synthetic: true}}, deriver)
	if got := len(store.Snapshot().Telemetry); got != 1 { // the derived value only
		t.Fatalf("telemetry after SetCatalog has %d values, want 1", got)
	}

	// A poll that started with the previous catalog finishes late.
	store.UpsertTelemetry([]registers.DecodedValue{{ID: "kept"}, {ID: "removed"}, {ID: "total"}})
	snapshot := store.Snapshot()
	if _, ok := snapshot.Value("kept"); !ok {
		t.Fatal("value of a catalog point was not accepted")
	}
	if _, ok := snapshot.Value("removed"); ok {
		t.Fatal("value of a point outside the catalog was accepted")
	}
	for _, value := range snapshot.Telemetry {
		if value.ID == "total" && !value.Synthetic {
			t.Fatal("a measured value replaced a synthetic point")
		}
	}
	if deriver.observed != 2 || deriver.seen != 1 {
		t.Fatalf("deriver observed %d times, last with %d values; want 2 and 1", deriver.observed, deriver.seen)
	}
}

func TestImpossibleValuesAreDropped(t *testing.T) {
	t.Parallel()

	store := New()
	start := time.Unix(1_800_000_000, 0)
	read := func(soc float64, after time.Duration) (float64, bool, int) {
		impossible := store.UpsertTelemetry([]registers.DecodedValue{
			{ID: "soc", Canonical: metrics.BatterySOC, Value: soc, UpdatedAt: start.Add(after)},
			{ID: "own", Value: 1e9, UpdatedAt: start.Add(after)},
		})
		value, ok := store.Snapshot().Value("soc")
		if !ok {
			return 0, false, len(impossible)
		}
		number, _ := value.Float()
		return number, true, len(impossible)
	}
	for _, step := range []struct {
		soc     float64
		after   time.Duration
		want    float64
		ok      bool
		dropped int
	}{
		{985, 0, 0, false, 1}, // nothing good yet
		{99, time.Second, 99, true, 0},
		{247.5, 16 * time.Second, 99, true, 1}, // one bad reading: the last stays
		{98, 31 * time.Second, 98, true, 0},
		{985, 3 * time.Minute, 0, false, 1}, // bad for long: no value rather than an old one
		{97, 4 * time.Minute, 97, true, 0},
	} {
		got, ok, dropped := read(step.soc, step.after)
		if got != step.want || ok != step.ok || dropped != step.dropped {
			t.Errorf("%v after %v: %v, %t, %d dropped", step.soc, step.after, got, ok, dropped)
		}
	}
	if _, ok := store.Snapshot().Value("own"); !ok {
		t.Error("a point without a metric was dropped")
	}
}

func TestSnapshotOrderIsSteady(t *testing.T) {
	t.Parallel()

	// None of the points has an address, as in a computed battery group.
	var catalog []registers.Register
	var values []registers.DecodedValue
	for _, id := range []string{"voltage", "current", "soc", "cycles", "health", "power"} {
		catalog = append(catalog, registers.Register{ID: id, Group: registers.GroupFast})
		values = append(values, registers.DecodedValue{ID: id, Group: registers.GroupFast})
	}
	store := New()
	store.SetCatalog(catalog, nil)
	store.UpsertTelemetry(values)
	for range 50 {
		for i, value := range store.Snapshot().Telemetry {
			if value.ID != catalog[i].ID {
				t.Fatalf("point %d is %s, want %s as in the catalog", i, value.ID, catalog[i].ID)
			}
		}
	}
}
