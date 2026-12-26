// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package jbd reads battery management systems of JBD (Jiabaida) in their own
// serial protocol, which is not Modbus. It follows JBD's document "Software
// board universal protocol V12"; see docs/reference/README.md.
//
// The package only encodes and decodes. It has no request that changes
// anything in the BMS.
//
// The protocol has no device address, so a line carries one BMS. A sleeping
// BMS does not answer the request that wakes it: callers have to repeat it.
package jbd

import "fmt"

// Command is what a request reads.
type Command byte

const (
	// CommandInfo reads voltage, current, charge, state and temperatures.
	CommandInfo Command = 0x03
	// CommandCells reads the voltage of every cell.
	CommandCells Command = 0x04
	// CommandVersion reads the hardware version, a text.
	CommandVersion Command = 0x05
)

const (
	frameStart = 0xDD
	frameRead  = 0xA5
	frameEnd   = 0x77

	// headerSize is the start, command, status and length bytes of an
	// answer, trailerSize its checksum and end byte.
	headerSize  = 4
	trailerSize = 3
)

// Characteristics of the BMS's Bluetooth module, from JBD's document V4 with
// the Bluetooth UUIDs: it answers on the first and takes requests on the other.
const (
	NotifyUUID = "ff01"
	WriteUUID  = "ff02"
)

// StatusError is an answer by which the BMS refuses a request.
type StatusError struct {
	Command Command
	Status  byte
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("jbd: command 0x%02X refused with status 0x%02X", byte(e.Command), e.Status)
}

// Request returns the frame that asks for command.
func Request(command Command) []byte {
	sum := checksum([]byte{byte(command), 0})
	return []byte{frameStart, frameRead, byte(command), 0, byte(sum >> 8), byte(sum), frameEnd}
}

// Answer looks in received, all the bytes that have come since the request,
// for the answer to command, and returns its data. It reports false while the
// answer is not complete. Bytes around the answer, such as line noise, other
// answers and damaged ones, are passed over.
func Answer(received []byte, command Command) ([]byte, bool, error) {
	for i := range received {
		frame := received[i:]
		if len(frame) < headerSize+trailerSize {
			break
		}
		if frame[0] != frameStart || frame[1] != byte(command) {
			continue
		}
		end := headerSize + int(frame[3])
		if len(frame) < end+trailerSize || frame[end+2] != frameEnd {
			continue
		}
		// The checksum covers status, length and data, not the command.
		if checksum(frame[2:end]) != word(frame[end:]) {
			continue
		}
		if status := frame[2]; status != 0 {
			return nil, true, &StatusError{command, status}
		}
		return append([]byte(nil), frame[headerSize:end]...), true, nil
	}
	return nil, false, nil
}

// checksum is the two's complement of the sum of the bytes.
func checksum(data []byte) uint16 {
	var sum uint16
	for _, b := range data {
		sum += uint16(b)
	}
	return -sum
}

// word returns the first two bytes of data, high byte first.
func word(data []byte) uint16 {
	return uint16(data[0])<<8 | uint16(data[1])
}
