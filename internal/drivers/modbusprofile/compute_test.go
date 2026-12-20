package modbusprofile

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/srne"
	"github.com/gorbyo/heliodash/internal/inverterclock"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// decodeAs decodes value, in the point's units, or a raw enum key, as the
// device would report it.
func decodeAs(t *testing.T, catalog []registers.Register, id string, value float64, at time.Time) (registers.DecodedValue, bool) {
	t.Helper()
	reg, ok := registers.FindByID(catalog, id)
	if !ok {
		return registers.DecodedValue{}, false
	}
	raw := uint32(value)
	if len(reg.Enum) == 0 {
		scale := reg.Scale
		if scale == 0 {
			scale = 1
		}
		raw = uint32(math.Round((value - reg.Offset) / scale))
	}
	words := []uint16{uint16(raw)}
	if reg.Count == 2 {
		words = []uint16{uint16(raw >> 16), uint16(raw)}
		if reg.WordOrder == registers.WordOrderLowHigh {
			words = []uint16{uint16(raw), uint16(raw >> 16)}
		}
	}
	decoded, err := reg.Decode(words, at)
	if err != nil {
		t.Fatalf("decode %s: %v", id, err)
	}
	return decoded, true
}

// TestSRNEComputesMatchDriver feeds the same polls to the srne driver's
// deriver and to the profile's and compares every derived value.
func TestSRNEComputesMatchDriver(t *testing.T) {
	start := time.Date(2026, 12, 20, 6, 0, 0, 0, time.Local)
	states := []string{"Standby", "AC Power Operation", "AC Power Operation", "Inverter Operation", "", "Inverter Operation", "AC Power Operation", "Standby", "Inverter Operation"}
	for _, name := range srne.Profiles() {
		goDriver, _ := srne.New(name)
		profile, err := Open("srne/" + name)
		if err != nil {
			t.Fatal(err)
		}
		catalog := profile.Catalog()
		machine, _ := registers.FindByID(catalog, "machine_state")
		stateKey := map[string]int64{}
		for key, label := range machine.Enum {
			stateKey[label] = key
		}

		want, got := driver.NewDeriver(goDriver), driver.NewDeriver(profile)
		values := metrics.Values{}
		seen := map[string]bool{}
		for step, state := range states {
			at := start.Add(time.Duration(step) * time.Minute)
			set := func(id string, value float64) {
				if decoded, ok := decodeAs(t, catalog, id, value, at); ok {
					values[id] = decoded
				}
			}
			if state == "" {
				delete(values, "machine_state")
			} else if key, ok := stateKey[state]; ok {
				set("machine_state", float64(key))
			}
			set("battery_soc", float64(40+step*7%60))
			set("battery_type", float64(step*3%14))
			set("total_battery_charge_ah", float64(12345+step*977))
			set("total_battery_discharge_ah", float64(11111+step*1301))
			set("today_energy_import", 1.5+float64(step)*0.3)
			set("total_energy_import", 1234.5+float64(step)*2.7)
			if step != 4 {
				set("today_battery_grid_charge_energy", 0.4+float64(step)*0.1)
			} else {
				// A missing input leaves the sum out.
				delete(values, "today_battery_grid_charge_energy")
			}
			set("total_battery_grid_charge_energy", 456.7+float64(step))
			clockWords, _ := inverterclock.Encode(inverterclock.FromTime(at.Add(time.Duration(step*13-20) * time.Second)))
			if reg, ok := registers.FindByID(catalog, "inverter_clock"); ok {
				decoded, err := reg.Decode(clockWords, at)
				if err != nil {
					t.Fatal(err)
				}
				values["inverter_clock"] = decoded
			}

			want.Observe(values)
			got.Observe(values)
			derived := got.Derive(values)
			for _, value := range derived {
				seen[value.ID] = true
			}
			compareDerived(t, fmt.Sprintf("srne/%s step %d", name, step), want.Derive(values), derived)
		}
		// Every computed point and the drift got a value at some step.
		for id := range profile.profile.Computes {
			if !seen[id] {
				t.Errorf("srne/%s: %s never derived", name, id)
			}
		}
		if !seen["inverter_clock_drift"] {
			t.Errorf("srne/%s: clock drift never derived", name)
		}
	}
}

func compareDerived(t *testing.T, context string, want, got []registers.DecodedValue) {
	t.Helper()
	byID := map[string]registers.DecodedValue{}
	for _, value := range want {
		byID[value.ID] = value
	}
	if len(got) != len(want) {
		t.Errorf("%s: %d derived values, want %d", context, len(got), len(want))
	}
	for _, value := range got {
		w, ok := byID[value.ID]
		if !ok {
			t.Errorf("%s: %s derived, not by the driver", context, value.ID)
			continue
		}
		gotNumber, gotIsNumber := value.Float()
		wantNumber, _ := w.Float()
		sameNumber := gotIsNumber && math.Abs(gotNumber-wantNumber) < 0.051
		if value.Rendered != w.Rendered && !sameNumber {
			t.Errorf("%s: %s = %q, want %q", context, value.ID, value.Rendered, w.Rendered)
		}
		if !value.UpdatedAt.Equal(w.UpdatedAt) {
			t.Errorf("%s: %s updated %v, want %v", context, value.ID, value.UpdatedAt, w.UpdatedAt)
		}
	}
}

type clockWordIO struct {
	words  map[uint16]uint16
	writes [][]uint16
}

func (c *clockWordIO) ReadHoldingWords(address, count uint16) ([]uint16, error) {
	out := make([]uint16, count)
	for i := range out {
		out[i] = c.words[address+uint16(i)]
	}
	return out, nil
}

func (c *clockWordIO) WriteHoldingWords(address uint16, values []uint16) error {
	c.writes = append(c.writes, append([]uint16{address}, values...))
	for i, value := range values {
		c.words[address+uint16(i)] = value
	}
	return nil
}

func TestSRNEClockMatchesDriver(t *testing.T) {
	value := inverterclock.FromTime(time.Date(2026, 12, 20, 6, 30, 15, 0, time.Local))
	for _, name := range srne.Profiles() {
		goDriver, _ := srne.New(name)
		profile, err := Open("srne/" + name)
		if err != nil {
			t.Fatal(err)
		}
		wantIO, gotIO := &clockWordIO{words: map[uint16]uint16{}}, &clockWordIO{words: map[uint16]uint16{}}
		wantClock, wantErr := goDriver.SetClock(wantIO, value)
		gotClock, gotErr := profile.SetClock(gotIO, value)
		if wantErr != nil || gotErr != nil || gotClock != wantClock {
			t.Fatalf("srne/%s: SetClock = %+v, %v; want %+v, %v", name, gotClock, gotErr, wantClock, wantErr)
		}
		if fmt.Sprint(gotIO.writes) != fmt.Sprint(wantIO.writes) {
			t.Fatalf("srne/%s: clock writes %v, want %v", name, gotIO.writes, wantIO.writes)
		}
		if profile.MaxClockSyncOffset() != 15*time.Minute {
			t.Fatalf("srne/%s: max sync offset %v", name, profile.MaxClockSyncOffset())
		}
	}
}

func TestComputeUnknownLookupGivesNoValue(t *testing.T) {
	profile, err := Parse([]byte(`schema: 2
manufacturer: Acme
model: X
points:
  - {id: kind, address: 1, enum: {1: A, 2: B, 3: C}}
  - {id: amount, address: 2}
  - id: weighted
    synthetic: true
    compute:
      product: [amount, {lookup: {point: kind, values: {1: 2, 2: 3}}}]
      scale: 0.5
`))
	if err != nil {
		t.Fatal(err)
	}
	d := newDeriver(profile)
	at := time.Unix(100, 0)
	values := metrics.Values{}
	for _, id := range []string{"kind", "amount"} {
		reg, _ := registers.FindByID(profile.Catalog, id)
		raw := uint16(10)
		if id == "kind" {
			raw = 2
		}
		values[id], _ = reg.Decode([]uint16{raw}, at)
	}
	derived := d.Derive(values)
	if len(derived) != 1 || derived[0].Rendered != "15" {
		t.Fatalf("derived %+v, want 10 x 3 x 0.5 = 15", derived)
	}
	kind, _ := registers.FindByID(profile.Catalog, "kind")
	values["kind"], _ = kind.Decode([]uint16{3}, at)
	if derived := d.Derive(values); len(derived) != 0 {
		t.Fatalf("derived %+v for a value the lookup lacks", derived)
	}
}

func TestParseRejectsBadComputeAndClock(t *testing.T) {
	const head = "schema: 2\nmanufacturer: Acme\nmodel: X\npoints:\n  - {id: a, address: 1}\n  - {id: b, address: 2}\n  - {id: state, address: 3, enum: {0: Off, 1: On}}\n  - {id: clock_point, address: 0x10, type: datetime}\n"
	synthetic := func(compute string) string {
		return head + "  - id: s\n    synthetic: true\n    compute: " + compute + "\n"
	}
	cases := map[string]string{
		"no compute":         head + "  - {id: s, synthetic: true}\n",
		"two forms":          synthetic("{sum: [a, b], on_change: {point: state, to: On, record: time}}"),
		"no form":            synthetic("{scale: 2}"),
		"missing input":      synthetic("{sum: [a, z]}"),
		"enum input":         synthetic("{sum: [a, state]}"),
		"synthetic input":    head + "  - {id: t, synthetic: true, compute: {sum: [a]}}\n  - id: s\n    synthetic: true\n    compute: {sum: [a, t]}\n",
		"empty lookup":       synthetic("{product: [a, {lookup: {point: state, values: {}}}]}"),
		"bad factor":         synthetic("{product: [a, {table: x}]}"),
		"unknown to":         synthetic("{on_change: {point: state, to: Maybe, record: time}}"),
		"bad record":         synthetic("{on_change: {point: state, to: On, record: nothing}}"),
		"scale on change":    synthetic("{on_change: {point: state, to: On, record: time}, scale: 2}"),
		"compute measured":   head + "  - {id: m, address: 4, compute: {sum: [a]}}\n",
		"compute derivable":  head + "  - {id: pv1_power, address: 5, unit: W, canonical: pv1_power}\n  - {id: pv_power, synthetic: true, canonical: pv_power, unit: W, compute: {sum: [pv1_power]}}\n",
		"clock missing":      head + "clock: {point: nothing}\n",
		"clock not datetime": head + "clock: {point: a}\n",
		"drift not synth":    head + "clock: {point: clock_point, drift_point: a}\n",
		"bad offset":         head + "clock: {point: clock_point, max_sync_offset: 10s}\n",
		"schema 1 clock":     strings.Replace(head, "schema: 2", "schema: 1", 1) + "clock: {point: clock_point}\n",
	}
	for name, text := range cases {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: Parse() accepted\n%s", name, text)
		}
	}
}

func TestComputeIsInheritedAndReplaced(t *testing.T) {
	userDir := t.TempDir()
	SetDir(userDir)
	t.Cleanup(func() { SetDir("") })
	writeProfile(t, userDir, "acme/base.yaml", `schema: 2
abstract: true
manufacturer: Acme
model: Base
points:
  - {id: a, address: 1}
  - {id: b, address: 2}
  - {id: s, synthetic: true, compute: {sum: [a, b]}}
  - {id: r, synthetic: true, compute: {sum: [a]}}
`)
	writeProfile(t, userDir, "acme/x.yaml", "schema: 2\nextends: base\nmodel: X\nremove: [r]\npoints:\n  - {id: s, synthetic: true, compute: {sum: [b]}}\n")
	drv, err := Open("acme/x")
	if err != nil {
		t.Fatal(err)
	}
	if len(drv.profile.Computes) != 1 || fmt.Sprint(drv.profile.Computes["s"].Sum) != "[b]" {
		t.Fatalf("computes %+v, want s from the child only", drv.profile.Computes)
	}
	// A child that redefines a computed point without a compute fails.
	writeProfile(t, userDir, "acme/y.yaml", "schema: 2\nextends: base\nmodel: Y\npoints:\n  - {id: s, synthetic: true}\n")
	if _, err := Open("acme/y"); err == nil {
		t.Fatal("a synthetic point without a compute was accepted")
	}
}
