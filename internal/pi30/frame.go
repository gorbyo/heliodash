// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package pi30 reads inverters of Voltronic Power that speak its protocol 30,
// such as the Axpert series, which is not Modbus. It follows Voltronic's
// documents "HS/MS/MSX RS232 Protocol" (2014-08-22), "Axpert KS&MKS&V
// Communication Protocol" (2018-01-04), the one of the PIP-GK/MK (2019-07-24)
// and "Axpert MAX Communication Protocol" (2020-07-17); see docs/reference/README.md.
//
// The package only encodes and decodes. It has only inquiries, though the
// protocol can change settings too.
package pi30

import (
	"bytes"
	"errors"
)

// Command is an inquiry, as it is sent.
type Command string

const (
	// CommandStatus reads the voltages, powers and currents.
	CommandStatus Command = "QPIGS"
	// CommandStatus2 reads the second PV input of the models that have one.
	CommandStatus2 Command = "QPIGS2"
	// CommandPVEnergy and CommandLoadEnergy read the totals since the first
	// day, which newer models count.
	CommandPVEnergy   Command = "QET"
	CommandLoadEnergy Command = "QLT"
	// CommandRating reads the rating and the main settings.
	CommandRating Command = "QPIRI"
	// CommandMode reads what the inverter runs on.
	CommandMode Command = "QMOD"
	// CommandWarnings reads the warnings and faults.
	CommandWarnings Command = "QPIWS"
)

const (
	frameStart = '('
	frameEnd   = '\r'
	lineFeed   = '\n'

	checksumBytes = 2
	refusal       = "NAK"
)

// ErrRefused is an answer by which the inverter refuses an inquiry, as it does
// one it does not know.
var ErrRefused = errors.New("pi30: the inverter refused the inquiry")

// Request returns the bytes that ask for command.
func Request(command Command) []byte {
	return append(withChecksum([]byte(command)), frameEnd)
}

// Answer looks in received, all that has come since the request, for an
// answer, and returns its text. It reports false while there is none. An
// answer does not tell which inquiry it is for. Noise, damaged answers and an
// echo of the request are passed over.
func Answer(received []byte) (string, bool, error) {
	for {
		end := bytes.IndexByte(received, frameEnd)
		if end < 0 {
			return "", false, nil
		}
		frame := received[:end]
		received = received[end+1:]
		// An answer cut short may be followed by a whole one.
		start := bytes.LastIndexByte(frame, frameStart)
		if start < 0 {
			continue
		}
		frame = frame[start:]
		// Some answers of refusal have no checksum in the documents.
		if string(frame[1:]) == refusal {
			return "", true, ErrRefused
		}
		text := frame[:max(len(frame)-checksumBytes, 1)]
		if !bytes.Equal(frame, withChecksum(text)) {
			continue
		}
		if string(text[1:]) == refusal {
			return "", true, ErrRefused
		}
		return string(text[1:]), true, nil
	}
}

// withChecksum returns text with its checksum. A checksum byte that would be
// one of the frame's own characters is sent one higher, so those stay unique.
func withChecksum(text []byte) []byte {
	sum := crc(text)
	out := append(make([]byte, 0, len(text)+checksumBytes+1), text...)
	for _, b := range []byte{byte(sum >> 8), byte(sum)} {
		if b == frameStart || b == frameEnd || b == lineFeed {
			b++
		}
		out = append(out, b)
	}
	return out
}

// crc is the public CRC-16/XMODEM: polynomial 0x1021, starting at 0.
func crc(data []byte) uint16 {
	var sum uint16
	for _, b := range data {
		sum ^= uint16(b) << 8
		for range 8 {
			carry := sum&0x8000 != 0
			sum <<= 1
			if carry {
				sum ^= 0x1021
			}
		}
	}
	return sum
}
