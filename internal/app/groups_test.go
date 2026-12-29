// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/batterybalance"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// batteryGroupConfig is an inverter and a battery group with its two
// batteries, the batteries first, in the custom battery mode.
func batteryGroupConfig() config.Config {
	cfg := config.Default()
	cfg.System.BatteryMode = config.BatteryModeCustom
	bus := cfg.Devices[0].Bus
	cfg.Devices = append([]config.DeviceConfig{
		{ID: "polo_1", Name: "Polo 1", Bus: bus, SlaveID: 11, Profile: "seplos/bms_v3", PartOf: "polo"},
		{ID: "polo_2", Name: "Polo 2", Bus: bus, SlaveID: 12, Profile: "seplos/bms_v3", PartOf: "polo"},
		{ID: "polo", Name: "Polo", Bus: bus, SlaveID: 10, Profile: "seplos/bms_v3_system"},
	}, cfg.Devices...)
	return cfg
}

func TestTheBatteriesOfAGroupAreNotCountedTwice(t *testing.T) {
	app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
	if err := app.UpdateConfig(batteryGroupConfig()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	put := func(id, metric string, v float64) {
		text := strconv.FormatFloat(v, 'f', 1, 64)
		app.devices[id].state.UpsertTelemetry([]registers.DecodedValue{{
			ID: metric, Canonical: metric, Value: v, Rendered: text, UpdatedAt: now,
		}})
	}
	for id, values := range map[string][3]float64{
		"polo": {77, 416, -52}, "polo_1": {90, 208, -26}, "polo_2": {64, 208, -26},
	} {
		put(id, metrics.BatterySOC, values[0])
		put(id, metrics.BatteryFullCapacity, values[1])
		put(id, metrics.BatteryCurrent, values[2])
	}

	got := map[string]float64{}
	for _, value := range app.combinedSystem(app.GetConfig()) {
		got[value.Canonical], _ = value.Float()
	}
	for metric, want := range map[string]float64{
		metrics.BatterySOC: 77, metrics.BatteryFullCapacity: 416, metrics.BatteryCurrent: -52,
	} {
		if got[metric] != want {
			t.Errorf("system %s = %v, want %v, the group's", metric, got[metric], want)
		}
	}

	if soc, ok := (stormTelemetry{app}).MeasuredSOC(); !ok || soc != 77 {
		t.Errorf("measured state of charge = %v, %t; want the group's 77", soc, ok)
	}
	if id := app.StormDeviceID(); id != "inverter" {
		t.Errorf("storm charge device = %q, want inverter", id)
	}
}

func TestASilentBatteryOfAGroupDoesNotRestartTheService(t *testing.T) {
	app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
	if err := app.UpdateConfig(batteryGroupConfig()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	app.devices["polo_1"].state.SetServiceStatus("modbus", "error", false, "timeout", now.Add(-time.Hour))
	if restart, id, _, _ := app.shouldTriggerWatchdog(now); restart {
		t.Fatalf("the watchdog restarts for %s", id)
	}
	app.devices["polo"].state.SetServiceStatus("modbus", "error", false, "timeout", now.Add(-time.Hour))
	if restart, _, _, _ := app.shouldTriggerWatchdog(now); !restart {
		t.Fatal("the watchdog does not see the silent group")
	}
}

func TestPartOfJoinsBatteriesOnly(t *testing.T) {
	cfg := batteryGroupConfig()
	cfg.Devices[0].PartOf = "inverter"
	if _, err := openDrivers(&cfg); err == nil || !strings.Contains(err.Error(), "batteries only") {
		t.Fatalf("openDrivers() = %v, want a refusal", err)
	}
}

func TestTheBatteriesOfAGroupAreCompared(t *testing.T) {
	app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
	if err := app.UpdateConfig(batteryGroupConfig()); err != nil {
		t.Fatal(err)
	}
	put := func(id string, soc float64, at time.Time) {
		app.devices[id].state.UpsertTelemetry([]registers.DecodedValue{{
			ID: metrics.BatterySOC, Canonical: metrics.BatterySOC, Value: soc,
			Rendered: strconv.FormatFloat(soc, 'f', 1, 64), UpdatedAt: at,
		}})
	}
	start := time.Now().UTC().Add(-time.Hour)
	at := start
	for ; at.Before(start.Add(20 * time.Minute)); at = at.Add(10 * time.Second) {
		put("polo_1", 80, at)
		put("polo_2", 73, at)
		app.observeBalance(at, app.GetConfig())
	}
	verdict, ok := app.BatteryBalance("polo")
	if !ok || verdict.Level != batterybalance.Watch || len(verdict.Findings) != 1 || verdict.Findings[0].Battery != "polo_2" {
		t.Errorf("verdict = %+v, %v; want polo_2 lower, to watch", verdict, ok)
	}
	if _, ok := app.BatteryBalance("polo_1"); ok {
		t.Error("a battery of the group has a balance of its own")
	}

	// One goes silent: that is told after a while, and nothing is compared.
	for end := at.Add(10 * time.Minute); at.Before(end); at = at.Add(10 * time.Second) {
		put("polo_1", 80, at)
		app.observeBalance(at, app.GetConfig())
	}
	verdict, _ = app.BatteryBalance("polo")
	if verdict.Level != "" || len(verdict.Silent) != 1 || verdict.Silent[0] != "polo_2" {
		t.Errorf("verdict = %+v, want polo_2 silent", verdict)
	}
}

// TestOnlyAGroupTakesBatteries: linked JK batteries each speak for
// themselves, and a Seplos group has no batteries of others. Such a
// configuration is not saved, but one that is there already starts.
func TestOnlyAGroupTakesBatteries(t *testing.T) {
	for _, c := range []struct {
		profile, partOf string
		ok              bool
	}{
		{"jk/pb", "polo_3", false},
		{"seplos/bms_v3", "polo_3", false},
		{"jk/pb", "polo", false},
		{"seplos/bms_v3", "polo", true},
		{"jk/pb", "", true},
	} {
		app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
		cfg := batteryGroupConfig()
		bus := cfg.Devices[0].Bus
		cfg.Devices = append(cfg.Devices,
			config.DeviceConfig{ID: "polo_3", Name: "Polo 3", Bus: bus, SlaveID: 21, Profile: "seplos/bms_v3"},
			config.DeviceConfig{ID: "added", Name: "Added", Bus: bus, SlaveID: 22, Profile: c.profile, PartOf: c.partOf})
		if _, err := openDrivers(&cfg); err != nil {
			t.Errorf("%s in %q: openDrivers() = %v, want a start", c.profile, c.partOf, err)
		}
		if err := app.UpdateConfig(cfg); (err == nil) != c.ok {
			t.Errorf("%s in %q: UpdateConfig() = %v", c.profile, c.partOf, err)
		}
	}
}
