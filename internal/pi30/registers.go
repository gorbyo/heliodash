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
	RegisterFeedPower                        // W of PV fed to the grid, 0 where not told
)

const (
	RegisterPV2Voltage = 0x1100 + iota // 0.1 V
	RegisterPV2Current                 // 0.1 A
	RegisterPV2Power                   // W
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
	// RegisterWarningsTop holds bits a33 to a35 in bits 1 to 3. Only the VM
	// III and VM IV have warnings there: others send a fault code, whose
	// place differs between the models.
	RegisterWarningsTop = 0x4002

	// The energy totals take two registers each, the high word first, in Wh.
	RegisterPVEnergy   = 0x5000
	RegisterLoadEnergy = 0x5100
)

// CommandAt returns the inquiry whose answer holds the register at address.
func CommandAt(address uint16) (Command, bool) {
	switch {
	case address >= RegisterGridVoltage && address <= RegisterFeedPower:
		return CommandStatus, true
	case address >= RegisterPV2Voltage && address <= RegisterPV2Power:
		return CommandStatus2, true
	case address >= RegisterRatedVoltage && address <= RegisterOutputMode:
		return CommandRating, true
	case address == RegisterMode:
		return CommandMode, true
	case address >= RegisterWarningsLow && address <= RegisterWarningsTop:
		return CommandWarnings, true
	case address == RegisterPVEnergy || address == RegisterPVEnergy+1:
		return CommandPVEnergy, true
	case address == RegisterLoadEnergy || address == RegisterLoadEnergy+1:
		return CommandLoadEnergy, true
	}
	return "", false
}

// Registers lays out the text of an answer to command by address.
func Registers(command Command, text string) (map[uint16]uint16, error) {
	switch command {
	case CommandStatus:
		return statusRegisters(text)
	case CommandStatus2:
		return status2Registers(text)
	case CommandRating:
		return ratingRegisters(text)
	case CommandMode:
		return modeRegisters(text)
	case CommandWarnings:
		return warningRegisters(text)
	case CommandPVEnergy:
		return energyRegisters(RegisterPVEnergy, text)
	case CommandLoadEnergy:
		return energyRegisters(RegisterLoadEnergy, text)
	}
	return nil, fmt.Errorf("pi30: no registers for %s", command)
}
