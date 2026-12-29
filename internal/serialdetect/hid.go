// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package serialdetect

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// voltronicHID is the vendor and product of the USB port of Voltronic
// inverters and UPSes, as Linux writes them. They are Cypress's, and public,
// as in the hardware list of Network UPS Tools.
const voltronicHID = ":00000665:00005161"

// hidPorts returns the HID devices under dev that are the USB port of a
// Voltronic device, by what Linux tells of them under sys. Keyboards and the
// like are left out.
func hidPorts(sys, dev string) []string {
	files, _ := filepath.Glob(filepath.Join(sys, "hidraw*", "device", "uevent"))
	var ports []string
	for _, file := range files {
		port := filepath.Join(dev, filepath.Base(filepath.Dir(filepath.Dir(file))))
		if _, err := os.Stat(port); err == nil && isVoltronic(file) {
			ports = append(ports, port)
		}
	}
	return ports
}

func isVoltronic(uevent string) bool {
	file, err := os.Open(uevent)
	if err != nil {
		return false
	}
	defer file.Close()
	for lines := bufio.NewScanner(file); lines.Scan(); {
		if id, ok := strings.CutPrefix(lines.Text(), "HID_ID="); ok {
			return strings.HasSuffix(id, voltronicHID)
		}
	}
	return false
}
