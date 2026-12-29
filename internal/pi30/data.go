// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package pi30

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The fields of the answers, by their place in the documents.
const (
	statusGridVoltage = iota
	statusGridFrequency
	statusOutputVoltage
	statusOutputFrequency
	statusApparentPower
	statusActivePower
	statusLoadPercent
	statusBusVoltage
	statusBatteryVoltage
	statusChargeCurrent
	statusBatterySOC
	statusTemperature
	statusPVCurrent
	statusPVVoltage
	statusChargerVoltage
	statusDischargeCurrent
	statusFlags
	// The first documents end here.
	statusFanOffset
	statusEEPROM
	statusPVPower
	statusFlags2
	statusFeeding
	statusRegulation
	// Of the Axpert MAX.
	statusFeedPower
)

const (
	ratingOutputVoltage   = 2
	ratingOutputFrequency = 3
	ratingApparentPower   = 5
	ratingActivePower     = 6
	ratingBatteryVoltage  = 7
	ratingRecharge        = 8
	ratingCutoff          = 9
	ratingBulk            = 10
	ratingFloat           = 11
	ratingBatteryType     = 12
	ratingACChargeCurrent = 13
	ratingChargeCurrent   = 14
	ratingInputRange      = 15
	ratingOutputPriority  = 16
	ratingChargerPriority = 17
	ratingOutputMode      = 21
	ratingRedischarge     = 22
)

// warningBits are the warnings that mean the same in every document. What
// follows differs: a fault code, at another place in each.
const warningBits = 31

// topWarning is the first of the warnings after the fault code of the VM III
// and VM IV, topWarnings their number.
const (
	topWarning  = 33
	topWarnings = 3
)

// fields takes the numbers of an answer out of its fields and keeps the first
// error.
type fields struct {
	values []string
	err    error
}

// scaled returns field i times scale, rounded, as a register holds it.
func (f *fields) scaled(i int, scale float64) uint16 {
	if f.err != nil {
		return 0
	}
	if i >= len(f.values) {
		f.err = fmt.Errorf("pi30: the answer has %d fields, want more than %d", len(f.values), i)
		return 0
	}
	number, err := strconv.ParseFloat(f.values[i], 64)
	raw := math.Round(number * scale)
	if err != nil || !(raw >= 0 && raw <= math.MaxUint16) {
		f.err = fmt.Errorf("pi30: field %d is %q", i+1, f.values[i])
		return 0
	}
	return uint16(raw)
}

// signed is scaled for a number that may be below zero.
func (f *fields) signed(i int) uint16 {
	if f.err == nil && i < len(f.values) {
		if number, err := strconv.ParseInt(f.values[i], 10, 16); err == nil {
			return uint16(number)
		}
	}
	return f.scaled(i, 1)
}

func statusRegisters(text string) (map[uint16]uint16, error) {
	f := &fields{values: strings.Fields(text)}
	out := map[uint16]uint16{
		RegisterGridVoltage:      f.scaled(statusGridVoltage, 10),
		RegisterGridFrequency:    f.scaled(statusGridFrequency, 10),
		RegisterOutputVoltage:    f.scaled(statusOutputVoltage, 10),
		RegisterOutputFrequency:  f.scaled(statusOutputFrequency, 10),
		RegisterApparentPower:    f.scaled(statusApparentPower, 1),
		RegisterActivePower:      f.scaled(statusActivePower, 1),
		RegisterLoadPercent:      f.scaled(statusLoadPercent, 1),
		RegisterBusVoltage:       f.scaled(statusBusVoltage, 1),
		RegisterBatteryVoltage:   f.scaled(statusBatteryVoltage, 100),
		RegisterBatterySOC:       f.scaled(statusBatterySOC, 1),
		RegisterTemperature:      f.signed(statusTemperature),
		RegisterPVVoltage:        f.scaled(statusPVVoltage, 10),
		RegisterPVCurrent:        f.scaled(statusPVCurrent, 10),
		RegisterChargeCurrent:    f.scaled(statusChargeCurrent, 10),
		RegisterDischargeCurrent: f.scaled(statusDischargeCurrent, 10),
	}
	net := int(out[RegisterDischargeCurrent]) - int(out[RegisterChargeCurrent])
	out[RegisterBatteryCurrent] = uint16(int16(max(math.MinInt16, min(math.MaxInt16, net))))

	if len(f.values) > statusPVPower {
		out[RegisterPVPower] = f.scaled(statusPVPower, 1)
	} else {
		// The first documents tell only the current to the battery, and the
		// battery's voltage at the solar charger.
		volts := float64(f.scaled(statusChargerVoltage, 100)) / 100
		amperes := float64(out[RegisterPVCurrent]) / 10
		out[RegisterPVPower] = uint16(min(math.Round(volts*amperes), math.MaxUint16))
	}
	if len(f.values) > statusFeedPower {
		out[RegisterFeedPower] = f.scaled(statusFeedPower, 1)
	} else {
		out[RegisterFeedPower] = 0
	}
	if f.err != nil {
		return nil, f.err
	}
	flags, err := strconv.ParseUint(f.values[statusFlags], 2, 8)
	if err != nil {
		return nil, fmt.Errorf("pi30: the status bits are %q", f.values[statusFlags])
	}
	out[RegisterFlags] = uint16(flags)
	return out, nil
}

func status2Registers(text string) (map[uint16]uint16, error) {
	f := &fields{values: strings.Fields(text)}
	out := map[uint16]uint16{
		RegisterPV2Current: f.scaled(0, 10),
		RegisterPV2Voltage: f.scaled(1, 10),
		RegisterPV2Power:   f.scaled(2, 1),
	}
	return out, f.err
}

func ratingRegisters(text string) (map[uint16]uint16, error) {
	f := &fields{values: strings.Fields(text)}
	out := map[uint16]uint16{
		RegisterRatedVoltage:        f.scaled(ratingOutputVoltage, 10),
		RegisterRatedFrequency:      f.scaled(ratingOutputFrequency, 10),
		RegisterRatedApparentPower:  f.scaled(ratingApparentPower, 1),
		RegisterRatedActivePower:    f.scaled(ratingActivePower, 1),
		RegisterRatedBatteryVoltage: f.scaled(ratingBatteryVoltage, 10),
		RegisterBatteryType:         f.scaled(ratingBatteryType, 1),
		RegisterRechargeVoltage:     f.scaled(ratingRecharge, 10),
		RegisterRedischargeVoltage:  f.scaled(ratingRedischarge, 10),
		RegisterCutoffVoltage:       f.scaled(ratingCutoff, 10),
		RegisterBulkVoltage:         f.scaled(ratingBulk, 10),
		RegisterFloatVoltage:        f.scaled(ratingFloat, 10),
		RegisterMaxACChargeCurrent:  f.scaled(ratingACChargeCurrent, 1),
		RegisterMaxChargeCurrent:    f.scaled(ratingChargeCurrent, 1),
		RegisterInputRange:          f.scaled(ratingInputRange, 1),
		RegisterOutputPriority:      f.scaled(ratingOutputPriority, 1),
		RegisterChargerPriority:     f.scaled(ratingChargerPriority, 1),
		RegisterOutputMode:          f.scaled(ratingOutputMode, 1),
	}
	return out, f.err
}

func modeRegisters(text string) (map[uint16]uint16, error) {
	if len(text) != 1 || text[0] < 'A' || text[0] > 'Z' {
		return nil, fmt.Errorf("pi30: the mode is %q, not a letter", text)
	}
	return map[uint16]uint16{RegisterMode: uint16(text[0])}, nil
}

func warningRegisters(text string) (map[uint16]uint16, error) {
	if len(text) < warningBits-1 {
		return nil, fmt.Errorf("pi30: %d warnings, want at least %d", len(text), warningBits-1)
	}
	var bits uint32
	for i, c := range text[:min(len(text), warningBits)] {
		switch c {
		case '1':
			bits |= 1 << i
		case '0':
		default:
			return nil, fmt.Errorf("pi30: warning %d is %q", i, c)
		}
	}
	var top uint16
	for i := topWarning; i < min(len(text), topWarning+topWarnings); i++ {
		if text[i] == '1' {
			top |= 1 << (i - topWarning + 1)
		}
	}
	return map[uint16]uint16{
		RegisterWarningsLow: uint16(bits), RegisterWarningsHigh: uint16(bits >> 16), RegisterWarningsTop: top,
	}, nil
}

func energyRegisters(address uint16, text string) (map[uint16]uint16, error) {
	wh, err := strconv.ParseUint(strings.TrimSpace(text), 10, 32)
	if err != nil {
		return nil, fmt.Errorf("pi30: the energy is %q", text)
	}
	return map[uint16]uint16{address: uint16(wh >> 16), address + 1: uint16(wh)}, nil
}
