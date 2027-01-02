// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package config

import (
	"fmt"
	"slices"
	"strings"
)

// StationDevices returns the devices that make up the station: all but the
// batteries read on their own inside a group (part_of), whose charge, current
// and capacity the group reports already. Whatever adds devices up, controls
// them or publishes them goes over these.
func (c Config) StationDevices() []DeviceConfig {
	out := make([]DeviceConfig, 0, len(c.Devices))
	for _, dev := range c.Devices {
		if dev.PartOf == "" {
			out = append(out, dev)
		}
	}
	return out
}

// BatteryGroupProfile is the profile of a battery group that no BMS reports:
// HelioDash computes it from the batteries that name it in part_of.
const BatteryGroupProfile = "heliodash/battery_group"

// ComputedGroup reports whether the device is such a group.
func (d DeviceConfig) ComputedGroup() bool {
	return strings.EqualFold(strings.TrimSpace(d.Profile), BatteryGroupProfile)
}

// Batteries returns the devices that are part of the battery group id.
func (c Config) Batteries(id string) []DeviceConfig {
	var out []DeviceConfig
	for _, dev := range c.Devices {
		if dev.PartOf == id {
			out = append(out, dev)
		}
	}
	return out
}

// validateGroups checks that each part_of names a device of the station, and
// that nothing takes a battery inside a group for a device of the station.
func (c Config) validateGroups() error {
	for _, dev := range c.Devices {
		if dev.PartOf == "" {
			continue
		}
		if dev.PartOf == dev.ID {
			return fmt.Errorf("device %s: part_of names the device itself", dev.ID)
		}
		group, ok := c.Device(dev.PartOf)
		if !ok {
			return fmt.Errorf("device %s: part_of names device %q, which does not exist", dev.ID, dev.PartOf)
		}
		if group.PartOf != "" {
			return fmt.Errorf("device %s: part_of names %s, which is itself part of %s", dev.ID, group.ID, group.PartOf)
		}
		if c.StormCharge.Device == dev.ID {
			return fmt.Errorf("storm_charge.device names %s, a battery that is part of %s", dev.ID, dev.PartOf)
		}
		for _, list := range [][]string{c.System.Grid, c.System.PV, c.System.Battery, c.System.Load} {
			if slices.Contains(list, dev.ID) {
				return fmt.Errorf("system names %s, which already counts as part of %s; name %s instead", dev.ID, dev.PartOf, dev.PartOf)
			}
		}
	}
	return nil
}
