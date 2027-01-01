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

// rfnPair is an app with a group of RFN batteries and the one listened to.
func rfnPair(t *testing.T) *App {
	t.Helper()
	cfg := config.Default()
	link := cfg.Buses[0]
	link.ID, link.Port = "link", "/dev/ttyUSB9"
	cfg.Buses = append(cfg.Buses, link)
	cfg.Devices = []config.DeviceConfig{
		{ID: "gsl", Name: "GSL", Bus: cfg.Buses[0].ID, SlaveID: 1, Profile: "rfn/bms"},
		{ID: "gsl_2", Name: "GSL 2", Bus: "link", SlaveID: 1, Profile: "rfn/bms_listen", PartOf: "gsl"},
	}
	a := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
	if err := a.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return a
}

// says puts values into a device's state by point.
func says(a *App, device string, at time.Time, values map[string]float64) {
	catalog := a.DeviceDriver(device).Catalog()
	var out []registers.DecodedValue
	for id, number := range values {
		reg, _ := registers.FindByID(catalog, id)
		out = append(out, registers.DecodedValue{
			ID: id, Canonical: reg.Canonical, Value: number, Rendered: strconv.FormatFloat(number, 'f', 2, 64), UpdatedAt: at,
		})
	}
	a.devices[device].state.UpsertTelemetry(out)
}

// The values the pair had on 2027-01-01.
var (
	rfnGroup = map[string]float64{
		"battery_current": -12.16, "battery_voltage": 53.70, "battery_soc": 89, "battery_soh": 94, "battery_remaining_capacity": 168.85,
		"battery_full_capacity": 188, "battery_design_capacity": 200, "battery_cycles": 675, "cell_1_voltage": 3.348, "cell_2_voltage": 3.352, "cell_temperature_1": 16.3,
	}
	rfnSecond = map[string]float64{
		"battery_current": -5.86, "battery_voltage": 53.71, "battery_soc": 90, "battery_soh": 94, "battery_remaining_capacity": 84.87,
		"battery_full_capacity": 94, "battery_design_capacity": 100, "battery_cycles": 726, "cell_1_voltage": 3.354, "cell_2_voltage": 3.348, "cell_temperature_1": 15.4,
	}
)

func TestFirstBatteryIsWhatTheSecondLeaves(t *testing.T) {
	a := rfnPair(t)
	now := time.Now().UTC()
	says(a, "gsl", now, rfnGroup)
	if values, ok := a.FirstBattery("gsl"); ok {
		t.Errorf("the second battery was not read, and the first is %v", values)
	}
	says(a, "gsl_2", now.Add(-20*time.Second), rfnSecond)

	read := func() map[string]string {
		values, _ := a.FirstBattery("gsl")
		got := map[string]string{}
		for _, v := range values {
			got[v.ID] = v.Rendered
		}
		return got
	}
	want := map[string]string{
		"battery_current": "-6.30", "battery_voltage": "53.70", "battery_soc": "89", "battery_soh": "94", "battery_remaining_capacity": "83.98",
		"battery_full_capacity": "94.00", "cell_1_voltage": "3.35", "cell_2_voltage": "3.35", "cell_temperature_1": "16.30",
	}
	got := read()
	for id, text := range want {
		if got[id] != text {
			t.Errorf("%s = %q, want %q", id, got[id], text)
		}
	}
	if len(got) != len(want) {
		t.Errorf("values = %v: the group's cycles are not the first battery's", got)
	}
	if _, ok := a.FirstBattery("gsl_2"); ok {
		t.Error("a battery of the group has a first one")
	}

	// Read too far apart, the currents are not of one moment.
	says(a, "gsl", now, map[string]float64{"battery_current": -12.16})
	says(a, "gsl_2", now.Add(-2*time.Minute), map[string]float64{"battery_current": -5.86})
	if got := read(); got["battery_current"] != "" || got["battery_soc"] != "89" {
		t.Errorf("read two minutes apart: %v", got)
	}
	// Once the second is silent, only what the group says of the first is left.
	old := now.Add(-time.Hour)
	says(a, "gsl_2", old, rfnSecond)
	if got := read(); got["battery_soc"] != "" || got["battery_remaining_capacity"] != "" || got["cell_1_voltage"] == "" {
		t.Errorf("with a silent second battery: %v", got)
	}
}

func TestFirstBatteryNeedsAllTheOthers(t *testing.T) {
	a := rfnPair(t)
	now := time.Now().UTC()
	three := map[string]float64{"battery_remaining_capacity": 250, "battery_full_capacity": 282, "battery_design_capacity": 300}
	says(a, "gsl", now, three)
	says(a, "gsl_2", now, rfnSecond)
	if values, ok := a.FirstBattery("gsl"); ok {
		t.Errorf("two of three batteries pass for one: %v", values)
	}
}

func TestPairWithItsFirstBatteryIsCompared(t *testing.T) {
	a := rfnPair(t)
	start := time.Now().UTC().Add(-time.Hour)
	at := start
	second := map[string]float64{}
	for id, number := range rfnSecond {
		second[id] = number
	}
	second["battery_remaining_capacity"], second["battery_soc"] = 78, 82
	second["cell_2_voltage"] = 3.320 // 34 mV below the other
	for ; at.Before(start.Add(20 * time.Minute)); at = at.Add(time.Minute) {
		says(a, "gsl", at, rfnGroup)
		says(a, "gsl_2", at, second)
		a.observeBalance(at, a.GetConfig())
	}
	verdict, ok := a.BatteryBalance("gsl")
	// The first battery has 90.85 of 94 Ah, 96 %.
	if !ok || len(verdict.Findings) != 2 || !verdict.CurrentJudged ||
		verdict.Findings[0].Kind != batterybalance.Charge || verdict.Findings[0].Battery != "gsl_2" || verdict.Findings[0].Other != "gsl" ||
		verdict.Findings[1].Kind != batterybalance.Cells || verdict.Findings[1].Battery != "gsl_2" {
		t.Errorf("verdict = %+v, %v", verdict, ok)
	}

	for end := at.Add(20 * time.Minute); at.Before(end); at = at.Add(time.Minute) {
		says(a, "gsl", at, rfnGroup)
		a.observeBalance(at, a.GetConfig())
	}
	if verdict, _ := a.BatteryBalance("gsl"); len(verdict.Silent) != 1 || verdict.Silent[0] != "gsl_2" {
		t.Errorf("silent = %v, want the second battery alone", verdict.Silent)
	}
}
