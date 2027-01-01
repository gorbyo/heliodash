// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package rfn

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

// recorded is a round on the line of two GSL051100A, charging: the values and
// the status of battery 1, and the search for others.
const recorded = "" +
	"3745110146b00000fef80d374511014600f04db000c55c0101024e0000d1a120e40524b8271002d6595e0001100d170d" +
	"150d160d140d180d120d160d140d150d110d130d160d130d150d140d1b040b450b460b470b46010b44010b50a2934780" +
	"f10a0d3745110146b10000fef70d3745110146003049b100c55c01011000000000000000000000000000000000040000" +
	"00000100010000000000000000dafbffff55000000000000000000000000000000000000000000015e03e808407439f6" +
	"de0d3745110146e0c004e002c55cfc010d374511014600c004e002c55cfce10d3745110246e0c004e002c55cfc000d37" +
	"45110346e0c004e002c55cfbff0d3745110446e0c004e002c55cfbfe0d3745110546e0c004e002c55cfbfd0d37451106" +
	"46e0c004e002c55cfbfc0d3745110746e0c004e002c55cfbfb0d3745110846e0c004e002c55cfbfa0d3745110946e0c0" +
	"04e002c55cfbf90d3745110a46e0c004e002c55cfbf80d3745110b46e0c004e002c55cfbf70d3745110c46e0c004e002" +
	"c55cfbf60d3745110d46e0c004e002c55cfbf50d3745110e46e0c004e002c55cfbf40d3745110f46e0c004e002c55cfb" +
	"f30d"

// hear feeds the line byte by byte, the worst way it may be cut up.
func hear(line []byte) (found map[byte]Values, rest []byte) {
	found = map[byte]Values{}
	for _, b := range line {
		rest = append(rest, b)
		frame, left, ok := Next(rest)
		rest = left
		if values, isValues := frame.Values(); ok && isValues {
			found[frame.Battery] = values
		}
	}
	return found, rest
}

func TestValuesRequest(t *testing.T) {
	// What the first battery sends to the second, as recorded.
	if got := hex.EncodeToString(ValuesRequest(1)); got != "3745110146b00000fef80d" {
		t.Errorf("request to battery 1 = %s", got)
	}
	// What the first battery answered on 2027-01-01.
	if got := hex.EncodeToString(ValuesRequest(0)); got != "3745110046b00000fef90d" {
		t.Errorf("request to battery 0 = %s", got)
	}
}

func TestRecordedRound(t *testing.T) {
	line, err := hex.DecodeString(recorded)
	if err != nil {
		t.Fatal(err)
	}
	found, rest := hear(line)
	if len(found) != 1 {
		t.Fatalf("found %+v", found)
	}
	if len(rest) > 0 {
		t.Errorf("%d bytes are left", len(rest))
	}
	got := found[1].Registers(0)
	for register, want := range map[uint16]uint16{
		regCurrent: 590, regVoltage: 5367, regSOC: 89, regSOH: 94, regRemaining: 8420, regFull: 9400, regDesign: 10000, regCycles: 726,
		regCells: 3351, regCells + 15: 3355, regCellProbes: 154, regMOSFET: 153, regEnvironment: 165,
	} {
		if got[register] != want {
			t.Errorf("register %d = %d, want %d", register, got[register], want)
		}
	}
	for register := range uint16(50) {
		if _, ok := got[register]; ok != HasRegister(register) {
			t.Errorf("register %d: in the values %v, in the layout %v", register, ok, HasRegister(register))
		}
	}
}

// answer builds the frame of a battery's answer.
func answer(battery byte, data []byte) []byte {
	frame := append([]byte{0x11, battery, deviceKind, 0, 0, byte(len(data))}, data...)
	frame = binary.BigEndian.AppendUint16(frame, -sum(frame))
	return append(append([]byte("7E"), frame...), frameEnd)
}

func valuesOf(line []byte) []byte {
	head := []byte{0x11, 1, deviceKind, 0}
	at := bytes.Index(line, head) + 6
	return line[at : at+int(line[at-1])]
}

func TestNextSkipsWhatIsDamaged(t *testing.T) {
	line, _ := hex.DecodeString(recorded)
	data := valuesOf(line)
	discharging := bytes.Clone(data)
	binary.BigEndian.PutUint16(discharging[6:], uint16(0xFFFF-1499)) // -15 A
	damaged := answer(2, data)
	damaged[40] ^= 1
	endless := []byte("7E\x11\x01\x46\x00\x0f\xff")
	found, _ := hear(bytes.Join([][]byte{
		[]byte("E7"), endless, damaged, answer(4, data[:30]), answer(5, nil), answer(6, []byte{0xB1, 0, 1}), answer(3, discharging),
	}, nil))
	if len(found) != 1 || int16(found[3].Registers(0)[regCurrent]) != -1500 {
		t.Errorf("found %+v", found)
	}
}
