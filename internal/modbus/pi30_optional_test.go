// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"slices"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/pi30"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

// pollOnce polls everything of a MAX that does not know the refused inquiries.
func pollOnce(t *testing.T, refused ...pi30.Command) (*state.Store, *fakePI30, *Service) {
	t.Helper()
	fake := &fakePI30{answers: axpertAnswers()}
	for _, command := range refused {
		delete(fake.answers, command)
	}
	drv, err := modbusprofile.OpenDevice("voltronic/pi30_max")
	if err != nil {
		t.Fatal(err)
	}
	store, bus := state.New(), NewBus()
	store.SetCatalog(drv.Catalog(), driver.NewDeriver(drv))
	cfg := config.Config{
		Buses:   []config.BusConfig{{ID: "b", SerialConfig: fake.start(t)}},
		Devices: []config.DeviceConfig{{ID: "d", Bus: "b", SlaveID: 1}},
	}
	service := NewService("d", retryProvider{cfg: cfg, drv: drv}, bus, store)
	t.Cleanup(bus.Close)
	service.pollGroup(registers.GroupFast)
	service.pollGroup(registers.GroupSlow)
	return store, fake, service
}

func rendered(store *state.Store, id string) string {
	for _, v := range store.Snapshot().Telemetry {
		if v.ID == id {
			return v.Rendered
		}
	}
	return ""
}

func TestOptionalPointsOfAFullDevice(t *testing.T) {
	t.Parallel()
	store, _, _ := pollOnce(t)
	for id, want := range map[string]string{"total_production": "12345.7", "total_load_consumption": "67.9", "pv_power": "1210"} {
		if got := rendered(store, id); got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
	if absent := store.Snapshot().Absent; len(absent) != 0 {
		t.Errorf("absent: %v", absent)
	}
}

func TestOptionalPointsTheDeviceLacks(t *testing.T) {
	t.Parallel()
	store, fake, service := pollOnce(t, pi30.CommandStatus2, pi30.CommandPVEnergy, pi30.CommandLoadEnergy)
	snapshot := store.Snapshot()
	if got := snapshot.Services["modbus"]; got.Status != pollConnected || got.LastError != "" {
		t.Errorf("status %+v, want connected", got)
	}
	want := []string{"pv2_current", "pv2_power", "pv2_voltage", "total_load_consumption", "total_production"}
	if !slices.Equal(snapshot.Absent, want) {
		t.Errorf("absent %v, want %v", snapshot.Absent, want)
	}
	if got := rendered(store, "pv_power"); got != "184" {
		t.Errorf("pv_power = %q, want that of the only input", got)
	}

	before := fake.requests.Load()
	service.pollGroup(registers.GroupFast)
	if got := fake.requests.Load() - before; got != 2 {
		t.Errorf("%d inquiries in the next cycle, want 2: the absent input is left alone", got)
	}
}
