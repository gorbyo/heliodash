// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/batterybalance"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/registers"
)

// TestRFNPairIsCompared: both batteries are read on their link, the first at
// address 0, and the cells are judged from their voltages.
func TestRFNPairIsCompared(t *testing.T) {
	cfg := config.Default()
	link := cfg.Buses[0]
	link.ID, link.Port = "link", "/dev/ttyUSB9"
	cfg.Buses = append(cfg.Buses, link)
	cfg.Devices = []config.DeviceConfig{
		{ID: "gsl", Name: "GSL", Bus: cfg.Buses[0].ID, SlaveID: 1, Profile: "rfn/bms"},
		{ID: "gsl_1", Name: "GSL 1", Bus: "link", SlaveID: 0, Profile: "rfn/bms_pack", PartOf: "gsl"},
		{ID: "gsl_2", Name: "GSL 2", Bus: "link", SlaveID: 1, Profile: "rfn/bms_pack", PartOf: "gsl"},
	}
	a := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
	if err := a.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	says := func(device string, at time.Time, values map[string]float64) {
		catalog := a.DeviceDriver(device).Catalog()
		var out []registers.DecodedValue
		for id, number := range values {
			reg, _ := registers.FindByID(catalog, id)
			out = append(out, registers.DecodedValue{
				ID: id, Canonical: reg.Canonical, Value: number, Rendered: strconv.FormatFloat(number, 'f', 3, 64), UpdatedAt: at,
			})
		}
		a.devices[device].state.UpsertTelemetry(out)
	}
	at := time.Now().UTC().Add(-time.Hour)
	for range 20 {
		says("gsl_1", at, map[string]float64{"battery_current": 7, "battery_soc": 80, "battery_full_capacity": 94, "cell_1_voltage": 3.311, "cell_2_voltage": 3.320, "cell_3_voltage": 0})
		says("gsl_2", at, map[string]float64{"battery_current": 7, "battery_soc": 80, "battery_full_capacity": 94, "cell_1_voltage": 3.316, "cell_2_voltage": 3.280})
		a.observeBalance(at, a.GetConfig())
		at = at.Add(time.Minute)
	}
	verdict, ok := a.BatteryBalance("gsl")
	if !ok || !verdict.CurrentJudged || len(verdict.Findings) != 1 ||
		verdict.Findings[0].Kind != batterybalance.Cells || verdict.Findings[0].Battery != "gsl_2" {
		t.Errorf("verdict = %+v, %v; want the cells of the second", verdict, ok)
	}
}
