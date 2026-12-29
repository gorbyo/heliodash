// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"slices"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

// oneBattery is a StatusProvider whose every device is the same Seplos pack.
type oneBattery struct {
	StatusProvider
	drv    driver.Driver
	values []registers.DecodedValue
}

func (b oneBattery) DeviceDriver(string) driver.Driver { return b.drv }
func (b oneBattery) DeviceSnapshot(string) (state.Snapshot, bool) {
	return state.Snapshot{Telemetry: b.values}, true
}

func TestTheStatusGivesTheCellsOfABatteryInsideAGroup(t *testing.T) {
	t.Parallel()

	drv, err := modbusprofile.OpenDevice("seplos/bms_v3")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{status: oneBattery{drv: drv, values: []registers.DecodedValue{
		{ID: "battery_soc", Canonical: "battery_soc"},
		{ID: "cell_16_voltage"},
		{ID: "cell_voltage_average"},
		{ID: "cell_temperature_1"},
		{ID: "cell_temperature_max"},
	}}}
	for partOf, want := range map[string][]string{
		"":     {"battery_soc"},
		"polo": {"battery_soc", "cell_16_voltage", "cell_temperature_1"},
	} {
		status, _, _ := h.describeDevice(config.Default(), config.DeviceConfig{ID: "polo_1", PartOf: partOf})
		var ids []string
		for _, value := range status.Battery {
			ids = append(ids, value.ID)
		}
		if !slices.Equal(ids, want) || status.PartOf != partOf {
			t.Errorf("part of %q: battery values %v, want %v", partOf, ids, want)
		}
	}
}
