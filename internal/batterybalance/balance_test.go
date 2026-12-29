// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package batterybalance

import (
	"math"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

// pair is an even pair that discharges with 20 A.
func pair() []Reading {
	one := Reading{Answers: true, SOC: 75, Current: 10, CapacityAh: 208, CellMin: 3.300, CellMax: 3.303, Temperature: 16}
	two := one
	one.ID, two.ID = "a", "b"
	return []Reading{one, two}
}

// run gives the group the same readings for some minutes and returns the
// time of the last one.
func run(g *Group, from time.Time, minutes int, change func([]Reading)) time.Time {
	at := from
	for i := range minutes {
		at = from.Add(time.Duration(i) * time.Minute)
		readings := pair()
		if change != nil {
			change(readings)
		}
		g.Observe(at, readings)
	}
	return at
}

func TestVerdictLevels(t *testing.T) {
	share := func(a, b float64) func([]Reading) {
		return func(r []Reading) { r[0].Current, r[1].Current = a, b }
	}
	cells := func(spread float64) func([]Reading) {
		return func(r []Reading) { r[1].CellMax = r[1].CellMin + spread }
	}
	tests := []struct {
		name    string
		change  func([]Reading)
		level   Level
		kind    Kind
		battery string
	}{
		{"even", nil, Even, "", ""},
		{"charge just below the limit", func(r []Reading) { r[0].SOC = 70.1 }, Even, "", ""},
		{"charge 5 % apart", func(r []Reading) { r[0].SOC = 70 }, Watch, Charge, "a"},
		{"charge 10 % apart", func(r []Reading) { r[0].SOC = 65 }, Problem, Charge, "a"},
		{"shares 41 / 59", share(8.2, 11.8), Even, "", ""},
		{"shares 60 / 40", share(12, 8), Watch, Current, "b"},
		{"shares 30 / 70 while charging", share(-6, -14), Problem, Current, "a"},
		{"one takes nothing", share(0, 20), Problem, Current, "a"},
		{"one charges the other", share(-3, 18), Problem, Current, "a"},
		{"too little current to judge", share(1, 8), Even, "", ""},
		{"cells 29 mV", cells(0.029), Even, "", ""},
		{"cells 30 mV", cells(0.030), Watch, Cells, "b"},
		{"cells 50 mV", cells(0.050), Problem, Cells, "b"},
		{"cells apart near full", func(r []Reading) { r[1].SOC, r[0].SOC = 95, 95; cells(0.2)(r) }, Even, "", ""},
		{"temperature 5 °C apart", func(r []Reading) { r[1].Temperature = 21 }, Watch, Temperature, "a"},
		{"temperature 10 °C apart", func(r []Reading) { r[1].Temperature = 26 }, Problem, Temperature, "a"},
		{"by capacity", func(r []Reading) { r[0].CapacityAh = 104; share(6.7, 13.3)(r) }, Even, "", ""},
		{"values a BMS does not give", func(r []Reading) {
			nan := math.NaN()
			r[1] = Reading{ID: "b", Answers: true, SOC: 75, Current: 10, CapacityAh: nan, CellMin: nan, CellMax: nan, Temperature: nan}
		}, Even, "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var g Group
			got := g.Verdict(run(&g, start, 15, test.change))
			if got.Level != test.level {
				t.Fatalf("level = %q, want %q: %+v", got.Level, test.level, got)
			}
			if test.kind == "" {
				return
			}
			if len(got.Findings) != 1 || got.Findings[0].Kind != test.kind || got.Findings[0].Battery != test.battery {
				t.Errorf("findings = %+v, want %s of %s", got.Findings, test.kind, test.battery)
			}
		})
	}
}

func TestTheWorstFindingComesFirst(t *testing.T) {
	var g Group
	got := g.Verdict(run(&g, start, 15, func(r []Reading) { r[0].Current, r[1].Current, r[0].SOC = 7, 13, 60 }))
	if got.Level != Problem || len(got.Findings) != 2 || got.Findings[0].Kind != Charge || got.Findings[1].Kind != Current {
		t.Errorf("verdict = %+v, want the charge, then the current", got)
	}
}

func TestNothingIsSaidBeforeAFullWindow(t *testing.T) {
	var g Group
	if got := g.Verdict(run(&g, start, minSamples-1, func(r []Reading) { r[0].SOC = 20 })); got.Level != "" {
		t.Errorf("level = %q, want none yet", got.Level)
	}
}

func TestAJumpOfTheLoadIsNotJudged(t *testing.T) {
	var g Group
	at := run(&g, start, 15, nil)
	// One read right after the load turned: a battery still shows the old one.
	readings := pair()
	readings[0].Current, readings[1].Current = 0, 40
	at = at.Add(time.Minute)
	g.Observe(at, readings)
	if got := g.Verdict(at); got.Level != Even {
		t.Errorf("verdict = %+v, want even", got)
	}
}

func TestTheCurrentsJudgementStandsForADay(t *testing.T) {
	var g Group
	at := run(&g, start, 15, func(r []Reading) { r[0].Current, r[1].Current = 5, 15 })
	idle := func(r []Reading) { r[0].Current, r[1].Current = 1, 1 }
	at = run(&g, at.Add(time.Minute), 60, idle)
	if got := g.Verdict(at); got.Level != Problem || !got.CurrentJudged {
		t.Errorf("an hour later: %+v, want the problem still", got)
	}
	at = run(&g, at.Add(24*time.Hour), 15, idle)
	if got := g.Verdict(at); got.Level != Even || got.CurrentJudged {
		t.Errorf("a day later: %+v, want even with the current not judged", got)
	}
}

func TestASilentBatteryIsNotUneven(t *testing.T) {
	var g Group
	at := run(&g, start, 15, nil)
	got := g.Verdict(run(&g, at.Add(time.Minute), 1, func(r []Reading) { r[1] = Reading{ID: "b"} }))
	if got.Level != "" || len(got.Findings) != 0 || len(got.Silent) != 1 || got.Silent[0] != "b" {
		t.Errorf("verdict = %+v, want only b silent", got)
	}
}

func TestOtherBatteriesStartAnew(t *testing.T) {
	var g Group
	at := run(&g, start, 15, func(r []Reading) { r[0].Current, r[1].Current = 5, 15 })
	at = run(&g, at.Add(time.Minute), 15, func(r []Reading) { r[1].ID, r[0].Current, r[1].Current = "c", 1, 1 })
	if got := g.Verdict(at); got.Level != Even || got.CurrentJudged {
		t.Errorf("verdict = %+v, want nothing kept of the old pair", got)
	}
}
