package modbusprofile

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/srne"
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

func newRecordingIO() *recordingIO {
	return &recordingIO{words: map[uint16]uint16{
		0xE026: 0x0100, 0xE027: 0x0600, 0xE028: 0x0001, 0xE029: 0x0002, 0xE02A: 0x0003, 0xE02B: 0x0004, 0xE02C: 0,
	}}
}

// TestSRNEGridChargeMatchesDriver checks every step of storm charge on the
// SRNE profiles against the srne driver, which implemented it on every
// model. On srne/asp the grid check reads the single phase, grid_voltage,
// where the driver read three phases the model does not have.
func TestSRNEGridChargeMatchesDriver(t *testing.T) {
	for _, name := range []string{srne.ProfileASPSH3, srne.ProfileHESPSH3, srne.ProfileASP} {
		t.Run(name, func(t *testing.T) { testGridChargeMatchesDriver(t, name) })
	}
}

func testGridChargeMatchesDriver(t *testing.T, name string) {
	singlePhase := name == srne.ProfileASP
	goDriver, _ := srne.New(name)
	profile, err := Open("srne/" + name)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := profile.Device().(driver.GridChargeController)
	if !ok {
		t.Fatalf("srne/%s cannot charge from the grid", name)
	}
	var want driver.GridChargeController = goDriver

	if !reflect.DeepEqual(got.GridChargeManagedPoints(), want.GridChargeManagedPoints()) {
		t.Errorf("managed points %v, want %v", got.GridChargeManagedPoints(), want.GridChargeManagedPoints())
	}
	wantRequired := want.GridChargeRequiredPoints()
	if singlePhase {
		wantRequired = []string{"battery_charge_cutoff_soc", "mains_charge_current_limit", "grid_voltage", "grid_frequency"}
	}
	if !reflect.DeepEqual(got.GridChargeRequiredPoints(), wantRequired) {
		t.Errorf("required points %v, want %v", got.GridChargeRequiredPoints(), wantRequired)
	}
	for _, id := range got.GridChargeRequiredPoints() {
		if _, ok := registers.FindByID(profile.Catalog(), id); !ok {
			t.Errorf("required point %s is not in the profile", id)
		}
	}

	catalog := profile.Catalog()
	at := time.Unix(1000, 0)
	build := func(values map[string]float64) telemetry {
		out := telemetry{}
		for id, value := range values {
			if decoded, ok := decodeAs(t, catalog, id, value, at); ok {
				out[id] = decoded
			}
		}
		return out
	}
	normal := map[string]float64{
		"battery_charge_cutoff_soc": 100, "mains_charge_current_limit": 30, "maximum_charge_current": 80,
		"grid_voltage": 230, "grid_voltage_phase_a": 230, "grid_voltage_phase_b": 231, "grid_voltage_phase_c": 229, "grid_frequency": 50,
		"fault_code_1": 0, "fault_code_2": 0,
	}
	variant := func(changes map[string]float64, drop ...string) telemetry {
		values := map[string]float64{}
		for k, v := range normal {
			values[k] = v
		}
		for k, v := range changes {
			values[k] = v
		}
		for _, k := range drop {
			delete(values, k)
		}
		return build(values)
	}
	for cname, tel := range map[string]telemetry{
		"normal":          variant(nil),
		"low phase":       variant(map[string]float64{"grid_voltage_phase_b": 160}),
		"high phase":      variant(map[string]float64{"grid_voltage_phase_c": 285}),
		"low frequency":   variant(map[string]float64{"grid_frequency": 44}),
		"phase at 168 V":  variant(map[string]float64{"grid_voltage_phase_a": 168}),
		"phase at 170 V":  variant(map[string]float64{"grid_voltage_phase_a": 170}),
		"phase at 280 V":  variant(map[string]float64{"grid_voltage_phase_a": 280}),
		"phase at 281 V":  variant(map[string]float64{"grid_voltage_phase_a": 281}),
		"at 45 Hz":        variant(map[string]float64{"grid_frequency": 45}),
		"at 65 Hz":        variant(map[string]float64{"grid_frequency": 65}),
		"at 65.5 Hz":      variant(map[string]float64{"grid_frequency": 65.5}),
		"no frequency":    variant(nil, "grid_frequency"),
		"no limit":        variant(nil, "maximum_charge_current"),
		"fault":           variant(map[string]float64{"fault_code_2": 7}),
		"no target":       variant(nil, "battery_charge_cutoff_soc"),
		"no grid voltage": variant(nil, "grid_voltage_phase_a"),
	} {
		if g, w := fmt.Sprint(got.CheckGridAvailable(tel)), fmt.Sprint(want.CheckGridAvailable(tel)); g != w && !singlePhase {
			t.Errorf("%s: grid check %s, want %s", cname, g, w)
		}
		gl, gok := got.GridChargeCurrentLimit(tel)
		wl, wok := want.GridChargeCurrentLimit(tel)
		if gl != wl || gok != wok {
			t.Errorf("%s: current limit %v %t, want %v %t", cname, gl, gok, wl, wok)
		}
		gf, gfok := got.ActiveFault(tel)
		wf, wfok := want.ActiveFault(tel)
		if gf != wf || gfok != wfok {
			t.Errorf("%s: fault %q %t, want %q %t", cname, gf, gfok, wf, wfok)
		}
		gotIO, wantIO := newRecordingIO(), newRecordingIO()
		gs, gerr := got.CaptureGridCharge(gotIO, tel)
		ws, werr := want.CaptureGridCharge(wantIO, tel)
		if fmt.Sprint(gs, gerr) != fmt.Sprint(ws, werr) {
			t.Errorf("%s: capture %v %v, want %v %v", cname, gs, gerr, ws, werr)
		}
	}

	if singlePhase {
		for voltage, wantErr := range map[float64]string{
			168: "grid is unavailable: grid_voltage is 168.0 V", 170: "<nil>", 230: "<nil>", 280: "<nil>",
			281: "grid is unavailable: grid_voltage is 281.0 V",
		} {
			if g := fmt.Sprint(got.CheckGridAvailable(variant(map[string]float64{"grid_voltage": voltage}))); g != wantErr {
				t.Errorf("grid at %v V: %s, want %s", voltage, g, wantErr)
			}
		}
		if err := got.CheckGridAvailable(variant(nil, "grid_voltage")); err == nil {
			t.Error("grid check passed without grid_voltage")
		}
		if g := fmt.Sprint(got.CheckGridAvailable(variant(map[string]float64{"grid_frequency": 44}))); g != "grid is unavailable: frequency is 44.00 Hz" {
			t.Errorf("grid at 44 Hz: %s", g)
		}
	}

	// Apply, and its failures.
	for _, fail := range []string{"", "battery_charge_cutoff_soc", "mains_charge_current_limit", "words"} {
		gotIO, wantIO := newRecordingIO(), newRecordingIO()
		gotIO.fail, wantIO.fail = fail, fail
		target := driver.GridChargeTarget{TargetSOC: 95, MaxCurrentA: 40}
		gerr, werr := got.ApplyGridCharge(gotIO, target), want.ApplyGridCharge(wantIO, target)
		if (gerr == nil) != (werr == nil) || !reflect.DeepEqual(gotIO.log, wantIO.log) {
			t.Errorf("apply failing %q: %v %v, want %v %v", fail, gerr, gotIO.log, werr, wantIO.log)
		}
	}

	// Restore from the state as captured, after the recovery file's YAML
	// round trip, with an inactive and an active schedule, and with values
	// missing.
	captured, err := want.CaptureGridCharge(newRecordingIO(), variant(nil))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := yaml.Marshal(captured)
	var roundTrip driver.GridChargeState
	if err := yaml.Unmarshal(data, &roundTrip); err != nil {
		t.Fatal(err)
	}
	active := driver.GridChargeState{"battery_charge_cutoff_soc": 90, "mains_charge_current_a": 20.0,
		"timed_charge_schedule": []uint16{1, 2, 3, 4, 5, 6, 1}}
	states := map[string]driver.GridChargeState{
		"captured":       captured,
		"round trip":     roundTrip,
		"active":         active,
		"missing":        {"timed_charge_schedule": []any{1, 2, 3, 4, 5, 6, 0}},
		"bad schedule":   {"battery_charge_cutoff_soc": 90.5, "mains_charge_current_a": "x", "timed_charge_schedule": []any{1, -2}},
		"short schedule": {"battery_charge_cutoff_soc": 90, "mains_charge_current_a": 20, "timed_charge_schedule": []uint16{1, 2}},
	}
	for name, state := range states {
		for _, fail := range []string{"", "words", "mains_charge_current_limit"} {
			gotIO, wantIO := newRecordingIO(), newRecordingIO()
			gotIO.fail, wantIO.fail = fail, fail
			gerr, werr := got.RestoreGridCharge(gotIO, state), want.RestoreGridCharge(wantIO, state)
			if !reflect.DeepEqual(gotIO.log, wantIO.log) || (gerr == nil) != (werr == nil) {
				t.Errorf("restore %s failing %q:\n got %v %v\nwant %v %v", name, fail, gerr, gotIO.log, werr, wantIO.log)
			}
		}
	}
}

// TestGridChargeOnlyWithTheBlock checks that only a profile with grid_charge
// implements the controller, whose presence tells the core that a device can
// charge from the grid.
func TestGridChargeOnlyWithTheBlock(t *testing.T) {
	for name, want := range map[string]bool{"srne/asp": true, "srne/asp_sh3": true, "srne/hesp_sh3": true, "rfn/bms": false, "eastron/sdm120": false} {
		drv, err := driver.Open(Name, name)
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
	const head = "schema: 2\nmanufacturer: Acme\nmodel: X\npoints:\n  - {id: soc, address: 1, writable: true, max: 100}\n  - {id: amps, address: 2, writable: true, max: 100}\n  - {id: volts, address: 3}\n  - {id: slot, address: 0x10, writable: true, max: 100}\n  - {id: ro, address: 4}\n"
	cases := map[string]string{
		"read-only target": head + "grid_charge: {target_soc: ro, current: amps}\n",
		"missing current":  head + "grid_charge: {target_soc: soc, current: nothing}\n",
		"words values":     head + "grid_charge: {target_soc: soc, current: amps, schedule: {address: 0x10, words: 2, values: [1]}}\n",
		"point outside":    head + "grid_charge: {target_soc: soc, current: amps, schedule: {address: 0x10, words: 1, values: [1], points: [volts]}}\n",
		"range":            head + "grid_charge: {target_soc: soc, current: amps, grid_check: {voltage: {point: volts, min: 280, max: 170}}}\n",
		"no range points":  head + "grid_charge: {target_soc: soc, current: amps, grid_check: {voltage: {min: 170, max: 280}}}\n",
		"missing fault":    head + "grid_charge: {target_soc: soc, current: amps, faults: [nothing]}\n",
		"unknown key":      head + "grid_charge: {target_soc: soc, current: amps, enable: true}\n",
	}
	for name, text := range cases {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: Parse() accepted\n%s", name, text)
		}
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
