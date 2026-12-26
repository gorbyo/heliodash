// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package jbd

import "fmt"

// Info is the answer to CommandInfo.
type Info struct {
	Voltage float64 // V
	// Current is in A, positive while the battery charges. HelioDash counts
	// the other way round.
	Current           float64
	RemainingCapacity float64 // Ah
	NominalCapacity   float64 // Ah
	Cycles            int
	// Protection has a bit for every protection that has tripped.
	Protection uint16
	SOC        int // %
	// ChargeOn and DischargeOn tell whether the BMS lets current through.
	ChargeOn, DischargeOn bool
	Cells                 int
	Temperatures          []float64 // °C
}

const (
	// infoSize is the length of the data up to the number of temperature
	// probes; the temperatures follow, then fields that only newer boards
	// send and Info leaves out.
	infoSize = 23

	switchCharge    = 1 << 0
	switchDischarge = 1 << 1
	// switchLargeUnits marks current and capacities sent in 0.1 A and
	// 0.1 Ah instead of 0.01, for large batteries.
	switchLargeUnits = 1 << 7

	// zeroCelsius is 0 °C in the protocol's 0.1 K.
	zeroCelsius = 2731
)

// ParseInfo decodes the data of an answer to CommandInfo.
func ParseInfo(data []byte) (Info, error) {
	if len(data) < infoSize {
		return Info{}, fmt.Errorf("jbd: basic information has %d bytes, want at least %d", len(data), infoSize)
	}
	probes := int(data[22])
	if want := infoSize + 2*probes; len(data) < want {
		return Info{}, fmt.Errorf("jbd: basic information has %d bytes, want at least %d for %d probes", len(data), want, probes)
	}
	switches := data[20]
	perUnit := 100.0
	if switches&switchLargeUnits != 0 {
		perUnit = 10
	}
	info := Info{
		Voltage:           float64(word(data)) / 100,
		Current:           float64(int16(word(data[2:]))) / perUnit,
		RemainingCapacity: float64(word(data[4:])) / perUnit,
		NominalCapacity:   float64(word(data[6:])) / perUnit,
		Cycles:            int(word(data[8:])),
		Protection:        word(data[16:]),
		SOC:               int(data[19]),
		ChargeOn:          switches&switchCharge != 0,
		DischargeOn:       switches&switchDischarge != 0,
		Cells:             int(data[21]),
	}
	for i := range probes {
		info.Temperatures = append(info.Temperatures, float64(int(word(data[infoSize+2*i:]))-zeroCelsius)/10)
	}
	return info, nil
}

// ParseCells decodes the data of an answer to CommandCells: the voltage of
// every cell, in V.
func ParseCells(data []byte) ([]float64, error) {
	if len(data) == 0 || len(data)%2 != 0 {
		return nil, fmt.Errorf("jbd: cell voltages have %d bytes, want two for each cell", len(data))
	}
	cells := make([]float64, 0, len(data)/2)
	for ; len(data) > 0; data = data[2:] {
		cells = append(cells, float64(word(data))/1000)
	}
	return cells, nil
}
