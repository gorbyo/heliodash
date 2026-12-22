// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestASPReadsTheACPhaseFromPhaseC(t *testing.T) {
	t.Parallel()

	for id, want := range map[string]uint16{
		"grid_voltage":        0x022B,
		"grid_current":        0x0239,
		"grid_power":          0x023C,
		"grid_frequency":      0x0215,
		"inverter_voltage":    0x022D,
		"inverter_frequency":  0x0218,
		"load_current":        0x0231,
		"load_power":          0x0233,
		"load_apparent_power": 0x0235,
	} {
		reg, ok := findInProfile(id, ProfileASP)
		if !ok {
			t.Fatalf("%s missing from the ASP profile", id)
		}
		if reg.Address != want || reg.Synthetic {
			t.Errorf("%s at 0x%04X (synthetic %t), want measured at 0x%04X", id, reg.Address, reg.Synthetic, want)
		}
	}
}

func TestASPCriticalFastPlanReadsPhaseCLoad(t *testing.T) {
	t.Parallel()

	ranges := driver.ReadPlan(mustDriver(t, ProfileASP), registers.GroupFast)
	want := []struct{ start, count uint16 }{
		{0x0100, 18}, {0x022B, 15}, {0xE20A, 1},
	}
	if len(ranges) != len(want) {
		t.Fatalf("critical fast plan has %d ranges, want %d: %+v", len(ranges), len(want), ranges)
	}
	for i, w := range want {
		if ranges[i].Start != w.start || ranges[i].Count != w.count {
			t.Errorf("range %d = 0x%04X/%d, want 0x%04X/%d", i, ranges[i].Start, ranges[i].Count, w.start, w.count)
		}
	}
}

// ASP firmware does not answer reads that include 0x0240-0x0242, so no
// read may reach them.
func TestASPReadPlanAvoidsUnsupportedRegisters(t *testing.T) {
	t.Parallel()

	drv := mustDriver(t, ProfileASP)
	for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
		for _, r := range driver.ReadPlan(drv, group) {
			end := uint32(r.Start) + uint32(r.Count)
			if uint32(r.Start) < 0x0243 && end > 0x0240 {
				t.Errorf("%s read 0x%04X/%d reaches 0x0240-0x0242", group, r.Start, r.Count)
			}
		}
	}
}

func TestASPDecodesMachineStateAndBatteryVoltages(t *testing.T) {
	t.Parallel()

	now := time.Unix(0, 0)
	state, _ := findInProfile("machine_state", ProfileASP)
	for raw, want := range map[uint16]string{2: "AC Power Operation", 3: "Inverter Operation"} {
		value, err := state.Decode([]uint16{raw}, now)
		if err != nil || value.Rendered != want {
			t.Errorf("machine_state %d = %q, %v; want %q", raw, value.Rendered, err, want)
		}
	}

	// 13.8 V per 12 V block, read from a live ASP with a 16-cell LFP battery.
	boost, _ := findInProfile("boost_charge_voltage", ProfileASP)
	value, err := boost.Decode([]uint16{138}, now)
	if err != nil || value.Rendered != "55.2" {
		t.Fatalf("boost_charge_voltage = %q, %v; want 55.2", value.Rendered, err)
	}
}

func TestASPProfileNames(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"srne/asp", " SRNE/ASP ", "srne/asp.yaml"} {
		if drv, err := Open(name); err != nil || drv.Profile() != "srne/asp" {
			t.Errorf("Open(%q) = %v", name, err)
		}
	}
	// The names of srne-inverter-to-mqtt, and the driver's names without a
	// vendor, are not read.
	for _, name := range []string{"asp", "single_phase", "three_phase", "spi_h3p", "1p", "asf", "srne/asp-sh3", "srne/spi_h3p"} {
		if _, err := Open(name); err == nil {
			t.Errorf("Open(%q) succeeded, want an error", name)
		}
	}
	features := mustDriver(t, ProfileASP).Features()
	if len(features) != 2 || features[0] != "clock" || features[1] != "storm_charge" {
		t.Fatalf("ASP features = %v, want clock and storm_charge", features)
	}
}

// Every polled point is read in some cycle: fast points outside the
// critical list go to the slow cycle.
func TestEveryPolledPointIsRead(t *testing.T) {
	t.Parallel()

	for _, profile := range srneProfiles() {
		drv := mustDriver(t, profile)
		read := map[string]bool{}
		for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
			for _, r := range driver.ReadPlan(drv, group) {
				for _, reg := range r.Registers {
					read[reg.ID] = true
				}
			}
		}
		for _, reg := range drv.Catalog() {
			if !reg.Synthetic && !reg.WriteOnly && !read[reg.ID] {
				t.Errorf("%s: %s is never read", profile, reg.ID)
			}
		}
	}
}

// Every ASP read must stay inside a block the live units answered in full,
// and within the protocol's 32 registers.
func TestASPReadPlanStaysInsideCheckedBlocks(t *testing.T) {
	t.Parallel()

	drv := mustDriver(t, ProfileASP)
	for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
		for _, r := range driver.ReadPlan(drv, group) {
			end := uint32(r.Start) + uint32(r.Count) - 1
			inside := false
			for _, block := range aspCheckedBlocks {
				if r.Start >= block.start && end <= uint32(block.end) {
					inside = true
					break
				}
			}
			if !inside {
				t.Errorf("%s read 0x%04X/%d leaves the checked blocks", group, r.Start, r.Count)
			}
		}
	}
}

func TestReadsStayWithinProtocolLimit(t *testing.T) {
	t.Parallel()

	for _, profile := range srneProfiles() {
		drv := mustDriver(t, profile)
		for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
			for _, r := range driver.ReadPlan(drv, group) {
				if r.Count > maxSRNEReadWords {
					t.Errorf("%s %s read 0x%04X/%d exceeds %d registers", profile, group, r.Start, r.Count, maxSRNEReadWords)
				}
			}
		}
		if gap := drv.MaxReadGap(); profile != ProfileASP && gap != 0 {
			t.Errorf("%s read gap = %d, want 0: only ASP reads were checked on hardware", profile, gap)
		}
	}
}

func TestEverySRNEPointHasASection(t *testing.T) {
	t.Parallel()

	for _, profile := range srneProfiles() {
		for _, reg := range catalogForProfile(profile) {
			if reg.Section == "" {
				t.Errorf("%s: %s has no section", profile, reg.ID)
			}
		}
	}
	for id, want := range map[string]string{
		"battery_soc":                 SectionBattery,
		"pv2_power":                   SectionPV,
		"grid_power_phase_c":          SectionGrid,
		"load_ratio":                  SectionLoad,
		"fault_code_3":                SectionInverter,
		"total_battery_charge_energy": SectionEnergy,
		"switch_to_utility_voltage":   SectionSourceSwitching,
		"pv_charge_current_setup":     SectionBatteryCharging,
		"over_discharge_voltage":      SectionBatteryDischarge,
		"timed_discharge_slot_1_end":  SectionSchedule,
		"reset_machine":               SectionMaintenance,
	} {
		if got := sectionFor(id); got != want {
			t.Errorf("sectionFor(%q) = %q, want %q", id, got, want)
		}
	}
}

// Values read from the live ASP units on 2026-12-14.
func TestASPDecodesTheAddedPoints(t *testing.T) {
	t.Parallel()

	now := time.Unix(0, 0)
	for _, tc := range []struct {
		id    string
		words []uint16
		want  string
	}{
		{"software_version", []uint16{818}, "8.18"},
		{"switch_to_utility_voltage", []uint16{121}, "48.4"},
		{"switch_to_inverter_voltage", []uint16{135}, "54.0"},
		{"over_discharge_voltage", []uint16{118}, "47.2"},
		{"output_voltage", []uint16{2300}, "230"},
		{"output_frequency", []uint16{5000}, "50"},
		{"load_ratio", []uint16{9}, "9"},
		{"total_battery_charge_energy", []uint16{0x8CF5, 0}, "3608.5"},
		{"total_battery_grid_charge_energy", []uint16{0x3C33, 0}, "1541.1"},
		{"output_source_priority", []uint16{3}, "Solar, Utility, Battery"},
		{"parallel_mode", []uint16{0}, "Single"},
		{"maximum_discharge_current", []uint16{1000}, "100.0"},
	} {
		reg, ok := findInProfile(tc.id, ProfileASP)
		if !ok {
			t.Errorf("%s missing from the ASP profile", tc.id)
			continue
		}
		value, err := reg.Decode(tc.words, now)
		if err != nil || value.Rendered != tc.want {
			t.Errorf("%s = %q, %v; want %q", tc.id, value.Rendered, err, tc.want)
		}
	}
}

func TestASPKeepsProtectionAndOutputSettingsReadOnly(t *testing.T) {
	t.Parallel()

	reg, _ := findInProfile("switch_to_utility_voltage", ProfileASP)
	// 54.8 V must not truncate to 54.4 V, as int(54.8/0.4) would.
	reg.WriteMax = 60
	if raw, err := reg.EncodeWrite(54.8); err != nil || raw != 137 {
		t.Fatalf("EncodeWrite(54.8) = %d, %v; want 137", raw, err)
	}
	reg, _ = findInProfile("switch_to_utility_voltage", ProfileASP)
	if _, err := reg.EncodeWrite(52.4); err == nil {
		t.Fatal("52.4 V is above the menu range of 40-52 V and must be rejected")
	}
	if _, err := reg.EncodeWrite(48.5); err == nil {
		t.Fatal("48.5 V is off the 0.4 V step and must be rejected")
	}

	for _, id := range []string{
		"charge_overvoltage", "maximum_discharge_current", "battery_type",
		"output_voltage", "output_frequency",
	} {
		if reg, ok := findInProfile(id, ProfileASP); !ok || reg.Writable {
			t.Errorf("%s: present %t, writable %t; want present and read-only", id, ok, reg.Writable)
		}
	}
}

// The ASP reads battery energy from the inverter's own kWh counters, so the
// estimates from the amp-hour counters and the single PV input are gone.
func TestASPReplacesTheEstimatesAndSinglePVInput(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"battery_charge_energy_total_estimate", "battery_discharge_energy_total_estimate", "pv_voltage", "pv_current"} {
		if _, ok := findInProfile(id, ProfileASP); ok {
			t.Errorf("%s is still in the ASP profile", id)
		}
	}
	charge, _ := findInProfile("total_battery_charge_energy", ProfileASP)
	if charge.Canonical != metrics.BatteryChargeEnergy {
		t.Fatalf("total_battery_charge_energy canonical = %q", charge.Canonical)
	}
}

// The ASP has two MPPT inputs; pv_power must add both, not report PV1 alone.
func TestASPReadsBothMPPTInputs(t *testing.T) {
	t.Parallel()

	for id, want := range map[string]uint16{
		"pv1_voltage": 0x0107, "pv1_current": 0x0108, "pv1_power": 0x0109,
		"pv2_voltage": 0x010F, "pv2_current": 0x0110, "pv2_power": 0x0111,
	} {
		reg, ok := findInProfile(id, ProfileASP)
		if !ok || reg.Address != want || reg.Synthetic || reg.Group != registers.GroupFast {
			t.Errorf("%s: present %t at 0x%04X (synthetic %t, group %s), want measured fast at 0x%04X",
				id, ok, reg.Address, reg.Synthetic, reg.Group, want)
		}
	}
	if reg, ok := findInProfile("pv_power", ProfileASP); !ok || !reg.Synthetic || reg.Canonical != metrics.PVPower {
		t.Fatalf("pv_power: present %t, synthetic %t, canonical %q; want the synthetic PV sum", ok, reg.Synthetic, reg.Canonical)
	}

	store := newStore(t, ProfileASP)
	now := time.Unix(1711929600, 0).UTC()
	store.UpsertTelemetry([]registers.DecodedValue{
		{ID: "pv1_power", Address: 0x0109, Group: registers.GroupFast, Component: "sensor", Unit: "W", Value: int64(1450), Rendered: "1450", UpdatedAt: now},
		{ID: "pv2_power", Address: 0x0111, Group: registers.GroupFast, Component: "sensor", Unit: "W", Value: int64(980), Rendered: "980", UpdatedAt: now},
	})
	for _, value := range store.Snapshot().Telemetry {
		if value.ID == "pv_power" {
			assertPowerValue(t, value, 2430)
			return
		}
	}
	t.Fatal("pv_power missing from the ASP snapshot")
}

// The ASP SH3 (sold also as SPI H3P) shares the ASP's 48 V battery voltage
// settings and SUB priority, but not the single-phase additions, which are
// unchecked on three-phase hardware.
func TestASPSH3SharesTheASPFamily(t *testing.T) {
	t.Parallel()

	now := time.Unix(0, 0)
	for _, id := range []string{"boost_charge_voltage", "float_charge_voltage", "boost_return_voltage"} {
		reg, ok := findInProfile(id, ProfileASPSH3)
		if !ok {
			t.Fatalf("%s is missing", id)
		}
		value, err := reg.Decode([]uint16{138}, now)
		if err != nil || value.Rendered != "55.2" {
			t.Errorf("%s = %q, %v; want 55.2", id, value.Rendered, err)
		}
		if reg.Writable {
			t.Errorf("%s is writable on the ASP SH3", id)
		}
	}

	priority, _ := findInProfile("output_source_priority", ProfileASPSH3)
	if priority.Enum[3] != "Solar, Utility, Battery" || priority.WriteMax != 3 {
		t.Errorf("output_source_priority = %v, max %v; want SUB as 3", priority.Enum, priority.WriteMax)
	}

	for _, id := range []string{"software_version", "fault_code_3", "total_battery_charge_energy", "timed_discharge_slot_1_start"} {
		if _, ok := findInProfile(id, ProfileASP); !ok {
			t.Fatalf("%s is missing from the ASP; the test needs a new single-phase point", id)
		}
		if _, ok := findInProfile(id, ProfileASPSH3); ok {
			t.Errorf("%s is on the ASP SH3 before a three-phase unit is checked", id)
		}
	}
}
