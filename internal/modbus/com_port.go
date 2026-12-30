// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"strconv"
	"strings"
)

// deviceNamespace is what Windows needs before the name of a port from COM10
// on; it takes COM1 to COM9 with and without it.
const deviceNamespace = `\\.\`

// comPort returns the path that opens a serial port: for COM5 of Windows with
// the namespace, for any other, as /dev/ttyUSB0, the port itself.
func comPort(port string) string {
	if len(port) > 3 && strings.EqualFold(port[:3], "COM") {
		if _, err := strconv.ParseUint(port[3:], 10, 16); err == nil {
			return deviceNamespace + port
		}
	}
	return port
}
