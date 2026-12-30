// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import "testing"

func TestCOMPort(t *testing.T) {
	for port, want := range map[string]string{
		"COM5":         `\\.\COM5`,
		"com12":        `\\.\com12`,
		`\\.\COM12`:    `\\.\COM12`,
		"/dev/ttyUSB0": "/dev/ttyUSB0",
		"COM":          "COM",
		"common":       "common",
	} {
		if got := comPort(port); got != want {
			t.Errorf("comPort(%q) = %q, want %q", port, got, want)
		}
	}
}
