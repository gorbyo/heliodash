// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"flag"
	"fmt"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

type telemetry map[string]registers.DecodedValue

func (t telemetry) Value(id string) (registers.DecodedValue, bool) {
	value, ok := t[id]
	return value, ok
}

type recordingIO struct {
	words map[uint16]uint16
	log   []string
	fail  string
}

func (r *recordingIO) ReadHoldingWords(address, count uint16) ([]uint16, error) {
	out := make([]uint16, count)
	for i := range out {
		out[i] = r.words[address+uint16(i)]
	}
	return out, nil
}

func (r *recordingIO) WriteHoldingWords(address uint16, values []uint16) error {
	r.log = append(r.log, fmt.Sprintf("words 0x%04X %v", address, values))
	if r.fail == "words" {
		return fmt.Errorf("refused")
	}
	return nil
}

func (r *recordingIO) WriteRegister(id string, value any) error {
	r.log = append(r.log, fmt.Sprintf("point %s %v", id, value))
	if r.fail == id {
		return fmt.Errorf("refused")
	}
	return nil
}

func (r *recordingIO) Pause(d time.Duration) {
	r.log = append(r.log, fmt.Sprintf("pause %s", d))
}

func newRecordingIO() *recordingIO {
	return &recordingIO{words: map[uint16]uint16{
		0xE026: 0x0100, 0xE027: 0x0600, 0xE028: 0x0001, 0xE029: 0x0002, 0xE02A: 0x0003, 0xE02B: 0x0004, 0xE02C: 0,
		0xE215: 2, // BMS communication: CAN BMS
		0xE20F: 3, // charger source priority: PV Only
		0xE204: 2, // output source priority: Solar, Battery, Utility
	}}
}

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// TestSRNEGridChargeGolden runs every step of storm charge on each SRNE
// profile: the grid check at and past its limits, faults, the BMS current
// limit, capture, apply and restore with failing writes and with recovery
// states as read back from YAML. The results are compared with
// testdata/grid_charge_<model>.golden, which was written while the srne
// driver still existed and gave the same results, except the grid check on
// srne/asp: the driver read three phases the model does not have, the
// profile reads its one phase, grid_voltage. Run with -update to rewrite
// the files after a deliberate change.
func TestSRNEGridChargeGolden(t *testing.T) {
	for _, name := range srneProfiles() {
		t.Run(name, func(t *testing.T) {
			profile, err := openSRNE(name)
			if err != nil {
				t.Fatal(err)
			}
			controller, ok := profile.Device().(driver.GridChargeController)
			if !ok {
				t.Fatalf("srne/%s cannot charge from the grid", name)
			}
			for _, id := range controller.GridChargeRequiredPoints() {
				if _, ok := registers.FindByID(profile.Catalog(), id); !ok {
					t.Errorf("required point %s is not in the profile", id)
				}
			}
			got := gridChargeTranscript(t, controller, profile.Catalog())
			path := filepath.Join("testdata", "grid_charge_"+name+".golden")
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("storm charge differs from %s; run with -update after a deliberate change\n%s", path, lineDiff(string(want), got))
			}
		})
	}
}

// lineDiff lists the lines only one of want and got has.
func lineDiff(want, got string) string {
	var out strings.Builder
	wantLines, gotLines := strings.Split(want, "\n"), strings.Split(got, "\n")
	for _, line := range wantLines {
		if !slices.Contains(gotLines, line) {
			fmt.Fprintf(&out, "- %s\n", line)
		}
	}
	for _, line := range gotLines {
		if !slices.Contains(wantLines, line) {
			fmt.Fprintf(&out, "+ %s\n", line)
		}
	}
	return out.String()
}

// gridChargeTranscript describes, one line each, what controller does in
// every case.
func gridChargeTranscript(t *testing.T, controller driver.GridChargeController, catalog []registers.Register) string {
	t.Helper()
	var lines []string
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	add("managed %v", controller.GridChargeManagedPoints())
	add("required %v", controller.GridChargeRequiredPoints())

	at := time.Unix(1000, 0)
	normal := map[string]float64{
		"battery_charge_cutoff_soc": 100, "mains_charge_current_limit": 30, "maximum_charge_current": 80,
		"grid_voltage": 230, "grid_voltage_phase_a": 230, "grid_voltage_phase_b": 231, "grid_voltage_phase_c": 229, "grid_frequency": 50,
		"fault_code_1": 0, "fault_code_2": 0, "charger_source_priority": 3, "timed_discharging": 0,
		"bms_communication_enable": 2, "boost_charge_voltage": 56.4,
		"timed_utility_charging": 0, "output_source_priority": 2,
	}
	variant := func(changes map[string]float64, drop ...string) telemetry {
		values := maps.Clone(normal)
		maps.Copy(values, changes)
		for _, k := range drop {
			delete(values, k)
		}
		out := telemetry{}
		for id, value := range values {
			if decoded, ok := decodeAs(t, catalog, id, value, at); ok {
				out[id] = decoded
			}
		}
		return out
	}
	cases := map[string]telemetry{
		"normal":        variant(nil),
		"no frequency":  variant(nil, "grid_frequency"),
		"no limit":      variant(nil, "maximum_charge_current"),
		"fault 1":       variant(map[string]float64{"fault_code_1": 3}),
		"fault 2":       variant(map[string]float64{"fault_code_2": 7}),
		"no target":     variant(nil, "battery_charge_cutoff_soc"),
		"no current":    variant(nil, "mains_charge_current_limit"),
		"no priority":   variant(nil, "charger_source_priority"),
		"grid at 44 Hz": variant(map[string]float64{"grid_frequency": 44}),
	}
	for _, hz := range []float64{45, 65, 65.5} {
		cases[fmt.Sprintf("grid at %v Hz", hz)] = variant(map[string]float64{"grid_frequency": hz})
	}
	for _, id := range []string{"grid_voltage", "grid_voltage_phase_a", "grid_voltage_phase_b", "grid_voltage_phase_c"} {
		cases["no "+id] = variant(nil, id)
		for _, volts := range []float64{160, 168, 170, 280, 281, 285} {
			cases[fmt.Sprintf("%s at %v V", id, volts)] = variant(map[string]float64{id: volts})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		tel := cases[name]
		limit, limited := controller.GridChargeCurrentLimit(tel)
		fault, faulted := controller.ActiveFault(tel)
		state, err := controller.CaptureGridCharge(newRecordingIO(), tel)
		add("%s: grid %v; limit %v %t; fault %q %t; capture %v %v", name, controller.CheckGridAvailable(tel), limit, limited, fault, faulted, state, err)
	}

	if target, ok := controller.(driver.GridChargeVoltageTarget); ok {
		for _, c := range []struct {
			name string
			bms  float64
			drop []string
		}{
			{"CAN BMS", 2, nil},
			{"RS485 BMS", 1, nil},
			{"without BMS", 0, nil},
			{"without BMS, no boost voltage", 0, []string{"boost_charge_voltage"}},
		} {
			goal, ok := target.GridChargeVoltageGoal(variant(map[string]float64{"bms_communication_enable": c.bms}, c.drop...))
			add("voltage goal %s: %+v %t", c.name, goal, ok)
		}
	}
	for _, fail := range []string{"", "battery_charge_cutoff_soc", "mains_charge_current_limit", "charger_source_priority", "words"} {
		io := newRecordingIO()
		io.fail = fail
		err := controller.ApplyGridCharge(io, driver.GridChargeTarget{TargetSOC: 95, MaxCurrentA: 40})
		add("apply failing %q: %v; writes %v", fail, err, io.log)
	}
	// Without BMS communication the target SOC is left alone; a priority
	// that lets the grid charge is left alone too.
	for name, words := range sortedCases(map[string]map[uint16]uint16{
		"without BMS":          {0xE215: 0},
		"with RS485 BMS":       {0xE215: 1},
		"already Hybrid":       {0xE20F: 2},
		"in PV Priority":       {0xE20F: 0},
		"timed discharging on": {0xE033: 1},
		"timed charging on":    {0xE02C: 1},
		"output Utility":       {0xE204: 1},
		"output SUB":           {0xE204: 3},
	}) {
		io := newRecordingIO()
		maps.Copy(io.words, words)
		err := controller.ApplyGridCharge(io, driver.GridChargeTarget{TargetSOC: 95, MaxCurrentA: 40})
		add("apply %s: %v; writes %v", name, err, io.log)
	}

	captured, err := controller.CaptureGridCharge(newRecordingIO(), variant(nil))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := yaml.Marshal(captured)
	var roundTrip driver.GridChargeState
	if err := yaml.Unmarshal(data, &roundTrip); err != nil {
		t.Fatal(err)
	}
	states := map[string]driver.GridChargeState{
		"captured":   captured,
		"round trip": roundTrip,
		"active": {"battery_charge_cutoff_soc": 90, "mains_charge_current_a": 20.0,
			"timed_charge_schedule": []uint16{1, 2, 3, 4, 5, 6, 1}},
		"missing":        {"timed_charge_schedule": []any{1, 2, 3, 4, 5, 6, 0}},
		"bad schedule":   {"battery_charge_cutoff_soc": 90.5, "mains_charge_current_a": "x", "timed_charge_schedule": []any{1, -2}},
		"short schedule": {"battery_charge_cutoff_soc": 90, "mains_charge_current_a": 20, "timed_charge_schedule": []uint16{1, 2}},
	}
	for _, name := range slices.Sorted(maps.Keys(states)) {
		for _, fail := range []string{"", "words", "mains_charge_current_limit"} {
			io := newRecordingIO()
			io.words[0xE20F] = 2 // the session set Hybrid
			io.words[0xE204] = 3 // and the output to Solar, Utility, Battery
			io.fail = fail
			err := controller.RestoreGridCharge(io, states[name])
			add("restore %s failing %q: %v; writes %v", name, fail, err, io.log)
		}
	}
	for name, words := range sortedCases(map[string]map[uint16]uint16{
		"without BMS":               {0xE215: 0, 0xE20F: 2},
		"priority unchanged":        {0xE20F: 3},
		"timed discharging changed": {0xE20F: 2, 0xE033: 1},
	}) {
		io := newRecordingIO()
		maps.Copy(io.words, words)
		err := controller.RestoreGridCharge(io, captured)
		add("restore %s: %v; writes %v", name, err, io.log)
	}
	return strings.Join(lines, "\n") + "\n"
}

// sortedCases yields the cases by name, for a stable transcript.
func sortedCases[V any](cases map[string]V) iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		for _, name := range slices.Sorted(maps.Keys(cases)) {
			if !yield(name, cases[name]) {
				return
			}
		}
	}
}

// TestGridChargeOnlyWithTheBlock checks that only a profile with grid_charge
// implements the controller, whose presence tells the core that a device can
// charge from the grid.
func TestGridChargeOnlyWithTheBlock(t *testing.T) {
	for name, want := range map[string]bool{"srne/asp": true, "srne/asp_sh3": true, "srne/hesp_sh3": true, "rfn/bms": false, "eastron/sdm120": false} {
		drv, err := OpenDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		_, ok := drv.(driver.GridChargeController)
		if ok != want || driver.HasFeature(drv, driver.FeatureStormCharge) != want {
			t.Errorf("%s: grid charge %t, storm_charge feature %t; want %t", name, ok, driver.HasFeature(drv, driver.FeatureStormCharge), want)
		}
	}
}

func TestParseRejectsBadGridCharge(t *testing.T) {
	const head = "schema: 2\nmanufacturer: Acme\nmodel: X\npoints:\n  - {id: soc, address: 1, writable: true, max: 100}\n  - {id: amps, address: 2, writable: true, max: 100}\n  - {id: volts, address: 3}\n  - {id: slot, address: 0x10, writable: true, max: 100}\n  - {id: ro, address: 4}\n  - {id: boost, address: 5, unit: V, writable: true, max: 60}\n"
	cases := map[string]string{
		"read-only target":  head + "grid_charge: {target_soc: ro, current: amps}\n",
		"missing current":   head + "grid_charge: {target_soc: soc, current: nothing}\n",
		"words values":      head + "grid_charge: {target_soc: soc, current: amps, schedule: {address: 0x10, words: 2, values: [1]}}\n",
		"point outside":     head + "grid_charge: {target_soc: soc, current: amps, schedule: {address: 0x10, words: 1, values: [1], points: [volts]}}\n",
		"range":             head + "grid_charge: {target_soc: soc, current: amps, grid_check: {voltage: {point: volts, min: 280, max: 170}}}\n",
		"no range points":   head + "grid_charge: {target_soc: soc, current: amps, grid_check: {voltage: {min: 170, max: 280}}}\n",
		"missing fault":     head + "grid_charge: {target_soc: soc, current: amps, faults: [nothing]}\n",
		"unknown key":       head + "grid_charge: {target_soc: soc, current: amps, enable: true}\n",
		"target needs":      head + "grid_charge: {target_soc: soc, current: amps, target_soc_requires: {point: volts}}\n",
		"target needs both": head + "grid_charge: {target_soc: soc, current: amps, target_soc_requires: {point: volts, in: [1], not: [0]}}\n",
		"setting read-only": head + "grid_charge: {target_soc: soc, current: amps, settings: [{point: ro, value: 1, when: [0]}]}\n",
		"setting no when":   head + "grid_charge: {target_soc: soc, current: amps, settings: [{point: slot, value: 1}]}\n",
		"setting range":     head + "grid_charge: {target_soc: soc, current: amps, settings: [{point: slot, value: 500, when: [0]}]}\n",
		"setting pause":     head + "grid_charge: {target_soc: soc, current: amps, settings: [{point: slot, value: 1, when: [0], pause_ms: 20000}]}\n",
		"voltage no unit":   head + "grid_charge: {target_soc: soc, current: amps, voltage_target: {when: {point: ro, in: [0]}, reach: volts, hold_minutes: 5}}\n",
		"voltage no reach":  head + "grid_charge: {target_soc: soc, current: amps, voltage_target: {when: {point: ro, in: [0]}, reach: nothing, hold_minutes: 5}}\n",
		"voltage no when":   head + "grid_charge: {target_soc: soc, current: amps, voltage_target: {reach: boost, hold_minutes: 5}}\n",
		"voltage no hold":   head + "grid_charge: {target_soc: soc, current: amps, voltage_target: {when: {point: ro, in: [0]}, reach: boost}}\n",
		"voltage long hold": head + "grid_charge: {target_soc: soc, current: amps, voltage_target: {when: {point: ro, in: [0]}, reach: boost, hold_minutes: 500}}\n",
		"voltage margin":    head + "grid_charge: {target_soc: soc, current: amps, voltage_target: {when: {point: ro, in: [0]}, reach: boost, margin: -1, hold_minutes: 5}}\n",
	}
	for name, text := range cases {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: Parse() accepted\n%s", name, text)
		}
	}
	ok := head + "grid_charge: {target_soc: soc, current: amps, voltage_target: {when: {point: ro, in: [0]}, reach: boost, margin: 0.2, hold_minutes: 5}}\n"
	if _, err := Parse([]byte(ok)); err != nil {
		t.Errorf("valid voltage_target refused: %v", err)
	}
}

// TestBuiltinProfilesRoundTrip checks that every built-in profile, with its
// bases merged in, comes back the same after Marshal and Parse, as
// "heliodash profile export" relies on.
func TestBuiltinProfilesRoundTrip(t *testing.T) {
	for _, name := range builtinNames() {
		original, err := Resolve(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		original.Abstract = false
		data, skipped, err := Marshal(*original)
		if err != nil {
			t.Fatalf("%s: Marshal() error = %v", name, err)
		}
		parsed, err := parse(data, vendorOf(name), readProfile)
		if err != nil {
			t.Fatalf("%s: the exported profile does not parse: %v\n%s", name, err, data)
		}
		want := map[string]registers.Register{}
		for _, reg := range original.Catalog {
			if !slices.Contains(skipped, reg.ID) {
				want[reg.ID] = reg
			}
		}
		got := map[string]registers.Register{}
		for _, reg := range parsed.Catalog {
			got[reg.ID] = reg
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the catalog changed", name)
		}
		for field, pair := range map[string][2]any{
			"computes":      {parsed.Computes, original.Computes},
			"write_prepare": {parsed.WritePrepare, original.WritePrepare},
			"write_rules":   {parsed.WriteRules, original.WriteRules},
			"clock":         {parsed.Clock, original.Clock},
			"grid_charge":   {parsed.GridCharge, original.GridCharge},
			"critical_fast": {parsed.CriticalFast, original.CriticalFast},
			"limits":        {[2]uint16{parsed.MaxReadWords, parsed.MaxReadGap}, [2]uint16{original.MaxReadWords, original.MaxReadGap}},
		} {
			if !reflect.DeepEqual(pair[0], pair[1]) {
				t.Errorf("%s: %s = %#v, want %#v", name, field, pair[0], pair[1])
			}
		}
	}
}
