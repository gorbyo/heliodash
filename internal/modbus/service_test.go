package modbus

import (
	"testing"

	"github.com/gorbyo/solargo/internal/registers"
	"github.com/gorbyo/solargo/internal/state"
)

func TestRawFromSnapshotFindsUint16Value(t *testing.T) {
	t.Parallel()

	snapshot := state.Snapshot{
		Telemetry: []registers.DecodedValue{
			{ID: "battery_discharge_stop", Raw: 20},
		},
	}

	value, ok := rawFromSnapshot(snapshot, "battery_discharge_stop")
	if !ok {
		t.Fatal("expected value to be found")
	}
	if value != 20 {
		t.Fatalf("value = %d, want 20", value)
	}
}
