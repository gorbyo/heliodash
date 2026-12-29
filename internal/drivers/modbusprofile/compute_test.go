// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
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

// TestComputeOfDerivableMetric checks that a profile's own way to a metric
// comes before the one HelioDash has.
func TestComputeOfDerivableMetric(t *testing.T) {
	profile, err := Parse([]byte(`schema: 2
manufacturer: Acme
model: X
points:
  - {id: voltage, address: 1, unit: V, canonical: battery_voltage}
  - {id: current, address: 2, unit: A, canonical: battery_current}
  - {id: discharge, address: 3, unit: W}
  - {id: charge, address: 4, unit: W, scale: -1}
  - {id: battery_power, synthetic: true, canonical: battery_power, unit: W, compute: {sum: [discharge, charge]}}
`))
	if err != nil {
		t.Fatal(err)
	}
	drv, err := newDriver("acme/x", profile)
	if err != nil {
		t.Fatal(err)
	}
	current := metrics.Values{}
	for i, reg := range profile.Catalog {
		if reg.Synthetic {
			continue
		}
		value, err := reg.Decode([]uint16{uint16(10 * (i + 1))}, time.Unix(1, 0))
		if err != nil {
			t.Fatal(err)
		}
		current[reg.ID] = value
	}
	derived := driver.NewDeriver(drv.Device()).Derive(current)
	if len(derived) != 1 {
		t.Fatalf("derived %+v, want one value", derived)
	}
	if got, _ := derived[0].Float(); got != -10 {
		t.Errorf("battery power %v, want 30 - 40", got)
	}
}
