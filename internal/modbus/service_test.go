// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only or commercial license (see LICENSE, NOTICE, COMMERCIAL.md).

package modbus

import (
	"strings"
	"testing"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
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

type tableClient struct {
	gomodbus.Client
	calls []string
}

func (c *tableClient) ReadHoldingRegisters(address, quantity uint16) ([]byte, error) {
	c.calls = append(c.calls, "holding")
	return make([]byte, quantity*2), nil
}

func (c *tableClient) ReadInputRegisters(address, quantity uint16) ([]byte, error) {
	c.calls = append(c.calls, "input")
	return make([]byte, quantity*2), nil
}

func TestReadTableSelectsFunctionCode(t *testing.T) {
	t.Parallel()

	client := &tableClient{}
	for _, table := range []registers.Table{"", registers.TableHolding, registers.TableInput} {
		if _, err := readTable(client, table, 0, 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := readTable(client, "coils", 0, 1); err == nil {
		t.Fatal("unknown table should fail")
	}
	want := []string{"holding", "holding", "input"}
	if strings.Join(client.calls, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %v, want %v", client.calls, want)
	}
}

func TestRawFromSnapshotUsesWordOfSignedValue(t *testing.T) {
	t.Parallel()

	snapshot := state.Snapshot{
		Telemetry: []registers.DecodedValue{
			{ID: "on_grid_max_power", Raw: -50, RawWords: []uint16{0xFFCE}},
		},
	}
	if value, ok := rawFromSnapshot(snapshot, "on_grid_max_power"); !ok || value != 0xFFCE {
		t.Fatalf("value = 0x%04X, %v", value, ok)
	}
}
