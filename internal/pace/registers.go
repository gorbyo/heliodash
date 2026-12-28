// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package pace

import "slices"

// The BMS has no registers in this protocol. HelioDash's profiles describe
// registers, so the answers are laid out as some, at addresses of HelioDash's
// own: the high byte is the command that reads them.
const (
	RegisterVoltage           = 0x4200 // mV
	RegisterCurrent           = 0x4201 // int16, 0.01 A, positive while charging
	RegisterSOC               = 0x4202 // %, remaining of full capacity
	RegisterRemainingCapacity = 0x4203 // 0.01 Ah
	RegisterFullCapacity      = 0x4204 // 0.01 Ah
	RegisterDesignCapacity    = 0x4205 // 0.01 Ah
	RegisterCycles            = 0x4206
	RegisterCellCount         = 0x4207
	RegisterProbeCount        = 0x4208
	RegisterTemperatureMax    = 0x4209 // int16, 0.1 °C, of the cells
	RegisterTemperatureMin    = 0x420A

	// These two exist only when the BMS sends six temperatures.
	RegisterMOSFETTemperature  = 0x4210
	RegisterAmbientTemperature = 0x4211

	// Of these only as many exist as the BMS has probes and cells.
	RegisterFirstTemperature = 0x4220 // int16, 0.1 °C, in the BMS's order
	RegisterCellVoltageMax   = 0x4240 // mV
	RegisterCellVoltageMin   = 0x4241
	RegisterFirstCell        = 0x4242

	RegisterProtection = 0x4400 // bits, as the others below
	RegisterWarning    = 0x4401
	RegisterIndication = 0x4402
	RegisterFault      = 0x4403
	RegisterBalancing  = 0x4404

	maxProbes = RegisterCellVoltageMax - RegisterFirstTemperature
	maxCells  = 0x4300 - RegisterFirstCell
)

// CommandAt returns the command whose answer holds the register at address.
func CommandAt(address uint16) (Command, bool) {
	command := Command(address >> 8)
	return command, command == CommandAnalog || command == CommandState
}

// Registers lays out the data of an answer to command by address.
func Registers(command Command, data []byte) (map[uint16]uint16, error) {
	if command == CommandState {
		s, err := ParseState(data)
		if err != nil {
			return nil, err
		}
		return map[uint16]uint16{
			RegisterProtection: s.Protection,
			RegisterWarning:    s.Warning,
			RegisterIndication: uint16(s.Indication),
			RegisterFault:      uint16(s.Fault),
			RegisterBalancing:  s.Balancing,
		}, nil
	}
	a, err := ParseAnalog(data)
	if err != nil {
		return nil, err
	}
	out := map[uint16]uint16{
		RegisterVoltage:           a.Voltage,
		RegisterCurrent:           uint16(a.Current),
		RegisterSOC:               a.SOC(),
		RegisterRemainingCapacity: a.RemainingCapacity,
		RegisterFullCapacity:      a.FullCapacity,
		RegisterDesignCapacity:    a.DesignCapacity,
		RegisterCycles:            a.Cycles,
		RegisterCellCount:         uint16(len(a.Cells)),
		RegisterProbeCount:        uint16(len(a.Temperatures)),
	}
	if cells := a.CellTemperatures(); len(cells) > 0 {
		out[RegisterTemperatureMax] = uint16(slices.Max(cells))
		out[RegisterTemperatureMin] = uint16(slices.Min(cells))
	}
	if mosfet, ambient, ok := a.BoardTemperatures(); ok {
		out[RegisterMOSFETTemperature] = uint16(mosfet)
		out[RegisterAmbientTemperature] = uint16(ambient)
	}
	for i, v := range a.Temperatures[:min(len(a.Temperatures), maxProbes)] {
		out[RegisterFirstTemperature+uint16(i)] = uint16(v)
	}
	if len(a.Cells) > 0 {
		out[RegisterCellVoltageMax] = slices.Max(a.Cells)
		out[RegisterCellVoltageMin] = slices.Min(a.Cells)
	}
	for i, v := range a.Cells[:min(len(a.Cells), maxCells)] {
		out[RegisterFirstCell+uint16(i)] = v
	}
	return out, nil
}
