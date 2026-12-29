// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package batterybalance judges whether the batteries of a parallel group
// work evenly: their charge, their shares of the current, their cells and
// their temperatures.
package batterybalance

import (
	"math"
	"time"
)

const (
	// SampleInterval is how often a group is sampled: its batteries are read
	// once a minute.
	SampleInterval = time.Minute
	// window is the time the values are averaged over. The batteries are
	// read one after another, so single reads differ whenever the load jumps.
	window = 15 * time.Minute
	// minSamples is the least number of samples that make a full window.
	minSamples = 12
	// holdFor is how long a judgement of the current or the cells stands
	// while they cannot be judged anew.
	holdFor = 24 * time.Hour

	// minCurrent is the least mean current of the group, in A, whose shares
	// are judged.
	minCurrent = 10
	// The cells of a good LFP battery part near full and near empty, so they
	// are judged between these charges, in %.
	cellSOCMin, cellSOCMax = 20, 90
)

// The limits are HelioDash's own choice, not a manufacturer's. The means of an
// even pair stayed below them for two days, at 64-93 % and 15-17 °C: 1 % of
// charge, 11 % off the fair share, 15 mV between cells and 0.3 °C.
var (
	socLimits         = limits{watch: 5, problem: 10}
	shareLimits       = limits{watch: 0.2, problem: 0.4} // off the fair share, as a part of it
	cellLimits        = limits{watch: 0.030, problem: 0.050}
	temperatureLimits = limits{watch: 5, problem: 10}
)

// Level is how uneven the batteries are.
type Level string

const (
	Even    Level = "even"
	Watch   Level = "watch"
	Problem Level = "problem"
)

type limits struct{ watch, problem float64 }

func (l limits) level(value float64) Level {
	// The averages carry rounding errors far below any meter's digit.
	const rounding = 1e-9
	switch {
	case value >= l.problem-rounding:
		return Problem
	case value >= l.watch-rounding:
		return Watch
	}
	return Even
}

// Kind is what differs between the batteries.
type Kind string

const (
	Charge      Kind = "charge"
	Current     Kind = "current"
	Cells       Kind = "cells"
	Temperature Kind = "temperature"
)

// Finding is one difference past its limit.
type Finding struct {
	Kind  Kind  `json:"kind"`
	Level Level `json:"level"`
	// Battery is the device it is about: the one whose share is furthest off,
	// whose cells part, or which is the lower of a range.
	Battery string `json:"battery"`
	// Other is the higher battery of a range of charge or temperature.
	Other string `json:"other,omitempty"`
	// Value is the difference in % of charge, V between cells or °C, and for
	// the current the battery's share in %.
	Value float64 `json:"value"`
	// Fair is the share in % the battery would have by its capacity.
	Fair float64 `json:"fair,omitempty"`
	// At is when it was last measured.
	At time.Time `json:"at"`
}

// Verdict is the judgement of a group.
type Verdict struct {
	// Level is the worst of the findings, or empty while the batteries have
	// not been compared yet.
	Level    Level     `json:"level"`
	Findings []Finding `json:"findings,omitempty"`
	// Silent are the batteries that do not answer; the others are then not
	// compared.
	Silent []string `json:"silent,omitempty"`
	// CurrentJudged reports whether the shares of the current were judged
	// within the last day.
	CurrentJudged bool `json:"currentJudged"`
}

// Reading is what one battery says now. A value it does not give is NaN.
type Reading struct {
	ID string
	// Answers is false for a battery without fresh values.
	Answers                  bool
	SOC, Current, CapacityAh float64
	CellMin, CellMax         float64
	Temperature              float64
}

type sample struct {
	at       time.Time
	readings []Reading
}

// judged is a judgement that stands while a new one cannot be made.
type judged struct {
	finding Finding
	at      time.Time
}

func (j judged) stands(now time.Time) bool {
	return !j.at.IsZero() && now.Sub(j.at) < holdFor
}

// Group follows the batteries of one group. The zero value is ready.
type Group struct {
	samples []sample
	silent  []string
	current judged
	cells   map[string]judged
}

// Observe takes the readings of all batteries of the group, always in the
// same order.
func (g *Group) Observe(now time.Time, readings []Reading) {
	if len(g.samples) > 0 && !sameBatteries(g.samples[0].readings, readings) {
		*g = Group{}
	}
	g.silent = nil
	for _, r := range readings {
		if !r.Answers {
			g.silent = append(g.silent, r.ID)
		}
	}
	if len(g.silent) > 0 {
		g.samples = nil
		return
	}
	g.samples = append(g.samples, sample{at: now, readings: readings})
	first := 0
	for now.Sub(g.samples[first].at) >= window {
		first++
	}
	g.samples = g.samples[first:]
	if !g.full() {
		return
	}
	if finding, ok := g.judgeCurrent(now); ok {
		g.current = judged{finding: finding, at: now}
	}
	for i, r := range readings {
		if finding, ok := g.judgeCells(now, i); ok {
			if g.cells == nil {
				g.cells = map[string]judged{}
			}
			g.cells[r.ID] = judged{finding: finding, at: now}
		}
	}
}

func sameBatteries(a, b []Reading) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID {
			return false
		}
	}
	return true
}

func (g *Group) full() bool { return len(g.samples) >= minSamples }

// Verdict returns the judgement at now, the worst finding first.
func (g *Group) Verdict(now time.Time) Verdict {
	verdict := Verdict{Silent: g.silent}
	if len(g.silent) > 0 || !g.full() {
		return verdict
	}
	verdict.Level = Even
	verdict.CurrentJudged = g.current.stands(now)

	var found []Finding
	if verdict.CurrentJudged {
		found = append(found, g.current.finding)
	}
	if finding, ok := g.judgeRange(now, Charge, socLimits, func(r Reading) float64 { return r.SOC }); ok {
		found = append(found, finding)
	}
	for _, r := range g.samples[0].readings {
		if j := g.cells[r.ID]; j.stands(now) {
			found = append(found, j.finding)
		}
	}
	if finding, ok := g.judgeRange(now, Temperature, temperatureLimits, func(r Reading) float64 { return r.Temperature }); ok {
		found = append(found, finding)
	}
	for _, level := range []Level{Problem, Watch} {
		for _, finding := range found {
			if finding.Level == level {
				verdict.Findings = append(verdict.Findings, finding)
			}
		}
	}
	if len(verdict.Findings) > 0 {
		verdict.Level = verdict.Findings[0].Level
	}
	return verdict
}

// mean averages a value of battery i over the window; NaN if a sample lacks
// it.
func (g *Group) mean(i int, read func(Reading) float64) float64 {
	sum := 0.0
	for _, s := range g.samples {
		sum += read(s.readings[i])
	}
	return sum / float64(len(g.samples))
}

// judgeRange compares the lowest and the highest battery that have the value.
func (g *Group) judgeRange(now time.Time, kind Kind, l limits, read func(Reading) float64) (Finding, bool) {
	finding := Finding{Kind: kind, At: now}
	low, high := math.Inf(1), math.Inf(-1)
	for i, r := range g.samples[0].readings {
		value := g.mean(i, read)
		if value < low {
			low, finding.Battery = value, r.ID
		}
		if value > high {
			high, finding.Other = value, r.ID
		}
	}
	if finding.Battery == finding.Other {
		return Finding{}, false
	}
	finding.Value = high - low
	finding.Level = l.level(finding.Value)
	return finding, true
}

// judgeCurrent compares each battery's share of the current with the share
// of its capacity, or with an equal one where a capacity is not known. It
// judges only a current that kept its direction through the window.
func (g *Group) judgeCurrent(now time.Time) (Finding, bool) {
	charging, discharging := false, false
	for _, s := range g.samples {
		total := 0.0
		for _, r := range s.readings {
			total += r.Current
		}
		charging = charging || total < 0
		discharging = discharging || total > 0
	}
	if charging == discharging {
		return Finding{}, false
	}

	batteries := g.samples[0].readings
	total, capacity := 0.0, 0.0
	for i := range batteries {
		total += g.mean(i, func(r Reading) float64 { return r.Current })
		capacity += g.mean(i, func(r Reading) float64 { return r.CapacityAh })
	}
	if math.IsNaN(total) || math.Abs(total) < minCurrent {
		return Finding{}, false
	}

	finding, worst := Finding{Kind: Current, At: now}, -1.0
	for i, r := range batteries {
		fair := 1 / float64(len(batteries))
		if capacity > 0 {
			fair = g.mean(i, func(r Reading) float64 { return r.CapacityAh }) / capacity
		}
		if fair <= 0 {
			return Finding{}, false
		}
		share := g.mean(i, func(r Reading) float64 { return r.Current }) / total
		off := math.Abs(share-fair) / fair
		// Of two that are as far off, as in any equal pair, the one that
		// does less is named.
		if off > worst+1e-9 || (off > worst-1e-9 && share < fair) {
			worst = off
			finding.Battery, finding.Value, finding.Fair = r.ID, share*100, fair*100
		}
	}
	finding.Level = shareLimits.level(worst)
	return finding, true
}

// judgeCells judges the cells of battery i, if its charge stayed where they
// tell something.
func (g *Group) judgeCells(now time.Time, i int) (Finding, bool) {
	for _, s := range g.samples {
		if soc := s.readings[i].SOC; !(soc >= cellSOCMin && soc <= cellSOCMax) {
			return Finding{}, false
		}
	}
	spread := g.mean(i, func(r Reading) float64 { return r.CellMax - r.CellMin })
	if math.IsNaN(spread) {
		return Finding{}, false
	}
	return Finding{
		Kind: Cells, Level: cellLimits.level(spread), Battery: g.samples[0].readings[i].ID,
		Value: spread, At: now,
	}, true
}
