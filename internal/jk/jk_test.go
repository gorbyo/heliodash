// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package jk

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// stateFrame builds what a battery puts on the line, from the layout measured
// there: its state with put applied to the data, and the acknowledgement.
func stateFrame(battery, kind byte, put func(data []byte)) []byte {
	frame := make([]byte, frameSize)
	copy(frame, []byte{0x55, 0xAA, 0xEB, 0x90, kind, 7})
	put(frame[dataStart:])
	frame[frameSize-1] = sum(frame[:frameSize-1])
	ack := []byte{battery, 0x10, 0x16, 0x20, 0x00, 0x01}
	return append(frame, binary.LittleEndian.AppendUint16(ack, modbusCRC(ack))...)
}

func voltage(mv uint32) func([]byte) {
	return func(data []byte) { binary.LittleEndian.PutUint32(data[0x90:], mv) }
}

// poll is a request of the first battery, which nobody has to answer.
var poll = []byte{0x05, 0x10, 0x16, 0x20, 0x00, 0x01, 0x02, 0x00, 0x00, 0x11, 0x22}

func TestCRC(t *testing.T) {
	// The acknowledgement of battery 1 as recorded on the line: 04 4B.
	if got := modbusCRC([]byte{0x01, 0x10, 0x16, 0x20, 0x00, 0x01}); got != 0x4B04 {
		t.Errorf("CRC = %04X", got)
	}
}

func TestNextStateSkipsWhatIsNotOne(t *testing.T) {
	damaged := stateFrame(2, kindState, voltage(1))
	damaged[100] ^= 1
	unnamed := stateFrame(3, kindState, voltage(1))
	unnamed[frameSize+7] ^= 1
	line := bytes.Join([][]byte{
		{0x90, 0x55, 0xAA}, stateFrame(0, kindState, voltage(53000)), poll, damaged,
		stateFrame(4, 1, voltage(1)), unnamed, poll, stateFrame(1, kindState, voltage(52900)), poll,
	}, nil)

	got := map[byte]uint16{}
	var heard []byte
	for _, b := range line { // the worst way the line may be cut up
		heard = append(heard, b)
		state, rest, ok := NextState(heard)
		heard = rest
		if ok {
			got[state.Battery] = state.Registers(0x1290)[0x1291]
		}
	}
	if len(got) != 2 || got[0] != 53000 || got[1] != 52900 {
		t.Errorf("states = %v", got)
	}
	if len(heard) >= frameSize+ackSize {
		t.Errorf("%d bytes are kept", len(heard))
	}
}

func TestRegistersAreThoseOfModbus(t *testing.T) {
	state, _, ok := NextState(stateFrame(1, kindState, func(data []byte) {
		binary.LittleEndian.PutUint16(data[0x02:], 3301)
		binary.LittleEndian.PutUint32(data[0x98:], uint32(0xFFFF_FFFF-24999)) // -25 A
		data[0xA6], data[0xA7] = 2, 87
	}))
	if !ok {
		t.Fatal("no state")
	}
	if got := state.Registers(0x1202)[0x1202]; got != 3301 {
		t.Errorf("cell 2 = %d", got)
	}
	current := state.Registers(0x1298)
	if value := int32(uint32(current[0x1298])<<16 | uint32(current[0x1299])); value != -25000 {
		t.Errorf("current = %d", value)
	}
	if got := state.Registers(0x12A6)[0x12A6]; got != 2<<8|87 {
		t.Errorf("balancing and charge = %04X", got)
	}
	for _, address := range []uint16{0x11FE, 0x1201, 0x12C0} {
		if HasRegister(address) || len(state.Registers(address)) != 0 {
			t.Errorf("0x%04X is taken for a register", address)
		}
	}
}
