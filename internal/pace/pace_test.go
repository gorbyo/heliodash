// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package pace

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"testing"
)

// documentAnswer is the answer of battery 2, with 16 cells, dumped in PACE's
// RS485 document. The explanation below the dump calls its address and number
// 0, but the bytes, and their checksum, say 2.
const documentAnswer = "~25024600F07A0002100D370CE50D080CED0D060CE70D1D0CEB0CF80CFA0CFB0D070CE10CF10CC20D06" +
	"060BAA0BAC0BA60BA70BA90BB20000CF9406D603138800001388E261\r"

// answerFrame builds the answer of the BMS at address with info as hex.
func answerFrame(address, status byte, info string) []byte {
	body := fmt.Sprintf("25%02X46%02X%04X%s", address, status, lengthField(len(info)), info)
	return fmt.Appendf(nil, "~%s%04X\r", body, checksum([]byte(body)))
}

func unhex(t *testing.T, text string) []byte {
	t.Helper()
	data, err := hex.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestRequestIsTheDocuments compares with the requests to address 2 in the
// RS485 document.
func TestRequestIsTheDocuments(t *testing.T) {
	for command, want := range map[Command]string{
		CommandAnalog: "~25024642E00202FD2E\r",
		CommandState:  "~25024644E00202FD2C\r",
	} {
		if got := Request(command, Route{2, 2}); string(got) != want {
			t.Errorf("command 0x%02X: %q, want %q", byte(command), got, want)
		}
	}
}

func TestFieldChecksumsAreTheDocuments(t *testing.T) {
	if got := lengthField(18); got != 0xD012 {
		t.Errorf("length of 18 characters = %04X, want D012", got)
	}
	if got := checksum([]byte("1203400356ABCEFE")); got != 0xFC72 {
		t.Errorf("checksum = %04X, want FC72", got)
	}
}

func TestDocumentAnswer(t *testing.T) {
	data, done, err := Answer([]byte(documentAnswer), CommandAnalog, Route{2, 2})
	if !done || err != nil {
		t.Fatalf("done %v, error %v", done, err)
	}
	a, err := ParseAnalog(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Cells) != 16 || a.Cells[0] != 3383 || a.Cells[15] != 3334 {
		t.Errorf("cells = %v", a.Cells)
	}
	if want := []int16{256, 258, 252, 253, 255, 264}; !slices.Equal(a.Temperatures, want) {
		t.Errorf("temperatures = %v, want %v", a.Temperatures, want)
	}
	if a.Current != 0 || a.Voltage != 53140 || a.RemainingCapacity != 1750 || a.FullCapacity != 5000 || a.DesignCapacity != 5000 || a.Cycles != 0 {
		t.Errorf("got %+v", a)
	}
	if a.SOC() != 35 {
		t.Errorf("SOC = %d, want 35", a.SOC())
	}
}

func TestAnswerPassesOverTheRest(t *testing.T) {
	route := Route{2, 2}
	good := answerFrame(2, 0, "0002AABB")
	damaged := bytes.Replace(good, []byte("AABB"), []byte("AABC"), 1)
	for name, before := range map[string][]byte{
		"nothing":          nil,
		"noise":            {0x00, 0xFF, '\r', 'x'},
		"echo":             Request(CommandAnalog, route),
		"damaged":          damaged,
		"cut short":        good[:9],
		"other address":    answerFrame(3, 0, "0003CCDD"),
		"other battery":    answerFrame(2, 0, "0003CCDD"),
		"refusal of other": answerFrame(3, 4, ""),
	} {
		received := append(bytes.Clone(before), good...)
		data, done, err := Answer(received, CommandAnalog, route)
		if !done || err != nil || !bytes.Equal(data, []byte{0xAA, 0xBB}) {
			t.Errorf("%s: % X, done %v, error %v", name, data, done, err)
		}
		if _, done, _ := Answer(received[:len(received)-1], CommandAnalog, route); done {
			t.Errorf("%s: done without the last byte", name)
		}
	}
}

func TestAnswerRefusal(t *testing.T) {
	_, done, err := Answer(answerFrame(2, 4, ""), CommandState, Route{2, 2})
	var refused *StatusError
	if !done || !errors.As(err, &refused) || refused.Status != 4 || refused.Command != CommandState {
		t.Errorf("done %v, error %v", done, err)
	}
}

func TestParseState(t *testing.T) {
	// Two cells, one probe, then the states in the documents' order.
	s, err := ParseState(unhex(t, "020001"+"0100"+"000000"+"0281"+"06"+"FF"+"10"+"0180"+"2040"))
	if err != nil {
		t.Fatal(err)
	}
	want := State{Protection: 0x8102, Indication: 0x06, Fault: 0x10, Balancing: 0x8001, Warning: 0x4020}
	if s != want {
		t.Errorf("got %+v, want %+v", s, want)
	}
}

func TestShortDataIsRefused(t *testing.T) {
	data, _, _ := Answer([]byte(documentAnswer), CommandAnalog, Route{2, 2})
	state := unhex(t, "0200010100000000028106FF1001802040")
	for n := range data {
		if _, err := ParseAnalog(data[:n]); err == nil {
			t.Errorf("measurements of %d bytes were taken", n)
		}
	}
	for n := range state {
		if _, err := ParseState(state[:n]); err == nil {
			t.Errorf("a state of %d bytes was taken", n)
		}
	}
}

func TestRegisters(t *testing.T) {
	data, _, _ := Answer([]byte(documentAnswer), CommandAnalog, Route{2, 2})
	got, err := Registers(CommandAnalog, data)
	if err != nil {
		t.Fatal(err)
	}
	for address, want := range map[uint16]uint16{
		RegisterVoltage: 53140, RegisterSOC: 35, RegisterCellCount: 16, RegisterProbeCount: 6,
		RegisterTemperatureMax: 258, RegisterTemperatureMin: 252,
		RegisterMOSFETTemperature: 255, RegisterAmbientTemperature: 264,
		RegisterFirstTemperature: 256, RegisterCellVoltageMax: 3383, RegisterCellVoltageMin: 3266,
		RegisterFirstCell + 15: 3334,
	} {
		if value, ok := got[address]; !ok || value != want {
			t.Errorf("0x%04X = %d, %v, want %d", address, value, ok, want)
		}
	}
	if _, ok := got[RegisterFirstCell+16]; ok {
		t.Error("a 17th cell")
	}
	for address := range got {
		if command, ok := CommandAt(address); !ok || command != CommandAnalog {
			t.Errorf("0x%04X belongs to command 0x%02X", address, byte(command))
		}
	}
}

func TestBoardTemperaturesNeedSixProbes(t *testing.T) {
	a := Analog{Temperatures: []int16{100, 110, 120, 130}}
	if _, _, ok := a.BoardTemperatures(); ok || len(a.CellTemperatures()) != 4 {
		t.Error("four probes were split")
	}
}

func FuzzAnswer(f *testing.F) {
	f.Add([]byte(documentAnswer))
	f.Add(answerFrame(2, 0, "0002"))
	f.Fuzz(func(t *testing.T, received []byte) {
		for _, command := range []Command{CommandAnalog, CommandState} {
			if data, done, err := Answer(received, command, Route{2, 2}); done && err == nil {
				_, _ = Registers(command, data)
			}
			_, _ = Registers(command, received)
		}
	})
}
