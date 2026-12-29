// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package pi30

import "fmt"

// The inverter has no registers in this protocol. HelioDash's profiles
// describe registers, so the answers are laid out as some, at addresses of
// HelioDash's own. Those of one inquiry are in a row without gaps, as each
// read asks the inverter again, and at 2400 baud that takes half a second.
const (
	RegisterGridVoltage      = 0x1000 + iota // 0.1 V
	RegisterGridFrequency                    // 0.1 Hz
	RegisterOutputVoltage                    // 0.1 V
	RegisterOutputFrequency                  // 0.1 Hz
	RegisterApparentPower                    // VA
	RegisterActivePower                      // W
	RegisterLoadPercent                      // %
	RegisterBusVoltage                       // V
	RegisterBatteryVoltage                   // 0.01 V
	RegisterBatteryCurrent                   // int16, 0.1 A, positive while discharging
	RegisterBatterySOC                       // %
	RegisterTemperature                      // int16, °C, of the heat sink
	RegisterPVVoltage                        // 0.1 V
	RegisterPVCurrent                        // 0.1 A
	RegisterPVPower                          // W
	RegisterChargeCurrent                    // 0.1 A
	RegisterDischargeCurrent                 // 0.1 A
	RegisterFlags                            // bits
)

const (
	RegisterRatedVoltage        = 0x2000 + iota // 0.1 V
	RegisterRatedFrequency                      // 0.1 Hz
	RegisterRatedApparentPower                  // VA
	RegisterRatedActivePower                    // W
	RegisterRatedBatteryVoltage                 // 0.1 V
	RegisterBatteryType
	RegisterRechargeVoltage    // 0.1 V
	RegisterRedischargeVoltage // 0.1 V
	RegisterCutoffVoltage      // 0.1 V
	RegisterBulkVoltage        // 0.1 V
	RegisterFloatVoltage       // 0.1 V
	RegisterMaxACChargeCurrent // A
	RegisterMaxChargeCurrent   // A
	RegisterInputRange
	RegisterOutputPriority
	RegisterChargerPriority
	RegisterOutputMode
)

const (
	RegisterMode = 0x3000 // the letter's ASCII code

	RegisterWarningsLow  = 0x4000 // bits a0 to a15
	RegisterWarningsHigh = 0x4001 // bits a16 to a30
)

// CommandAt returns the inquiry whose answer holds the register at address.
func CommandAt(address uint16) (Command, bool) {
	switch {
	case address >= RegisterGridVoltage && address <= RegisterFlags:
		return CommandStatus, true
	case address >= RegisterRatedVoltage && address <= RegisterOutputMode:
		return CommandRating, true
	case address == RegisterMode:
		return CommandMode, true
	case address == RegisterWarningsLow || address == RegisterWarningsHigh:
		return CommandWarnings, true
	}
	return "", false
}

// Registers lays out the text of an answer to command by address.
func Registers(command Command, text string) (map[uint16]uint16, error) {
	switch command {
	case CommandStatus:
		return statusRegisters(text)
	case CommandRating:
		return ratingRegisters(text)
	case CommandMode:
		return modeRegisters(text)
	case CommandWarnings:
		return warningRegisters(text)
	}
	return nil, fmt.Errorf("pi30: no registers for %s", command)
}
