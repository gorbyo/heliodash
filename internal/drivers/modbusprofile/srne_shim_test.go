// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/registers"
)

// The tests in srne_*_test.go came with the SRNE profiles from the srne
// driver, which the profiles replaced in v0.7.0. These helpers give them the
// names they used, on top of the profiles.

const (
	ProfileASP     = "asp"
	ProfileASPSH3  = "asp_sh3"
	ProfileHESPSH3 = "hesp_sh3"

	// maxSRNEReadWords is the most registers the SRNE protocol answers in
	// one read.
	maxSRNEReadWords = 32
	unlockTimeout    = 500 * time.Millisecond
)

const (
	SectionBattery          = "Battery"
	SectionPV               = "PV"
	SectionGrid             = "Grid"
	SectionLoad             = "Load"
	SectionInverter         = "Inverter"
	SectionEnergy           = "Energy"
	SectionSourceSwitching  = "Source Switching"
	SectionBatteryCharging  = "Battery Charging"
	SectionBatteryDischarge = "Battery Discharge"
	SectionSchedule         = "Schedule"
	SectionMaintenance      = "Maintenance"
)

// aspCheckedBlocks are the register blocks the live single-phase ASP units
// answered in full; a read that spans an unsupported register is rejected
// whole.
var aspCheckedBlocks = []struct{ start, end uint16 }{
	{0x000B, 0x001C},
	{0x0100, 0x0111},
	{0x0204, 0x023F},
	{0xE000, 0xE03B},
	{0xE200, 0xE21B},
	{0xF02C, 0xF055},
}

// aspChargeVoltageBounds are the setting ranges of the writable charge
// voltages in the ASP manual.
var aspChargeVoltageBounds = map[string][2]float64{
	"boost_charge_voltage": {48, 58.4},
	"float_charge_voltage": {48, 58.4},
	"boost_return_voltage": {44, 54},
}

// srneProfiles lists the SRNE models that can be controlled, without the
// vendor; srne/hesp only reads and has its own tests.
func srneProfiles() []string { return []string{ProfileASP, ProfileASPSH3, ProfileHESPSH3} }

func openSRNE(profile string) (*Driver, error) { return Open("srne/" + profile) }

func mustSRNE(profile string) *Driver {
	drv, err := openSRNE(profile)
	if err != nil {
		panic(err)
	}
	return drv
}

func catalogForProfile(profile string) []registers.Register { return mustSRNE(profile).Catalog() }

func criticalFastIDs(profile string) []string { return mustSRNE(profile).CriticalFastIDs() }

// sectionFor returns the section of a point in the first SRNE profile that
// has it.
func sectionFor(id string) string {
	for _, profile := range srneProfiles() {
		if reg, ok := registers.FindByID(catalogForProfile(profile), id); ok {
			return reg.Section
		}
	}
	return ""
}

func TestSRNEShimProfilesAreTheSRNEFolder(t *testing.T) {
	var listed []string
	for _, name := range Profiles() {
		if vendor, model, ok := strings.Cut(name, "/"); ok && vendor == "srne" {
			listed = append(listed, model)
		}
	}
	want := append(srneProfiles(), "hesp")
	slices.Sort(want)
	if !slices.Equal(listed, want) {
		t.Fatalf("SRNE profiles %v, want %v", listed, want)
	}
}
