// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package pi30

import (
	"bytes"
	"errors"
	"testing"
)

// Answers made up after the formats in Voltronic's documents.
const (
	statusText    = "230.4 49.9 229.8 50.0 0345 0298 006 410 52.60 012 078 0041 03.5 145.2 52.55 00000 00010110 00 00 00184 010"
	oldStatusText = "000.0 00.0 230.1 50.0 0500 0450 015 380 49.10 000 060 -005 04.0 080.0 50.00 00013 00010000"
	ratingText    = "230.0 21.7 230.0 50.0 21.7 5000 4000 48.0 46.0 42.0 56.4 54.0 2 30 060 0 2 1 9 01 0 0 54.0 0 1 000 0"
)

// frame is an answer as the inverter sends it.
func frame(text string) []byte {
	return append(withChecksum([]byte("("+text)), frameEnd)
}

func TestRequestHasTheChecksum(t *testing.T) {
	for command, sum := range map[Command][2]byte{
		CommandStatus: {0xB7, 0xA9}, CommandRating: {0xF8, 0x54}, CommandMode: {0x49, 0xC1}, CommandWarnings: {0xB4, 0xDA},
		// Its checksum is E2 0A, and a line feed is sent one higher.
		"POP02": {0xE2, 0x0B},
	} {
		want := append([]byte(command), sum[0], sum[1], '\r')
		if got := Request(command); !bytes.Equal(got, want) {
			t.Errorf("%s: % X, want % X", command, got, want)
		}
	}
}

func TestAnswer(t *testing.T) {
	whole := frame("B")
	damaged := frame("L")
	damaged[1] = 'B'
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	for name, test := range map[string]struct {
		received []byte
		text     string
		answered bool
		refused  bool
	}{
		"whole":                      {whole, "B", true, false},
		"nothing":                    {nil, "", false, false},
		"not complete":               {whole[:len(whole)-1], "", false, false},
		"after an echo":              {join(Request(CommandMode), whole), "B", true, false},
		"after a damaged one":        {join(damaged, whole), "B", true, false},
		"damaged":                    {damaged, "", false, false},
		"after one cut short":        {join([]byte("(230.0 5"), whole), "B", true, false},
		"after noise":                {join([]byte{0, 0xFF, '\r'}, whole), "B", true, false},
		"refused":                    {frame("NAK"), "", true, true},
		"refused without a checksum": {[]byte("(NAK\r"), "", true, true},
		"empty":                      {[]byte("(\r"), "", false, false},
	} {
		text, answered, err := Answer(test.received)
		if text != test.text || answered != test.answered || errors.Is(err, ErrRefused) != test.refused {
			t.Errorf("%s: %q, %v, %v", name, text, answered, err)
		}
	}
}

func TestStatus(t *testing.T) {
	for name, test := range map[string]struct {
		text string
		want map[uint16]int
	}{
		"charging": {statusText, map[uint16]int{
			RegisterGridVoltage: 2304, RegisterGridFrequency: 499, RegisterOutputVoltage: 2298, RegisterApparentPower: 345,
			RegisterActivePower: 298, RegisterLoadPercent: 6, RegisterBusVoltage: 410, RegisterBatteryVoltage: 5260,
			RegisterBatteryCurrent: -120, RegisterBatterySOC: 78, RegisterTemperature: 41, RegisterPVVoltage: 1452,
			RegisterPVCurrent: 35, RegisterPVPower: 184, RegisterFlags: 0b10110,
		}},
		"discharging, without a PV power": {oldStatusText, map[uint16]int{
			RegisterGridVoltage: 0, RegisterBatteryCurrent: 130, RegisterTemperature: -5, RegisterPVPower: 200, RegisterFlags: 0b10000,
		}},
	} {
		got, err := Registers(CommandStatus, test.text)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for address, want := range test.want {
			if int(int16(got[address])) != want {
				t.Errorf("%s: 0x%04X = %d, want %d", name, address, int16(got[address]), want)
			}
		}
	}
}

func TestEnergy(t *testing.T) {
	got, err := Registers(CommandPVEnergy, "12345678")
	if err != nil || uint32(got[RegisterPVEnergy])<<16|uint32(got[RegisterPVEnergy+1]) != 12345678 {
		t.Errorf("energy %v, %v", got, err)
	}
	if _, err := Registers(CommandLoadEnergy, "1234A678"); err == nil {
		t.Error("a garbled energy passed")
	}
}

func TestSecondInputAndFeeding(t *testing.T) {
	got, err := Registers(CommandStatus2, "03.1 327.3 01026")
	if err != nil || got[RegisterPV2Current] != 31 || got[RegisterPV2Voltage] != 3273 || got[RegisterPV2Power] != 1026 {
		t.Errorf("second input %v, %v", got, err)
	}
	got, err = Registers(CommandStatus, statusText+" 1 01 0250")
	if err != nil || got[RegisterFeedPower] != 250 || got[RegisterPVPower] != 184 {
		t.Errorf("fed to the grid %v, %v", got, err)
	}
}

func TestRating(t *testing.T) {
	got, err := Registers(CommandRating, ratingText)
	if err != nil {
		t.Fatal(err)
	}
	for address, want := range map[uint16]uint16{
		RegisterRatedVoltage: 2300, RegisterRatedApparentPower: 5000, RegisterRatedActivePower: 4000, RegisterRatedBatteryVoltage: 480,
		RegisterRechargeVoltage: 460, RegisterCutoffVoltage: 420, RegisterBulkVoltage: 564, RegisterFloatVoltage: 540, RegisterRedischargeVoltage: 540,
		RegisterBatteryType: 2, RegisterMaxACChargeCurrent: 30, RegisterMaxChargeCurrent: 60,
		RegisterInputRange: 0, RegisterOutputPriority: 2, RegisterChargerPriority: 1, RegisterOutputMode: 0,
	} {
		if got[address] != want {
			t.Errorf("0x%04X = %d, want %d", address, got[address], want)
		}
	}
}

func TestModeAndWarnings(t *testing.T) {
	if got, err := Registers(CommandMode, "L"); err != nil || got[RegisterMode] != 'L' {
		t.Errorf("mode %v, %v", got, err)
	}
	// Bits 1, 5, 16 and 30, then a fault code that is not taken for bits.
	got, err := Registers(CommandWarnings, "0100010000000000"+"1000000000000010"+"07")
	if err != nil || got[RegisterWarningsLow] != 1<<1|1<<5 || got[RegisterWarningsHigh] != 1<<0|1<<14 {
		t.Errorf("warnings %v, %v", got, err)
	}
}

func TestDamagedAnswersAreRefused(t *testing.T) {
	for name, test := range map[string]struct {
		command Command
		text    string
	}{
		"status cut short":    {CommandStatus, "230.4 49.9 229.8"},
		"status not a number": {CommandStatus, "---.- " + statusText[6:]},
		"answer to another":   {CommandStatus, "L"},
		"rating cut short":    {CommandRating, "230.0 21.7"},
		"mode":                {CommandMode, statusText},
		"warnings":            {CommandWarnings, "L"},
		"warnings, no bits":   {CommandWarnings, ratingText},
	} {
		if got, err := Registers(test.command, test.text); err == nil {
			t.Errorf("%s: read as %v", name, got)
		}
	}
}

func TestEveryRegisterBelongsToItsCommand(t *testing.T) {
	for command, text := range map[Command]string{
		CommandStatus: statusText, CommandStatus2: "03.1 327.3 01026", CommandRating: ratingText, CommandMode: "B", CommandPVEnergy: "12345678", CommandLoadEnergy: "00067890", CommandWarnings: "0000000000000000000000000000000000",
	} {
		words, err := Registers(command, text)
		if err != nil {
			t.Fatal(err)
		}
		for address := range words {
			if got, ok := CommandAt(address); !ok || got != command {
				t.Errorf("0x%04X belongs to %q, want %q", address, got, command)
			}
		}
		for address := range 0x10000 {
			if got, ok := CommandAt(uint16(address)); ok && got == command {
				if _, ok := words[uint16(address)]; !ok {
					t.Errorf("0x%04X of %s has no value", address, command)
				}
			}
		}
	}
}
