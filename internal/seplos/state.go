// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package seplos reads the states that linked Seplos BMS V3 packs put on their
// common RS485 line. It has no requests: the first pack asks the others by
// itself.
//
// The line was measured on two Seplos POLO L packs on 2027-01-02. It is plain
// Modbus RTU, 19200 8N1, five rounds a second with two packs. The first pack,
// address 1, asks the second for its blocks PIA (0x1000) and PIB (0x1100), and
// then puts its own two blocks on the line in the same form, as answers that
// nobody asked for. An answer does not name its block: the length does.
package seplos

import (
	"bytes"
	"encoding/binary"

	"github.com/gorbyo/heliodash/internal/crc"
)

// The blocks of the "SEPLOS BMS Modbus-RTU Protocol" V0.3 that are on the line.
const (
	packStart, packCount = 0x1000, 18
	cellStart, cellCount = 0x1100, 26
)

const (
	readInput   = 4
	requestSize = 8
	// answerExtra is what an answer has besides its registers: the address,
	// the function, the length and the CRC.
	answerExtra = 5
)

// State is what a pack said of itself.
type State struct {
	// Battery is its address, 1 for the first one.
	Battery byte
	// pack and cells are the blocks as they were on the line.
	pack, cells []byte
}

// NextState finds the first state in what was heard: the two blocks of a pack,
// one right after the other. It returns what is left to look through, which may
// begin with a part of a state; ok is false when more has to be heard. Blocks
// that are damaged or stand alone are skipped.
func NextState(heard []byte) (state State, rest []byte, ok bool) {
	// What every answer with the first block begins with, after the address.
	start := []byte{readInput, 2 * packCount}
	for {
		at := bytes.Index(heard[min(1, len(heard)):], start)
		if at < 0 {
			// The end may be the beginning of an answer.
			return State{}, heard[max(0, len(heard)-len(start)):], false
		}
		heard = heard[at:]
		battery := heard[0]
		pack, after, whole := block(heard, battery, packCount)
		if !whole {
			return State{}, heard, false
		}
		if pack == nil {
			heard = heard[1:]
			continue
		}
		next, whole := skipRequest(after, battery)
		if !whole {
			return State{}, heard, false
		}
		cells, next, whole := block(next, battery, cellCount)
		if !whole {
			return State{}, heard, false
		}
		if cells == nil {
			heard = after
			continue
		}
		return State{battery, bytes.Clone(pack), bytes.Clone(cells)}, next, true
	}
}

// block takes the answer of a battery with count registers from the start of
// heard. registers is nil when something else is there, and whole is false
// when more has to be heard to tell.
func block(heard []byte, battery byte, count int) (registers, rest []byte, whole bool) {
	head := []byte{battery, readInput, byte(2 * count)}
	size := 2*count + answerExtra
	if !bytes.HasPrefix(heard, head[:min(len(head), len(heard))]) {
		return nil, heard, true
	}
	if len(heard) < size {
		return nil, heard, false
	}
	if !intact(heard[:size]) {
		return nil, heard, true
	}
	return heard[len(head) : size-2], heard[size:], true
}

// skipRequest leaves out the request for the cells of a battery, if it is
// there: the first pack sends one to the others and none to itself.
func skipRequest(heard []byte, battery byte) (rest []byte, whole bool) {
	head := []byte{battery, readInput, cellStart >> 8, cellStart & 0xFF, 0, cellCount}
	if !bytes.HasPrefix(heard, head[:min(len(head), len(heard))]) {
		return heard, true
	}
	if len(heard) < requestSize {
		return heard, false
	}
	if !intact(heard[:requestSize]) {
		return heard, true
	}
	return heard[requestSize:], true
}

// intact checks the CRC at the end of a frame.
func intact(frame []byte) bool {
	end := len(frame) - 2
	return binary.LittleEndian.Uint16(frame[end:]) == crc.Modbus(frame[:end])
}

// HasRegister reports whether a state has the input register at address.
func HasRegister(address uint16) bool {
	return address >= packStart && address < packStart+packCount ||
		address >= cellStart && address < cellStart+cellCount
}

// Registers returns the registers from address to the end of its block.
func (s State) Registers(address uint16) map[uint16]uint16 {
	words := map[uint16]uint16{}
	first, data := uint16(packStart), s.pack
	if address >= cellStart {
		first, data = cellStart, s.cells
	}
	for ; HasRegister(address); address++ {
		words[address] = binary.BigEndian.Uint16(data[2*(address-first):])
	}
	return words
}
