// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package config

import (
	"strings"
	"testing"
)

// groupConfig is an inverter, a battery group and its two batteries.
func groupConfig() Config {
	cfg := Default()
	cfg.Devices = append(cfg.Devices,
		DeviceConfig{ID: "polo", Name: "Polo", Bus: "main", SlaveID: 10},
		DeviceConfig{ID: "polo_1", Name: "Polo 1", Bus: "main", SlaveID: 11, PartOf: "polo"},
		DeviceConfig{ID: "polo_2", Name: "Polo 2", Bus: "main", SlaveID: 12, PartOf: "polo"},
	)
	return cfg
}

func TestStationDevicesLeavesOutTheBatteriesOfAGroup(t *testing.T) {
	t.Parallel()

	cfg := groupConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, dev := range cfg.StationDevices() {
		ids = append(ids, dev.ID)
	}
	if got := strings.Join(ids, " "); got != "inverter polo" {
		t.Fatalf("station devices = %q, want inverter polo", got)
	}
}

func TestValidateGroups(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		change func(*Config)
		want   string
	}{
		"itself":        {func(c *Config) { c.Devices[2].PartOf = "polo_1" }, "the device itself"},
		"missing":       {func(c *Config) { c.Devices[2].PartOf = "gone" }, "does not exist"},
		"nested":        {func(c *Config) { c.Devices[3].PartOf = "polo_1" }, "itself part of"},
		"storm charge":  {func(c *Config) { c.StormCharge.Device = "polo_1" }, "storm_charge.device"},
		"counted twice": {func(c *Config) { c.System.Battery = []string{"polo", "polo_1"} }, "already counts"},
	} {
		cfg := groupConfig()
		tc.change(&cfg)
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: Validate() = %v, want %q", name, err, tc.want)
		}
	}
}

func TestPartOfSurvivesSaving(t *testing.T) {
	t.Parallel()

	path := t.TempDir() + "/config.yaml"
	if err := Save(path, groupConfig()); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Devices[2].PartOf; got != "polo" {
		t.Fatalf("part_of = %q after a save, want polo", got)
	}
}
