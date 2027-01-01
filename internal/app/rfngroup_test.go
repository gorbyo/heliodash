// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
)

// TestListenedBatteryJoinsItsGroup: the second RFN battery is part of the
// group, and a battery that is listened to is a group of nothing.
func TestListenedBatteryJoinsItsGroup(t *testing.T) {
	for _, c := range []struct {
		group string
		ok    bool
	}{{"rfn/bms", true}, {"rfn/bms_listen", false}, {"pace/bms", false}} {
		cfg := config.Default()
		cfg.Devices = []config.DeviceConfig{
			{ID: "gsl", Name: "GSL", Bus: cfg.Buses[0].ID, SlaveID: 2, Profile: c.group},
			{ID: "gsl_2", Name: "GSL 2", Bus: cfg.Buses[0].ID, SlaveID: 1, Profile: "rfn/bms_listen", PartOf: "gsl"},
		}
		if c.group != "rfn/bms_listen" {
			bus := cfg.Buses[0]
			bus.ID, bus.Port = "link", "/dev/ttyUSB9"
			cfg.Buses = append(cfg.Buses, bus)
			cfg.Devices[1].Bus = "link"
		}
		drivers, err := openDrivers(&cfg)
		if err != nil {
			t.Fatalf("%s: %v", c.group, err)
		}
		if err := checkGroupMembers(cfg.Devices, drivers); (err == nil) != c.ok {
			t.Errorf("%s: error = %v", c.group, err)
		}
	}
}
