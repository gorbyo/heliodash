// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package pace

import (
	"errors"
	"fmt"
)

// Analog is the answer to CommandAnalog, in the units of the protocol.
type Analog struct {
	Cells []uint16 // mV
	// Temperatures are in 0.1 °C, see probesWithBoard for their order.
	Temperatures []int16
	// Current is in 0.01 A, positive while the battery charges. HelioDash
	// counts the other way round.
	Current int16
	Voltage uint16 // mV
	// The capacities are in 0.01 Ah.
	RemainingCapacity uint16
	FullCapacity      uint16
	DesignCapacity    uint16
	Cycles            uint16
}

// State is the answer to CommandState, in the bits of the protocol.
type State struct {
	// Protection and Warning have the first state byte low.
	Protection uint16
	Warning    uint16
	Indication byte
	Fault      byte
	// Balancing has a bit for every cell, the first one lowest.
	Balancing uint16
}

const (
	// zeroCelsius is 0 °C in the protocol's 0.1 K. The documents count it as
	// 2730, not 2731.
	zeroCelsius = 2730
	// probesWithBoard is the number of temperatures with which the last two
	// are the board's: of the MOSFETs, then of the surroundings.
	probesWithBoard = 6
	// definedValues are the values after the remaining capacity: the full
	// capacity, the cycles and the design capacity. A BMS may add more.
	definedValues = 3
)

// CellTemperatures returns the temperatures of the cells.
func (a Analog) CellTemperatures() []int16 {
	if len(a.Temperatures) == probesWithBoard {
		return a.Temperatures[:probesWithBoard-2]
	}
	return a.Temperatures
}

// BoardTemperatures returns those of the MOSFETs and of the surroundings.
func (a Analog) BoardTemperatures() (mosfet, ambient int16, ok bool) {
	if len(a.Temperatures) != probesWithBoard {
		return 0, 0, false
	}
	return a.Temperatures[probesWithBoard-2], a.Temperatures[probesWithBoard-1], true
}

// SOC is the state of charge in %. The protocol does not tell it, so it is
// the remaining part of the full capacity.
func (a Analog) SOC() uint16 {
	if a.FullCapacity == 0 {
		return 0
	}
	percent := (uint32(a.RemainingCapacity)*100 + uint32(a.FullCapacity)/2) / uint32(a.FullCapacity)
	return uint16(min(percent, 100))
}

// ParseAnalog decodes the data of an answer to CommandAnalog.
func ParseAnalog(data []byte) (Analog, error) {
	r := reader{data: data}
	var a Analog
	for range r.byte() {
		a.Cells = append(a.Cells, r.word())
	}
	for range r.byte() {
		a.Temperatures = append(a.Temperatures, int16(int(r.word())-zeroCelsius))
	}
	a.Current = int16(r.word())
	a.Voltage = r.word()
	a.RemainingCapacity = r.word()
	defined := r.byte()
	a.FullCapacity = r.word()
	a.Cycles = r.word()
	a.DesignCapacity = r.word()
	switch {
	case r.short:
		return Analog{}, fmt.Errorf("pace: the measurements end after %d bytes", len(data))
	case defined < definedValues:
		return Analog{}, fmt.Errorf("pace: the measurements have %d values after the remaining capacity, want %d", defined, definedValues)
	case a.FullCapacity == 0:
		return Analog{}, errors.New("pace: the full capacity is 0, so there is no state of charge")
	}
	return a, nil
}

// ParseState decodes the data of an answer to CommandState.
func ParseState(data []byte) (State, error) {
	r := reader{data: data}
	r.skip(int(r.byte())) // a state for every cell
	r.skip(int(r.byte())) // and for every temperature
	r.skip(3)             // charge current, voltage, discharge current
	var s State
	s.Protection = r.lowFirst()
	s.Indication = r.byte()
	r.skip(1) // which functions are on
	s.Fault = r.byte()
	s.Balancing = r.lowFirst()
	s.Warning = r.lowFirst()
	if r.short {
		return State{}, fmt.Errorf("pace: the state ends after %d bytes", len(data))
	}
	return s, nil
}

// reader takes data apart. Past the end it gives zeros and sets short.
type reader struct {
	data  []byte
	short bool
}

func (r *reader) take(n int) []byte {
	if n > len(r.data) {
		r.short, r.data = true, nil
		return make([]byte, n)
	}
	taken := r.data[:n]
	r.data = r.data[n:]
	return taken
}

func (r *reader) skip(n int) { r.take(n) }

func (r *reader) byte() byte { return r.take(1)[0] }

func (r *reader) word() uint16 { return word(r.take(2)) }

// lowFirst reads two state bytes that make one set of bits.
func (r *reader) lowFirst() uint16 {
	b := r.take(2)
	return uint16(b[1])<<8 | uint16(b[0])
}
