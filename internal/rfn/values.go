// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package rfn

import (
	"encoding/binary"
	"math"
)

// The values are laid out as the registers that the BMS has over Modbus, from
// "RFN BMS Modbus Protocol for RS485" V1.3.
const (
	regCurrent     = 0 // 0.01 A, positive while charging
	regVoltage     = 1 // 0.01 V
	regSOC         = 2
	regSOH         = 3
	regRemaining   = 4 // 0.01 Ah
	regFull        = 5
	regDesign      = 6
	regCycles      = 7
	regCells       = 15 // mV
	regCellProbes  = 31 // 0.1 °C
	regMOSFET      = 35
	regEnvironment = 36

	maxCells  = 16
	maxProbes = 4
	// zeroCelsius is 0 °C in the frame's unit, 0.1 K.
	zeroCelsius = 2731
)

// Values is what a battery said of itself.
type Values struct {
	// Battery is its address, 1 for the second battery of the group: the
	// first one says nothing of itself.
	Battery byte
	words   map[uint16]uint16
}

// HasRegister reports whether a battery's values have the register at
// address.
func HasRegister(address uint16) bool {
	return address <= regCycles || (address >= regCells && address <= regEnvironment)
}

// Registers returns the values by register.
func (v Values) Registers(uint16) map[uint16]uint16 { return v.words }

// fields takes numbers off the front of data; short is set when there were
// too few.
type fields struct {
	data  []byte
	short bool
}

func (f *fields) take(n int) []byte {
	if len(f.data) < n {
		f.data, f.short = nil, true
		return make([]byte, n)
	}
	taken := f.data[:n]
	f.data = f.data[n:]
	return taken
}

func (f *fields) byte() int      { return int(f.take(1)[0]) }
func (f *fields) word() uint16   { return binary.BigEndian.Uint16(f.take(2)) }
func (f *fields) celsius() int16 { return int16(f.word()) - zeroCelsius }

// parseValues reads the data of an answer; ok is false when it holds
// something else.
func parseValues(battery byte, data []byte) (Values, bool) {
	f := &fields{data: data}
	if f.byte() != valuesAnswer {
		return Values{}, false
	}
	f.take(5) // the same in every frame
	words := map[uint16]uint16{regCurrent: f.word()}
	words[regVoltage] = uint16(min((binary.BigEndian.Uint32(f.take(4))+5)/10, math.MaxUint16))
	words[regRemaining] = f.word()

	// A count of words, of which the first four are known.
	more := f.byte()
	if more < 4 {
		return Values{}, false
	}
	words[regFull], words[regDesign], words[regCycles] = f.word(), f.word(), f.word()
	words[regSOC], words[regSOH] = uint16(f.byte()), uint16(f.byte())
	f.take(2 * (more - 4))

	// Then lists, each after its length.
	for i := range f.byte() {
		if mv := f.word(); i < maxCells {
			words[regCells+uint16(i)] = mv
		}
	}
	for i := range f.byte() {
		if t := f.celsius(); i < maxProbes {
			words[regCellProbes+uint16(i)] = uint16(t)
		}
	}
	for _, register := range []uint16{regMOSFET, regEnvironment} {
		for i := range f.byte() {
			if t := f.celsius(); i == 0 {
				words[register] = uint16(t)
			}
		}
	}
	return Values{battery, words}, !f.short
}
