// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package crc

import "testing"

func TestModbus(t *testing.T) {
	// The acknowledgement of battery 1 as recorded on the line: 04 4B.
	if got := Modbus([]byte{0x01, 0x10, 0x16, 0x20, 0x00, 0x01}); got != 0x4B04 {
		t.Errorf("CRC = %04X", got)
	}
}
