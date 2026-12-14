package state

import (
	"testing"
	"time"

	"github.com/gorbyo/solargo/internal/metrics"
	"github.com/gorbyo/solargo/internal/registers"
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
