// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package crc has the checksum that the protocols of several devices share.
package crc

// Modbus is the CRC-16 of the Modbus over Serial Line specification. A frame
// carries it with the low byte first.
func Modbus(data []byte) uint16 {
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
