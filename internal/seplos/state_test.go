// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package seplos

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/gorbyo/heliodash/internal/crc"
)

func frame(body ...byte) []byte {
	return binary.LittleEndian.AppendUint16(body, crc.Modbus(body))
}

// answer builds a block whose registers all have the same value.
func answer(battery byte, count int, value uint16) []byte {
	body := []byte{battery, readInput, byte(2 * count)}
	for range count {
		body = binary.BigEndian.AppendUint16(body, value)
	}
	return frame(body...)
}

var (
	askPack  = frame(2, 4, 0x10, 0x00, 0, packCount)
	askCells = frame(2, 4, 0x11, 0x00, 0, cellCount)
	askCoils = frame(2, 1, 0x12, 0x00, 0, 0x90)
)

func TestNextState(t *testing.T) {
	damagedPack := answer(2, packCount, 7)
	damagedPack[20] ^= 1
	damagedCells := answer(2, cellCount, 7)
	damagedCells[20] ^= 1
	// In the values of a block stands what an answer begins with.
	lookalike := answer(1, packCount, 0x0424)
	line := bytes.Join([][]byte{
		{0x04, 0x24, 0x00},
		askPack, answer(2, packCount, 5300), askCells, answer(2, cellCount, 3310), askCoils,
		answer(1, packCount, 5301), answer(1, cellCount, 3311),
		askPack, damagedPack, askCells, answer(2, cellCount, 7),
		answer(1, packCount, 7), damagedCells,
		askPack, answer(2, packCount, 7), askCells, // no answer came
		answer(1, packCount, 7), answer(2, cellCount, 7), // of another pack
		lookalike, answer(1, cellCount, 3312),
	}, nil)

	type heardState struct {
		battery     byte
		pack, cells uint16
	}
	var got []heardState
	var heard []byte
	for _, b := range line { // the worst way the line may be cut up
		heard = append(heard, b)
		state, rest, ok := NextState(heard)
		heard = rest
		if ok {
			got = append(got, heardState{state.Battery, state.Registers(0x1005)[0x1005], state.Registers(0x1100)[0x1119]})
		}
	}
	want := []heardState{{2, 5300, 3310}, {1, 5301, 3311}, {1, 0x0424, 3312}}
	if len(got) != len(want) {
		t.Fatalf("states = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("state %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestRegisters(t *testing.T) {
	state, _, ok := NextState(append(answer(1, packCount, 1), answer(1, cellCount, 2)...))
	if !ok {
		t.Fatal("no state")
	}
	if got := state.Registers(0x1010); len(got) != 2 || got[0x1011] != 1 {
		t.Errorf("the end of the first block = %v", got)
	}
	for _, address := range []uint16{0x0FFF, 0x1012, 0x10FF, 0x111A, 0x1200, 0x2000} {
		if HasRegister(address) || len(state.Registers(address)) != 0 {
			t.Errorf("0x%04X is taken for a register", address)
		}
	}
}
