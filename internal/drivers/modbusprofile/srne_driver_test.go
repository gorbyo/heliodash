// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/inverterclock"
	"github.com/gorbyo/heliodash/internal/registers"
)

func mustDriver(t *testing.T, profile string) *Driver {
	t.Helper()
	drv, err := openSRNE(profile)
	if err != nil {
		t.Fatalf("New(%q) error = %v", profile, err)
	}
	return drv
}

func mustRegister(t *testing.T, drv *Driver, id string) registers.Register {
	t.Helper()
	reg, ok := registers.FindByID(drv.Catalog(), id)
	if !ok {
		t.Fatalf("register %q not found in profile %s", id, drv.Profile())
	}
	return reg
}

func TestValidateBatteryDischargeThresholds(t *testing.T) {
	t.Parallel()

	drv := mustDriver(t, ProfileASP)
	values := map[string]uint16{
		"battery_discharge_cutoff_soc": 15,
		"battery_low_soc_alarm":        20,
		"battery_discharge_stop":       10,
		"battery_discharge_start":      25,
		"bms_communication_enable":     2,
	}
	current := func(id string) (uint16, error) {
		value, ok := values[id]
		if !ok {
			return 0, fmt.Errorf("unexpected lookup %q", id)
		}
		return value, nil
	}

	cutoffReg := mustRegister(t, drv, "battery_discharge_cutoff_soc")
	alarmReg := mustRegister(t, drv, "battery_low_soc_alarm")
	stopReg := mustRegister(t, drv, "battery_discharge_stop")
	startReg := mustRegister(t, drv, "battery_discharge_start")

	tests := []struct {
		name    string
		reg     registers.Register
		encoded uint16
		wantErr bool
	}{
		{"cut-off too close to low SOC alarm", cutoffReg, 16, true},
		{"low SOC alarm too close to cut-off", alarmReg, 19, true},
		{"low SOC alarm too close to discharge start", alarmReg, 21, true},
		{"stop above start", stopReg, 26, true},
		{"start below stop", startReg, 9, true},
		{"start too close to low SOC alarm", startReg, 24, true},
		{"valid cut-off", cutoffReg, 15, false},
		{"valid low SOC alarm", alarmReg, 20, false},
		{"valid stop", stopReg, 10, false},
		{"valid start", startReg, 25, false},
	}
	for _, tc := range tests {
		err := drv.ValidateWrite(tc.reg, tc.encoded, current)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: ValidateWrite(%d) error = %v, wantErr %t", tc.name, tc.encoded, err, tc.wantErr)
		}
	}
}

func TestValidateWriteIgnoresUnrelatedRegisters(t *testing.T) {
	t.Parallel()

	drv := mustDriver(t, ProfileASP)
	reg := mustRegister(t, drv, "mains_charge_current_limit")
	lookup := func(id string) (uint16, error) {
		return 0, fmt.Errorf("unexpected lookup %q", id)
	}
	if err := drv.ValidateWrite(reg, 30, lookup); err != nil {
		t.Fatalf("ValidateWrite() error = %v", err)
	}
}

type fakeWriter struct {
	writes [][2]uint16
	err    error
}

func (w *fakeWriter) WriteSingleRegister(address, value uint16) ([]byte, error) {
	w.writes = append(w.writes, [2]uint16{address, value})
	return nil, w.err
}

func TestPrepareWriteSendsUnlockAndToleratesAcknowledge(t *testing.T) {
	t.Parallel()

	writer := &fakeWriter{err: fmt.Errorf("modbus: exception '5' (acknowledge)")}
	var timeout time.Duration
	mustDriver(t, ProfileASP).PrepareWrite(writer, func(d time.Duration, step func()) {
		timeout = d
		step()
	})
	if len(writer.writes) != 1 || writer.writes[0] != [2]uint16{0xE203, 0} {
		t.Fatalf("unlock writes = %#v, want one write of 0 to 0xE203", writer.writes)
	}
	if timeout != unlockTimeout {
		t.Fatalf("unlock timeout = %v, want %v", timeout, unlockTimeout)
	}
}

type fakeWordIO struct {
	words map[uint16]uint16
}

func (f *fakeWordIO) ReadHoldingWords(address, count uint16) ([]uint16, error) {
	out := make([]uint16, count)
	for i := range out {
		out[i] = f.words[address+uint16(i)]
	}
	return out, nil
}

func (f *fakeWordIO) WriteHoldingWords(address uint16, values []uint16) error {
	for i, value := range values {
		f.words[address+uint16(i)] = value
	}
	return nil
}

func TestClockRoundTripUsesSRNEAddress(t *testing.T) {
	t.Parallel()

	io := &fakeWordIO{words: map[uint16]uint16{}}
	drv := mustDriver(t, ProfileASPSH3)
	got, err := drv.SetClock(io, inverterclock.DateTime{Year: 2026, Month: 7, Day: 31, Hour: 18, Minute: 42, Second: 7})
	if err != nil {
		t.Fatalf("SetClock() error = %v", err)
	}
	if got.Formatted != "2026-07-31 18:42:07" {
		t.Fatalf("SetClock() read back %q", got.Formatted)
	}
	if io.words[0x020C] != 0x1A07 || io.words[0x020E] != 0x2A07 {
		t.Fatalf("clock words = %#v, want them at 0x020C..0x020E", io.words)
	}
}

// lateClockIO is an inverter that shows its old clock for some reads after it
// took a new one, as an SRNE ASP does.
type lateClockIO struct {
	fakeWordIO
	old   []uint16
	stale int
	err   error
}

func (l *lateClockIO) WriteHoldingWords(address uint16, values []uint16) error {
	_ = l.fakeWordIO.WriteHoldingWords(address, values)
	return l.err
}

func (l *lateClockIO) ReadHoldingWords(address, count uint16) ([]uint16, error) {
	if l.stale > 0 {
		l.stale--
		return l.old, nil
	}
	return l.fakeWordIO.ReadHoldingWords(address, count)
}

func TestSetClockWaitsForTheNewTime(t *testing.T) {
	t.Parallel()

	wanted := inverterclock.DateTime{Year: 2026, Month: 12, Day: 29, Hour: 18, Minute: 6, Second: 11}
	old := []uint16{0x1A0C, 0x1D12, 0x0639} // 18:06:57
	mismatch := &driver.ReadbackError{Address: 0x020C, Offset: 2, Wrote: 0x060B, Read: 0x0639}
	for _, tc := range []struct {
		name  string
		stale int
		err   error
		ok    bool
	}{
		{"shown a read later", 1, mismatch, true},
		{"never taken", 100, mismatch, false},
		{"another error", 0, errors.New("timeout"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			io := &lateClockIO{fakeWordIO: fakeWordIO{words: map[uint16]uint16{}}, old: old, stale: tc.stale, err: tc.err}
			got, err := mustDriver(t, ProfileASP).SetClock(io, wanted)
			if tc.ok {
				if err != nil || got.Formatted != "2026-12-29 18:06:11" {
					t.Fatalf("SetClock() = %q, %v", got.Formatted, err)
				}
			} else if !errors.Is(err, tc.err) {
				t.Fatalf("SetClock() error = %v, want %v", err, tc.err)
			}
		})
	}
}

func TestProfilesAndFeatures(t *testing.T) {
	t.Parallel()

	// Every SRNE model offers storm charge, which the profiles build on
	// timed utility charging, and the clock.
	for _, profile := range srneProfiles() {
		drv, err := OpenDevice("srne/" + profile)
		if err != nil {
			t.Fatal(err)
		}
		if drv.Profile() != "srne/"+profile {
			t.Errorf("%s: Profile() = %q", profile, drv.Profile())
		}
		if _, ok := drv.(driver.GridChargeController); !ok || !driver.HasFeature(drv, driver.FeatureStormCharge) {
			t.Errorf("%s: no storm charge", profile)
		}
		if _, ok := drv.(driver.ClockController); !ok || !driver.HasFeature(drv, driver.FeatureClock) {
			t.Errorf("%s: no clock", profile)
		}
	}

	if _, err := Open("srne/split_phase"); err == nil {
		t.Fatal("Open(srne/split_phase) expected an error")
	}
}

// Charge voltages of the ASP charger unit, raw in 0.4 V steps: recharge
// 54.0 V, float and boost 54.4 V, overvoltage protection 57.2 V.
func TestValidateChargeVoltageOrder(t *testing.T) {
	t.Parallel()

	drv := mustDriver(t, ProfileASP)
	values := map[string]uint16{
		"boost_return_voltage": 135,
		"float_charge_voltage": 136,
		"boost_charge_voltage": 136,
		"charge_overvoltage":   143,

		"charge_limit_voltage":      136,
		"equalizing_charge_voltage": 136,
	}
	current := func(id string) (uint16, error) {
		value, ok := values[id]
		if !ok {
			return 0, fmt.Errorf("unexpected lookup %q", id)
		}
		return value, nil
	}

	boost := mustRegister(t, drv, "boost_charge_voltage")
	float := mustRegister(t, drv, "float_charge_voltage")
	recharge := mustRegister(t, drv, "boost_return_voltage")
	limit := mustRegister(t, drv, "charge_limit_voltage")
	equalizing := mustRegister(t, drv, "equalizing_charge_voltage")
	tests := []struct {
		name    string
		reg     registers.Register
		encoded uint16
		wantErr bool
	}{
		{"boost below float", boost, 135, true},
		{"boost at overvoltage protection", boost, 143, true},
		{"boost raised", boost, 140, false},
		{"boost equal to float", boost, 136, false},
		{"float above boost", float, 137, true},
		{"float at recharge", float, 135, true},
		{"float lowered", float, 136, false},
		{"recharge at float", recharge, 136, true},
		{"recharge lowered", recharge, 130, false},
		{"limit raised", limit, 138, false},
		{"limit at overvoltage protection", limit, 143, true},
		{"equalizing raised", equalizing, 138, false},
		{"equalizing at overvoltage protection", equalizing, 143, true},
	}
	for _, tc := range tests {
		err := drv.ValidateWrite(tc.reg, tc.encoded, current)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: ValidateWrite(%d) error = %v, wantErr %t", tc.name, tc.encoded, err, tc.wantErr)
		}
	}
}

func TestASPChargeVoltagesAreWritable(t *testing.T) {
	t.Parallel()

	for id, bounds := range aspChargeVoltageBounds {
		reg, ok := findInProfile(id, ProfileASP)
		if !ok || !reg.Writable || reg.WriteMin != bounds[0] || reg.WriteMax != bounds[1] || reg.WriteStep != 0.4 {
			t.Errorf("%s: writable %t, bounds [%v, %v] step %v", id, reg.Writable, reg.WriteMin, reg.WriteMax, reg.WriteStep)
		}
		// 52.8 V lies in every range and must not truncate to 52.4 V.
		raw, err := reg.EncodeWrite(52.8)
		if err != nil || raw != 132 {
			t.Errorf("%s: EncodeWrite(52.8) = %d, %v; want 132", id, raw, err)
		}
		// The three-phase profiles keep them read-only.
		if reg, _ := findInProfile(id, ProfileASPSH3); reg.Writable {
			t.Errorf("%s is writable on the ASP SH3 profile", id)
		}
	}
}

// Switch voltages of the ASP main unit, raw in 0.4 V steps: to the utility at
// 48.4 V, to the inverter at 54.0 V.
func TestValidateSwitchVoltageOrder(t *testing.T) {
	t.Parallel()

	drv := mustDriver(t, ProfileASP)
	values := map[string]uint16{"switch_to_utility_voltage": 121, "switch_to_inverter_voltage": 135}
	current := func(id string) (uint16, error) {
		value, ok := values[id]
		if !ok {
			return 0, fmt.Errorf("unexpected lookup %q", id)
		}
		return value, nil
	}
	for _, tc := range []struct {
		id      string
		encoded uint16
		wantErr bool
	}{
		{"switch_to_utility_voltage", 130, false},
		{"switch_to_utility_voltage", 135, true},
		{"switch_to_inverter_voltage", 122, false},
		{"switch_to_inverter_voltage", 121, true},
	} {
		err := drv.ValidateWrite(mustRegister(t, drv, tc.id), tc.encoded, current)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s = %d: error = %v, wantErr %t", tc.id, tc.encoded, err, tc.wantErr)
		}
	}
}

func TestASPBoostAlsoChangesFloatAndEqualizing(t *testing.T) {
	t.Parallel()

	for _, reg := range mustDriver(t, ProfileASP).Catalog() {
		want := ""
		if reg.ID == "boost_charge_voltage" {
			want = "float_charge_voltage equalizing_charge_voltage"
		}
		if got := strings.Join(reg.AlsoChanges, " "); got != want {
			t.Errorf("%s also changes %q, want %q", reg.ID, got, want)
		}
	}
}

func TestCheckAlsoChanges(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		writable bool
		list     []string
		wantErr  bool
	}{
		"another point": {true, []string{"b"}, false},
		"unknown point": {true, []string{"c"}, true},
		"itself":        {true, []string{"a"}, true},
		"read-only":     {false, []string{"b"}, true},
	} {
		err := checkAlsoChanges([]registers.Register{{ID: "a", Writable: tc.writable, AlsoChanges: tc.list}, {ID: "b"}})
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: error = %v, wantErr %t", name, err, tc.wantErr)
		}
	}
}

func TestASPACInputRangeIsWritable(t *testing.T) {
	t.Parallel()

	reg, ok := findInProfile("ac_input_range", ProfileASP)
	if !ok || !reg.Writable || reg.Address != 0xE20B {
		t.Fatalf("ac_input_range: present %t, writable %t, address %#x", ok, reg.Writable, reg.Address)
	}
	for value := range 2 {
		if raw, err := reg.EncodeWrite(float64(value)); err != nil || int(raw) != value {
			t.Errorf("EncodeWrite(%d) = %d, %v", value, raw, err)
		}
	}
	if _, err := reg.EncodeWrite(2); err == nil {
		t.Error("ac_input_range 2 is neither APL nor UPS and must be rejected")
	}
}

func TestASPChargeLimitsAreWritable(t *testing.T) {
	t.Parallel()

	for id, want := range map[string][3]float64{
		"charge_limit_voltage":      {48, 58.4, 0.4},
		"equalizing_charge_voltage": {48, 58, 0.4},
		"boost_charging_time":       {10, 900, 5},
	} {
		reg, ok := findInProfile(id, ProfileASP)
		if !ok || !reg.Writable || reg.WriteMin != want[0] || reg.WriteMax != want[1] || reg.WriteStep != want[2] {
			t.Errorf("%s: writable %t, bounds [%v, %v] step %v; want %v", id, reg.Writable, reg.WriteMin, reg.WriteMax, reg.WriteStep, want)
		}
		if reg.Section != SectionBatteryCharging {
			t.Errorf("%s section = %q", id, reg.Section)
		}
		if reg, _ := findInProfile(id, ProfileASPSH3); reg.Writable {
			t.Errorf("%s is writable on the ASP SH3 profile", id)
		}
	}
	boostTime, _ := findInProfile("boost_charging_time", ProfileASP)
	if raw, err := boostTime.EncodeWrite(60); err != nil || raw != 60 {
		t.Errorf("EncodeWrite(60) = %d, %v; want 60", raw, err)
	}
	if _, err := boostTime.EncodeWrite(5); err == nil {
		t.Error("boost_charging_time 5 min is below the protocol range and must be rejected")
	}
}

// Discharge voltages of the ASP main unit, raw in 0.4 V steps: limit
// 46.0 V, over-discharge 47.2 V, under-voltage alarm 48.4 V, recovery
// 52.4 V.
func TestValidateDischargeVoltageOrder(t *testing.T) {
	t.Parallel()

	drv := mustDriver(t, ProfileASP)
	values := map[string]uint16{
		"discharge_limit_voltage":    115,
		"over_discharge_voltage":     118,
		"battery_undervoltage_alarm": 121,
		"battery_recovery_voltage":   131,
	}
	current := func(id string) (uint16, error) {
		value, ok := values[id]
		if !ok {
			return 0, fmt.Errorf("unexpected lookup %q", id)
		}
		return value, nil
	}

	limit := mustRegister(t, drv, "discharge_limit_voltage")
	over := mustRegister(t, drv, "over_discharge_voltage")
	alarm := mustRegister(t, drv, "battery_undervoltage_alarm")
	recovery := mustRegister(t, drv, "battery_recovery_voltage")
	tests := []struct {
		name    string
		reg     registers.Register
		encoded uint16
		wantErr bool
	}{
		{"limit at over-discharge", limit, 118, true},
		{"limit lowered", limit, 110, false},
		{"over-discharge at limit", over, 115, true},
		{"over-discharge at alarm", over, 121, true},
		{"over-discharge raised", over, 120, false},
		{"alarm at over-discharge", alarm, 118, true},
		{"alarm at recovery", alarm, 131, true},
		{"alarm raised", alarm, 125, false},
		{"recovery at alarm", recovery, 121, true},
		{"recovery lowered", recovery, 126, false},
	}
	for _, tc := range tests {
		err := drv.ValidateWrite(tc.reg, tc.encoded, current)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: ValidateWrite(%d) error = %v, wantErr %t", tc.name, tc.encoded, err, tc.wantErr)
		}
	}
}

func TestASPDischargeSettingsAreWritable(t *testing.T) {
	t.Parallel()

	for id, want := range map[string][3]float64{
		"battery_recovery_voltage":   {44, 54.4, 0.4},
		"battery_undervoltage_alarm": {40, 52, 0.4},
		"over_discharge_voltage":     {40, 48, 0.4},
		"discharge_limit_voltage":    {40, 52, 0.4},
		"over_discharge_delay":       {5, 50, 5},
	} {
		reg, ok := findInProfile(id, ProfileASP)
		if !ok || !reg.Writable || reg.WriteMin != want[0] || reg.WriteMax != want[1] || reg.WriteStep != want[2] {
			t.Errorf("%s: writable %t, bounds [%v, %v] step %v; want %v", id, reg.Writable, reg.WriteMin, reg.WriteMax, reg.WriteStep, want)
		}
		if reg.Section != SectionBatteryDischarge {
			t.Errorf("%s section = %q", id, reg.Section)
		}
	}
	delay, _ := findInProfile("over_discharge_delay", ProfileASP)
	if _, err := delay.EncodeWrite(32); err == nil {
		t.Error("over_discharge_delay 32 s is off the 5 s step and must be rejected")
	}
}

func TestASPTimedChargeAndDischargeAreWritable(t *testing.T) {
	t.Parallel()

	ids := []string{
		"timed_charge_slot_1_start", "timed_charge_slot_1_end",
		"timed_charge_slot_2_start", "timed_charge_slot_2_end",
		"timed_charge_slot_3_start", "timed_charge_slot_3_end",
		"timed_discharge_slot_1_start", "timed_discharge_slot_1_end",
		"timed_discharge_slot_2_start", "timed_discharge_slot_2_end",
		"timed_discharge_slot_3_start", "timed_discharge_slot_3_end",
	}
	for _, id := range ids {
		reg, ok := findInProfile(id, ProfileASP)
		if !ok || !reg.Writable || reg.Type != registers.TypePackedTime || reg.Section != SectionSchedule {
			t.Errorf("%s: found %t, writable %t, type %s, section %q", id, ok, reg.Writable, reg.Type, reg.Section)
			continue
		}
		if err := reg.Validate(); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	start, _ := findInProfile("timed_discharge_slot_1_start", ProfileASP)
	if raw, err := start.EncodeWrite("17:30"); err != nil || raw != 17*256+30 {
		t.Errorf("timed_discharge_slot_1_start 17:30 = %d, %v", raw, err)
	}

	for id, address := range map[string]uint16{"timed_utility_charging": 0xE02C, "timed_discharging": 0xE033} {
		reg, ok := findInProfile(id, ProfileASP)
		if !ok || !reg.Writable || reg.Address != address || reg.Section != SectionSchedule {
			t.Errorf("%s: found %t, writable %t, address 0x%04X, section %q", id, ok, reg.Writable, reg.Address, reg.Section)
			continue
		}
		for label, want := range map[string]uint16{"Enabled": 1, "Disabled": 0} {
			if raw, err := reg.EncodeWrite(label); err != nil || raw != want {
				t.Errorf("%s %s = %d, %v", id, label, raw, err)
			}
		}
	}

	// Other profiles keep the schedule read-only.
	if reg, ok := findInProfile("timed_utility_charging", ProfileASPSH3); ok && reg.Writable {
		t.Error("timed_utility_charging is writable outside the asp profile")
	}
}

func TestStormChargeManagesTheTimedChargeSchedule(t *testing.T) {
	t.Parallel()

	managed := map[string]bool{}
	for _, profile := range srneProfiles() {
		drv, err := OpenDevice("srne/" + profile)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range drv.(driver.GridChargeController).GridChargeManagedPoints() {
			managed[id] = true
		}
	}
	for _, id := range []string{"timed_charge_slot_1_start", "timed_charge_slot_3_end", "timed_utility_charging"} {
		if !managed[id] {
			t.Errorf("%s is not a storm-charge managed point", id)
		}
	}
	// Storm charge turns timed discharging off for the session, but leaves
	// its windows alone.
	if !managed["timed_discharging"] {
		t.Error("timed_discharging is not a storm-charge managed point")
	}
	if managed["timed_discharge_slot_1_start"] {
		t.Error("storm charge does not touch the discharge windows")
	}
}
