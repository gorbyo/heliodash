// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package serialdetect

import (
	"slices"
	"testing"
)

func TestPortsAreInTheOrderOfTheirNumbers(t *testing.T) {
	ports := []string{"COM10", "COM5", "COM1", "COM12"}
	sortPorts(ports)
	if want := []string{"COM1", "COM5", "COM10", "COM12"}; !slices.Equal(ports, want) {
		t.Errorf("ports %v, want %v", ports, want)
	}
}
