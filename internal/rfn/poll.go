// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package rfn

import "encoding/binary"

const (
	regChargeLimit    = 38 // 0.1 A
	regDischargeLimit = 39

	// The status is taken only in the length it was measured in, for 16 cells,
	// as the limits are the only part of it that is known.
	statusSize       = 73
	statusLimitsFrom = 65
)

// Question is one of the two requests a battery is asked.
type Question byte

const (
	// AskValues is for the values, AskStatus for the limits of the current.
	AskValues Question = commandValues
	AskStatus Question = commandStatus
)

// QuestionAt returns the question whose answer holds the register at address.
func QuestionAt(address uint16) (Question, bool) {
	switch {
	case HasRegister(address):
		return AskValues, true
	case address == regChargeLimit || address == regDischargeLimit:
		return AskStatus, true
	}
	return 0, false
}

// Request is the question put to a battery.
func (q Question) Request(battery byte) []byte { return request(battery, byte(q)) }

// Answer looks for the battery's answer to the question in what was received
// and returns its registers.
func (q Question) Answer(received []byte, battery byte) (map[uint16]uint16, bool) {
	for {
		frame, rest, ok := Next(received)
		if !ok {
			return nil, false
		}
		received = rest
		if !frame.Answer || frame.Battery != battery || frame.Command != byte(q) {
			continue
		}
		if q == AskValues {
			if values, ok := frame.Values(); ok {
				return values.words, true
			}
		} else if len(frame.data) == statusSize {
			limits := frame.data[statusLimitsFrom:]
			return map[uint16]uint16{
				regChargeLimit:    binary.BigEndian.Uint16(limits),
				regDischargeLimit: binary.BigEndian.Uint16(limits[2:]),
			}, true
		}
	}
}
