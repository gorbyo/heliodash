// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package rfn reads what linked batteries with an RFN BMS, such as GSL
// Energy's, say to each other on their common RS485 line, and has the one
// request that can be put there: for the values of the first battery.
//
// The frames were measured on a line of two GSL051100A on 2027-01-01, as no
// document of them is at hand. The first battery, address 0, asks the others
// for their values (B0) and their status (B1), and addresses 1 to 15 in turn
// whether a battery is there (E0), a round in some 5 s. It says nothing of
// itself, but answers B0 sent to address 0 in 24 ms. The line is silent for 0.6 s
// after the answer to B1. A frame has the characters "7E", a version, the
// address of the battery asked or answering, 0x46, the command or 0 in an
// answer, 2 bytes with the length of the data in the low 12 bits, the data, the
// two's complement of the 16-bit sum of all from the version on, and 0x0D. An
// answer repeats the command in the first byte of its data.
//
// The CAN/RS485 port of the first battery takes the same requests, measured on
// 2027-01-02: it answers B0 and B1 to address 0 for itself and to address 1 for
// the second battery. The batteries do not talk there themselves.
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

	version       = 0x11
	deviceKind    = 0x46
	frameEnd      = 0x0D
	commandValues = 0xB0
	commandStatus = 0xB1
	commandSearch = 0xE0
)

var frameStart = []byte("7E")

// Frame is what one battery put on the line.
type Frame struct {
	// Battery is the address of the battery asked or answering.
	Battery byte
	// Command is what was asked, also in an answer.
	Command byte
	Answer  bool
	data    []byte
}

// Next finds the first frame in what was heard. It returns what is left to
// look through, which may begin with a part of a frame; ok is false when more
// has to be heard. Damaged frames are skipped.
func Next(heard []byte) (frame Frame, rest []byte, ok bool) {
	for {
		start := bytes.Index(heard, frameStart)
		if start < 0 {
			// The end may be the beginning of a frame.
			if n := len(heard); n > 0 && heard[n-1] == frameStart[0] {
				return Frame{}, heard[n-1:], false
			}
			return Frame{}, nil, false
		}
		heard = heard[start:]
		if len(heard) < headSize {
			return Frame{}, heard, false
		}
		size := int(binary.BigEndian.Uint16(heard[6:]) & 0x0FFF)
		if heard[4] != deviceKind || size > maxData {
			heard = heard[len(frameStart):]
			continue
		}
		end := headSize + size
		if len(heard) < end+tailSize {
			return Frame{}, heard, false
		}
		if heard[end+2] != frameEnd || sum(heard[len(frameStart):end])+binary.BigEndian.Uint16(heard[end:]) != 0 {
			heard = heard[len(frameStart):]
			continue
		}
		frame := Frame{Battery: heard[3], Command: heard[5], data: heard[headSize:end]}
		if frame.Command == 0 && size > 0 {
			frame.Command, frame.Answer = frame.data[0], true
		}
		return frame, heard[end+tailSize:], true
	}
}

// IsSearch reports whether the frame is the first battery's search for others,
// which is heard only on the line that links them.
func (f Frame) IsSearch() bool { return f.Command == commandSearch && !f.Answer }

// ValuesRequest asks a battery for its values.
func ValuesRequest(battery byte) []byte { return request(battery, commandValues) }

// request asks a battery for what command stands for. Only the two that read
// are ever sent.
func request(battery, command byte) []byte {
	request := append(bytes.Clone(frameStart), version, battery, deviceKind, command, 0, 0)
	return append(binary.BigEndian.AppendUint16(request, -sum(request[len(frameStart):])), frameEnd)
}

func sum(data []byte) uint16 {
	var total uint16
	for _, b := range data {
		total += uint16(b)
	}
	return total
}
