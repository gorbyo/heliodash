// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package jbd

import (
	"math"
	"slices"
)

// The BMS has no registers. HelioDash's profiles describe registers, so the
// answers are laid out as some, at addresses of HelioDash's own: the high byte
// is the command that reads them. 32-bit values have the high word first.
const (
	RegisterVoltage           = 0x0300 // 0.01 V
	RegisterCurrent           = 0x0301 // int32, 0.01 A, positive while charging
	RegisterRemainingCapacity = 0x0303 // uint32, 0.01 Ah
	RegisterNominalCapacity   = 0x0305 // uint32, 0.01 Ah
	RegisterCycles            = 0x0307
	RegisterProtection        = 0x0308 // bits
	RegisterSOC               = 0x0309 // %
	RegisterSwitches          = 0x030A // bit 0 charge, bit 1 discharge
	RegisterCellCount         = 0x030B
	RegisterProbeCount        = 0x030C

	// Of the temperatures and cells only as many exist as the BMS has.
	RegisterTemperatureMax   = 0x0320 // int16, 0.1 °C
	RegisterTemperatureMin   = 0x0321
	RegisterFirstTemperature = 0x0322

	RegisterCellVoltageMax = 0x0400 // mV
	RegisterCellVoltageMin = 0x0401
	RegisterFirstCell      = 0x0402
)

// CommandAt returns the command whose answer holds the register at address.
func CommandAt(address uint16) (Command, bool) {
	command := Command(address >> 8)
	return command, command == CommandInfo || command == CommandCells
}

// Registers lays out the data of an answer to command by address.
func Registers(command Command, data []byte) (map[uint16]uint16, error) {
	if command == CommandCells {
		cells, err := ParseCells(data)
		if err != nil {
			return nil, err
		}
		out := map[uint16]uint16{}
		putSeries(out, RegisterCellVoltageMax, cells, 1000)
		return out, nil
	}
	info, err := ParseInfo(data)
	if err != nil {
		return nil, err
	}
	out := map[uint16]uint16{
		RegisterVoltage:    uint16(scaled(info.Voltage, 100)),
		RegisterCycles:     uint16(info.Cycles),
		RegisterProtection: info.Protection,
		RegisterSOC:        uint16(info.SOC),
		RegisterSwitches:   0,
		RegisterCellCount:  uint16(info.Cells),
		RegisterProbeCount: uint16(len(info.Temperatures)),
	}
	if info.ChargeOn {
		out[RegisterSwitches] |= switchCharge
	}
	if info.DischargeOn {
		out[RegisterSwitches] |= switchDischarge
	}
	putLong(out, RegisterCurrent, scaled(info.Current, 100))
	putLong(out, RegisterRemainingCapacity, scaled(info.RemainingCapacity, 100))
	putLong(out, RegisterNominalCapacity, scaled(info.NominalCapacity, 100))
	putSeries(out, RegisterTemperatureMax, info.Temperatures, 10)
	return out, nil
}

// putSeries puts the largest and the smallest value at address, then all.
func putSeries(out map[uint16]uint16, address uint16, values []float64, perUnit float64) {
	if len(values) == 0 {
		return
	}
	out[address] = uint16(scaled(slices.Max(values), perUnit))
	out[address+1] = uint16(scaled(slices.Min(values), perUnit))
	for i, v := range values {
		out[address+2+uint16(i)] = uint16(scaled(v, perUnit))
	}
}

func putLong(out map[uint16]uint16, address uint16, value int32) {
	out[address] = uint16(uint32(value) >> 16)
	out[address+1] = uint16(value)
}

func scaled(value, perUnit float64) int32 {
	return int32(math.Round(value * perUnit))
}
