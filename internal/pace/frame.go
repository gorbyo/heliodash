// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package pace reads battery management systems of PACE in their own serial
// protocol of ASCII frames, version 2.5, which is not Modbus. It follows
// PACE's documents "RS485 Communication Protocol" (2018-06-15) and "RS232
// Communication Protocol" (2018-07-05); see docs/reference/README.md.
//
// The package only encodes and decodes. It has no request that changes
// anything in the BMS, though the protocol has some.
package pace

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strconv"
)

// Command is what a request reads.
type Command byte

const (
	// CommandAnalog reads voltages, current, capacities and temperatures.
	CommandAnalog Command = 0x42
	// CommandState reads warnings, protections, faults and switches.
	CommandState Command = 0x44
)

const (
	frameStart = '~'
	frameEnd   = '\r'

	version = 0x25
	// deviceType stands for a lithium battery.
	deviceType = 0x46

	// headerChars are the characters before the information: version,
	// address, device type, command or status, and length. checksumChars
	// follow the information.
	headerChars   = 12
	checksumChars = 4
	// maxInfoChars is what the 12 bits of the length can tell.
	maxInfoChars = 0x0FFF
)

// Route is a way to ask for the data of one battery: the address of the BMS
// that gets the request, and the number of the battery it is to tell of.
type Route struct {
	Address byte
	Battery byte
}

const masterAddress = 1

// Routes returns the ways to battery number, the likeliest first. On RS485
// every BMS answers for itself. On RS232 only the BMS at the other end of the
// cable hears a request, and as the master, address 1, it tells of the others.
// A battery on its own has the address 0, and is found as number 1 too.
func Routes(number byte) []Route {
	switch number {
	case 0:
		return []Route{{0, 0}, {0, 1}}
	case masterAddress:
		return []Route{{1, 1}, {0, 0}, {0, 1}}
	default:
		return []Route{{number, number}, {masterAddress, number}}
	}
}

// StatusError is an answer by which the BMS refuses a request.
type StatusError struct {
	Command Command
	Status  byte
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("pace: command 0x%02X refused with status 0x%02X", byte(e.Command), e.Status)
}

// Request returns the frame that asks for command over route.
func Request(command Command, route Route) []byte {
	info := fmt.Sprintf("%02X", route.Battery)
	body := fmt.Sprintf("%02X%02X%02X%02X%04X%s", version, route.Address, deviceType, byte(command), lengthField(len(info)), info)
	return fmt.Appendf(nil, "%c%s%04X%c", frameStart, body, checksum([]byte(body)), frameEnd)
}

// Answer looks in received, all that has come since the request, for the
// answer to command over route, and returns its data without the leading flag
// and battery number. It reports false while the answer is not complete.
// Other bytes are passed over: noise, damaged frames, answers of other
// batteries and the echo of the request that some RS485 adapters give.
func Answer(received []byte, command Command, route Route) ([]byte, bool, error) {
	echo := Request(command, route)
	for {
		start := bytes.IndexByte(received, frameStart)
		if start < 0 {
			return nil, false, nil
		}
		received = received[start:]
		end := bytes.IndexByte(received, frameEnd)
		if end < 0 {
			return nil, false, nil
		}
		// A frame cut short may be followed by a whole one.
		start = bytes.LastIndexByte(received[:end], frameStart)
		frame := received[start : end+1]
		received = received[end+1:]
		if bytes.Equal(frame, echo) {
			continue
		}
		address, status, info, ok := parseFrame(frame[1 : len(frame)-1])
		if !ok || address != route.Address {
			continue
		}
		if status != 0 {
			return nil, true, &StatusError{command, status}
		}
		if len(info) < 2 || info[1] != route.Battery {
			continue
		}
		return info[2:], true, nil
	}
}

// parseFrame checks a frame without its start and end and takes it apart.
func parseFrame(text []byte) (address, status byte, info []byte, ok bool) {
	if len(text) < headerChars+checksumChars {
		return 0, 0, nil, false
	}
	body, sum := text[:len(text)-checksumChars], text[len(text)-checksumChars:]
	if want, err := strconv.ParseUint(string(sum), 16, 16); err != nil || uint16(want) != checksum(body) {
		return 0, 0, nil, false
	}
	data, err := hex.DecodeString(string(body))
	if err != nil || data[0] != version || data[2] != deviceType {
		return 0, 0, nil, false
	}
	if word(data[4:]) != lengthField(len(body)-headerChars) {
		return 0, 0, nil, false
	}
	return data[1], data[3], data[headerChars/2:], true
}

// lengthField is the number of characters of the information, with a checksum
// of its three digits in the highest four bits.
func lengthField(chars int) uint16 {
	n := uint16(chars & maxInfoChars)
	digits := n>>8 + n>>4&0xF + n&0xF
	return -digits&0xF<<12 | n
}

// checksum is the two's complement of the sum of the characters.
func checksum(text []byte) uint16 {
	var sum uint16
	for _, c := range text {
		sum += uint16(c)
	}
	return -sum
}

// word returns the first two bytes of data, high byte first.
func word(data []byte) uint16 {
	return uint16(data[0])<<8 | uint16(data[1])
}
