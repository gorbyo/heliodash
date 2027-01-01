// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package rfn reads what linked batteries with an RFN BMS, such as GSL
// Energy's, say to each other on their common RS485 line. It has no requests:
// the first battery asks the others by itself.
//
// The frames were measured on a line of two GSL051100A on 2027-01-01, as no
// document of them is at hand. The first battery asks each battery for its
// values (B0) and its status (B1), and addresses 1 to 15 in turn whether a
// battery is there (E0), a round in some 5 s. It puts no values of its own on
// the line. A frame has the characters "7E", a version, the address of the
// battery asked or answering, 0x46, the command or 0 in an answer, 2 bytes
// with the length of the data in the low 12 bits, the data, the two's
// complement of the 16-bit sum of all from the version on, and 0x0D. An answer
// repeats the command in the first byte of its data.
package rfn

import (
	"bytes"
	"encoding/binary"
)

const (
	headSize = 8 // up to the data
	tailSize = 3
	// maxData is more than any frame holds, so that a damaged length does not
	// hold up the frames after it.
	maxData = 256

	deviceKind   = 0x46
	frameEnd     = 0x0D
	valuesAnswer = 0xB0
)

var frameStart = []byte("7E")

// NextValues finds the first answer with a battery's values in what was
// heard. It returns what is left to look through, which may begin with a part
// of a frame; ok is false when more has to be heard. Other frames and damaged
// ones are skipped.
func NextValues(heard []byte) (values Values, rest []byte, ok bool) {
	for {
		start := bytes.Index(heard, frameStart)
		if start < 0 {
			// The end may be the beginning of a frame.
			return Values{}, heard[max(0, len(heard)-len(frameStart)+1):], false
		}
		heard = heard[start:]
		if len(heard) < headSize {
			return Values{}, heard, false
		}
		size := int(binary.BigEndian.Uint16(heard[6:]) & 0x0FFF)
		if heard[4] != deviceKind || size > maxData {
			heard = heard[len(frameStart):]
			continue
		}
		end := headSize + size
		if len(heard) < end+tailSize {
			return Values{}, heard, false
		}
		if heard[end+2] != frameEnd || sum(heard[len(frameStart):end])+binary.BigEndian.Uint16(heard[end:]) != 0 {
			heard = heard[len(frameStart):]
			continue
		}
		battery, answer, data := heard[3], heard[5] == 0, heard[headSize:end]
		heard = heard[end+tailSize:]
		if !answer {
			continue
		}
		if values, ok := parseValues(battery, data); ok {
			return values, heard, true
		}
	}
}

func sum(data []byte) uint16 {
	var total uint16
	for _, b := range data {
		total += uint16(b)
	}
	return total
}
