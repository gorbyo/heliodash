// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package jk

import "encoding/binary"

// The data of a state follows the block of live values in Jikong's document
// "BMS RS485 Modbus General Protocol" V1.1, whose addresses count bytes. Only
// the byte order differs: numbers have the low byte first here, and over
// Modbus the high one.
const (
	firstAddress = 0x1200
	lastAddress  = 0x12BE
)

// wide has the addresses of the 32-bit values.
var wide = map[uint16]bool{
	0x1240: true, 0x128C: true, 0x1290: true, 0x1294: true, 0x1298: true, 0x12A0: true,
	0x12A8: true, 0x12AC: true, 0x12B0: true, 0x12B4: true, 0x12BC: true,
}

// bytePairs has the addresses with two values of a byte each, which stand in
// the order of the document.
var bytePairs = map[uint16]bool{0x1248: true, 0x12A6: true, 0x12B8: true}

// HasRegister reports whether a state has the register at address.
func HasRegister(address uint16) bool {
	return address >= firstAddress && address <= lastAddress && address%2 == 0
}

// Registers returns what the BMS would answer to a Modbus read that starts at
// address, by register: the second one of an answer is 2 addresses further
// in the document.
func (s State) Registers(address uint16) map[uint16]uint16 {
	words := map[uint16]uint16{}
	for i := uint16(0); HasRegister(address + 2*i); i++ {
		words[address+i] = s.word(address + 2*i)
	}
	return words
}

func (s State) word(address uint16) uint16 {
	at := address - firstAddress
	switch {
	case bytePairs[address]:
		return binary.BigEndian.Uint16(s.data[at:])
	case wide[address]:
		at += 2 // the high half goes first over Modbus
	case wide[address-2]:
		at -= 2
	}
	return binary.LittleEndian.Uint16(s.data[at:])
}
