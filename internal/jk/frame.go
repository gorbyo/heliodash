// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package jk reads the states that linked JK-PB BMSes put on their common
// RS485 line. It has no requests: the first battery asks the others by itself.
//
// The frame was measured on a line of two JK-PB batteries on 2026-12-29. The
// battery with DIP address 0 asks addresses 1 to 15 in turn with a Modbus
// write of register 0x1620, a round in some 4 s. A battery answers with 300
// bytes: the header 55 AA EB 90, the kind of the frame, a counter, the data
// and the 8-bit sum of all before it. The Modbus acknowledgement of the write
// follows, and only it names the battery. The first battery puts a frame of
// its own on the line too, acknowledged from address 0.
package jk

import (
	"bytes"
	"encoding/binary"
)

const (
	frameSize = 300
	dataStart = 6
	ackSize   = 8
	// kindState marks a frame with measurements; others have settings.
	kindState = 2
)

var frameHeader = []byte{0x55, 0xAA, 0xEB, 0x90}

// State is what a battery said of itself.
type State struct {
	// Battery is its address, 0 for the first one.
	Battery byte
	data    []byte
}

// NextState finds the first state in what was heard. It returns what is left
// to look through, which may begin with a part of a frame; ok is false when
// more has to be heard. A frame that is damaged or that no battery
// acknowledges is skipped.
func NextState(heard []byte) (state State, rest []byte, ok bool) {
	for {
		start := bytes.Index(heard, frameHeader)
		if start < 0 {
			// The end may be the beginning of a header.
			return State{}, heard[max(0, len(heard)-len(frameHeader)+1):], false
		}
		heard = heard[start:]
		if len(heard) < frameSize+ackSize {
			return State{}, heard, false
		}
		frame := heard[:frameSize]
		if sum(frame[:frameSize-1]) != frame[frameSize-1] {
			heard = heard[len(frameHeader):]
			continue
		}
		battery, named := acknowledged(heard[frameSize : frameSize+ackSize])
		heard = heard[frameSize:]
		if named && frame[4] == kindState {
			return State{battery, bytes.Clone(frame[dataStart : frameSize-1])}, heard, true
		}
	}
}

// acknowledged returns the address in the acknowledgement of a write to
// register 0x1620.
func acknowledged(ack []byte) (battery byte, ok bool) {
	if !bytes.Equal(ack[1:6], []byte{0x10, 0x16, 0x20, 0x00, 0x01}) {
		return 0, false
	}
	return ack[0], binary.LittleEndian.Uint16(ack[6:]) == modbusCRC(ack[:6])
}

func sum(data []byte) byte {
	var total byte
	for _, b := range data {
		total += b
	}
	return total
}

// modbusCRC is the CRC-16 of the Modbus over Serial Line specification.
func modbusCRC(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b)
		for range 8 {
			carry := crc&1 != 0
			crc >>= 1
			if carry {
				crc ^= 0xA001
			}
		}
	}
	return crc
}
