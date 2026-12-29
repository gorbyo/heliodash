// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
)

func TestJBDIsAloneOnItsBus(t *testing.T) {
	drivers := map[string]driver.Driver{}
	for id, profile := range map[string]string{"bms": "jbd/bms", "axpert": "voltronic/pi30", "meter": "eastron/sdm120", "other": "rfn/bms"} {
		drv, err := modbusprofile.OpenDevice(profile)
		if err != nil {
			t.Fatal(err)
		}
		drivers[id] = drv
	}
	on := func(id, bus string) config.DeviceConfig { return config.DeviceConfig{ID: id, Bus: bus} }

	if err := checkSharedBuses([]config.DeviceConfig{on("bms", "a"), on("meter", "b"), on("other", "b")}, drivers); err != nil {
		t.Error(err)
	}
	for _, id := range []string{"bms", "axpert"} {
		err := checkSharedBuses([]config.DeviceConfig{on("meter", "a"), on(id, "a")}, drivers)
		if err == nil || !strings.Contains(err.Error(), "device "+id) {
			t.Errorf("%s on a shared bus: error = %v", id, err)
		}
	}
}

func TestBusCarriesOneProtocol(t *testing.T) {
	drivers := map[string]driver.Driver{}
	for id, profile := range map[string]string{"pace1": "pace/ascii", "pace2": "pace/ascii_16s", "modbus": "pace/bms"} {
		drv, err := modbusprofile.OpenDevice(profile)
		if err != nil {
			t.Fatal(err)
		}
		drivers[id] = drv
	}
	on := func(id, bus string) config.DeviceConfig { return config.DeviceConfig{ID: id, Bus: bus} }

	if err := checkSharedBuses([]config.DeviceConfig{on("pace1", "a"), on("pace2", "a"), on("modbus", "b")}, drivers); err != nil {
		t.Error(err)
	}
	err := checkSharedBuses([]config.DeviceConfig{on("modbus", "a"), on("pace1", "a")}, drivers)
	if err == nil || !strings.Contains(err.Error(), "different protocols") {
		t.Errorf("two protocols: error = %v", err)
	}
}

func TestKnocksAreModbus(t *testing.T) {
	for _, knock := range knocks() {
		if knock.Address == 0x0300 || knock.Address == 0x0400 {
			t.Errorf("a register of the JBD protocol is asked for over Modbus: %+v", knock)
		}
	}
}

func TestAddressZero(t *testing.T) {
	for _, c := range []struct {
		profile, port, protocol string
		ok                      bool
	}{
		{"jk/pb_listen", "/dev/ttyUSB0", "rtu", true},
		{"jk/pb_listen", "tcp://10.0.0.5:8899", "rtu_over_tcp", true},
		{"jk/pb_listen", "tcp://10.0.0.5:502", "modbus_tcp", false},
		{"jk/pb", "/dev/ttyUSB0", "rtu", false},
		{"srne/asp", "tcp://10.0.0.5:8899", "rtu_over_tcp", false},
	} {
		cfg := config.Default()
		cfg.Buses[0].Port, cfg.Buses[0].NetworkProtocol = c.port, c.protocol
		cfg.Devices[0].Profile, cfg.Devices[0].SlaveID = c.profile, 0
		if _, err := openDrivers(&cfg); (err == nil) != c.ok {
			t.Errorf("%s over %s: error = %v", c.profile, c.protocol, err)
		}
	}
}
