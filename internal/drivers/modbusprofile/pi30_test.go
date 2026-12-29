// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"maps"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/pi30"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestPI30Profiles(t *testing.T) {
	words := map[uint16]uint16{}
	for command, text := range map[pi30.Command]string{
		pi30.CommandStatus:   "230.4 49.9 229.8 50.0 0345 0298 006 410 52.60 012 078 0041 03.5 145.2 52.55 00000 00010110 00 00 00184 010",
		pi30.CommandRating:   "230.0 21.7 230.0 50.0 21.7 5000 4000 48.0 46.0 42.0 56.4 54.0 2 30 060 0 2 1 9 01 0 0 54.0 0 1 000 0",
		pi30.CommandMode:     "B",
		pi30.CommandWarnings: "000001000000000010000000000000050101",
		pi30.CommandPVEnergy: "12345678", pi30.CommandLoadEnergy: "00067890",
	} {
		got, err := pi30.Registers(command, text)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(words, got)
	}
	for profile, charger := range map[string]string{
		"voltronic/pi30": "Solar first", "voltronic/pi30_vm": "Solar first", "voltronic/pi30_king": "Solar to battery first, no grid",
	} {
		drv, err := OpenDevice(profile)
		if err != nil {
			t.Fatal(err)
		}
		got, reads := map[string]string{}, 0
		for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
			for _, read := range driver.ReadPlan(drv, group) {
				reads++
				for _, reg := range read.Registers {
					raw := make([]uint16, reg.Count)
					for i := range raw {
						raw[i] = words[reg.Address+uint16(i)]
					}
					value, err := reg.Decode(raw, time.Unix(1000, 0))
					if err != nil {
						t.Fatalf("%s: %v", reg.ID, err)
					}
					got[reg.ID] = value.Rendered
				}
			}
		}
		if reads != 6 {
			t.Errorf("%s takes %d reads, want one for each inquiry", profile, reads)
		}
		if got["inverter_warnings_3"] != "" && got["inverter_warnings_3"] != "Low PV energy, Battery equalization" {
			t.Errorf("%s: warnings 3 = %q", profile, got["inverter_warnings_3"])
		}
		for id, want := range map[string]string{
			"total_production": "12345.7", "total_load_consumption": "67.9",
			"machine_state": "Battery mode", "output_voltage": "229.8", "battery_current": "-12", "battery_charging_current": "12",
			"inverter_status": "Charging from PV, Charging, Load on", "inverter_warnings": "No grid", "inverter_warnings_2": "Overload",
			"output_source_priority": "Solar, Battery, Utility", "charger_source_priority": charger, "battery_type": "User defined",
			"battery_recharge_voltage": "46.0", "battery_redischarge_voltage": "54.0", "battery_cutoff_voltage": "42.0",
			"bulk_charge_voltage": "56.4", "float_charge_voltage": "54.0", "maximum_charge_current": "60",
			"maximum_ac_charge_current": "30", "output_mode": "Single", "rated_power": "4000", "rated_battery_voltage": "48",
		} {
			if got[id] != want {
				t.Errorf("%s: %s = %q, want %q", profile, id, got[id], want)
			}
		}
	}
}
