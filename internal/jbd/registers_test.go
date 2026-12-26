// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package jbd

import "testing"

func TestRegisters(t *testing.T) {
	info, err := Registers(CommandInfo, answerData(t, dischargeAnswer, CommandInfo))
	if err != nil {
		t.Fatal(err)
	}
	cells, err := Registers(CommandCells, answerData(t, cellsAnswer, CommandCells))
	if err != nil {
		t.Fatal(err)
	}
	long := func(address uint16) int32 { return int32(uint32(info[address])<<16 | uint32(info[address+1])) }
	for name, pair := range map[string][2]int{
		"voltage":     {int(info[RegisterVoltage]), 6623},
		"current":     {int(long(RegisterCurrent)), -2012},
		"remaining":   {int(long(RegisterRemainingCapacity)), 3493},
		"nominal":     {int(long(RegisterNominalCapacity)), 4000},
		"SOC":         {int(info[RegisterSOC]), 87},
		"switches":    {int(info[RegisterSwitches]), 3},
		"cells":       {int(info[RegisterCellCount]), 17},
		"probes":      {int(info[RegisterProbeCount]), 4},
		"hottest":     {int(info[RegisterTemperatureMax]), 254},
		"coldest":     {int(info[RegisterTemperatureMin]), 235},
		"first probe": {int(info[RegisterFirstTemperature]), 237},
		"cell max":    {int(cells[RegisterCellVoltageMax]), 3942},
		"cell min":    {int(cells[RegisterCellVoltageMin]), 3895},
		"cell 15":     {int(cells[RegisterFirstCell+14]), 3901},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s = %d, want %d", name, pair[0], pair[1])
		}
	}
	if _, ok := cells[RegisterFirstCell+15]; ok {
		t.Error("a 16th of 15 cells exists")
	}
	if _, ok := info[RegisterFirstTemperature+4]; ok {
		t.Error("a 5th of 4 probes exists")
	}
}

func TestCommandAt(t *testing.T) {
	for address, want := range map[uint16]bool{0x0000: false, 0x0300: true, 0x0402: true, 0x0500: false, 0xFA00: false} {
		if _, ok := CommandAt(address); ok != want {
			t.Errorf("CommandAt(0x%04X) = %v, want %v", address, ok, want)
		}
	}
}
