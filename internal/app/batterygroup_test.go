// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// computedGroupConfig is an inverter and two linked batteries in a group that
// no BMS reports.
func computedGroupConfig() config.Config {
	cfg := config.Default()
	cfg.System.BatteryMode = config.BatteryModeCustom
	line := cfg.Buses[0]
	line.ID = "line"
	line.Port = "tcp://127.0.0.1:1"
	line.NetworkProtocol = "rtu_over_tcp"
	cfg.Buses = append(cfg.Buses, line)
	cfg.Devices = append(cfg.Devices,
		config.DeviceConfig{ID: "polo", Name: "Polo", Profile: config.BatteryGroupProfile},
		config.DeviceConfig{ID: "polo_1", Name: "Polo 1", Bus: "line", SlaveID: 1, Profile: "seplos/bms_v3_listen", PartOf: "polo"},
		config.DeviceConfig{ID: "polo_2", Name: "Polo 2", Bus: "line", SlaveID: 2, Profile: "seplos/bms_v3_listen", PartOf: "polo"},
	)
	return cfg
}

func TestAComputedGroupStandsForItsBatteries(t *testing.T) {
	app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
	if err := app.UpdateConfig(computedGroupConfig()); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(app.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if group, _ := saved.Device("polo"); !group.ComputedGroup() || len(saved.Batteries("polo")) != 2 {
		t.Errorf("saved group = %+v", group)
	}

	now := time.Now().UTC()
	put := func(id string, soc, current float64) {
		var values []registers.DecodedValue
		for metric, v := range map[string]float64{metrics.BatterySOC: soc, metrics.BatteryCurrent: current, metrics.BatteryFullCapacity: 208} {
			values = append(values, registers.DecodedValue{ID: metric, Canonical: metric, Value: v, Rendered: strconv.FormatFloat(v, 'f', 1, 64), UpdatedAt: now})
		}
		app.devices[id].state.UpsertTelemetry(values)
		app.devices[id].state.SetServiceStatus("modbus", "connected", true, "", now)
	}
	system := func(metric string) float64 {
		for _, value := range app.combinedSystem(app.GetConfig()) {
			if value.Canonical == metric {
				v, _ := value.Float()
				return v
			}
		}
		return -1
	}

	put("polo_1", 88, -5)
	app.updateBatteryGroups(app.GetConfig())
	if got := system(metrics.BatteryFullCapacity); got != -1 {
		t.Errorf("capacity = %v before the second battery answered", got)
	}
	put("polo_2", 92, -6)
	app.updateBatteryGroups(app.GetConfig())
	for metric, want := range map[string]float64{metrics.BatterySOC: 90, metrics.BatteryCurrent: -11, metrics.BatteryFullCapacity: 416} {
		if got := system(metric); got != want {
			t.Errorf("system %s = %v, want %v", metric, got, want)
		}
	}

	// One falls silent: the group keeps its values and names it.
	app.devices["polo_2"].state.SetServiceStatus("modbus", "error", false, "timeout", time.Time{})
	put("polo_1", 50, -5)
	app.updateBatteryGroups(app.GetConfig())
	snapshot, _ := app.DeviceSnapshot("polo")
	service := snapshot.Services["modbus"]
	if service.Connected || service.LastError != "Polo 2: timeout" || !service.LastSuccess.Equal(now) {
		t.Errorf("group = %+v", service)
	}
	if got := system(metrics.BatterySOC); got != 90 {
		t.Errorf("state of charge = %v, want the last of both batteries", got)
	}

	if _, err := app.ReadRegisters("polo", registers.TableInput, 0x1000, 1); !errors.Is(err, errComputedGroup) {
		t.Errorf("reading registers of the group: %v", err)
	}
	if err := app.guardedWrite("polo", metrics.BatterySOC, 1); err == nil {
		t.Error("a write to the group was accepted")
	}
}

func TestAComputedGroupIsChecked(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*config.Config)
		want   string
	}{
		"one battery": {func(c *config.Config) { c.Devices[3].PartOf = "" }, "at least two batteries"},
		"a bus":       {func(c *config.Config) { c.Devices[1].Bus = "line" }, "has no bus"},
		"other models": {func(c *config.Config) {
			c.Devices[3].Profile = "seplos/bms_v3"
			c.Devices[3].Bus = c.Devices[0].Bus
			c.Devices[3].SlaveID = 9
		}, "one model"},
		"no battery": {func(c *config.Config) { c.Devices[0].PartOf = "polo" }, "joins batteries only"},
		"in a group": {func(c *config.Config) { c.Devices[1].PartOf = "polo" }, "polo"},
	} {
		cfg := computedGroupConfig()
		c.change(&cfg)
		app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
		if err := app.UpdateConfig(cfg); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want %q", name, err, c.want)
		}
	}
}
