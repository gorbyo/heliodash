// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package serialdetect

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

// serialPorts is the registry key where Windows keeps the serial ports that
// are present: a value for each, with the name of the port, such as COM5.
const serialPorts = `HARDWARE\DEVICEMAP\SERIALCOMM`

// List returns the serial ports of this computer.
func List() ([]string, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, serialPorts, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return []string{}, nil // No port since Windows started.
	}
	if err != nil {
		return nil, err
	}
	defer key.Close()
	names, err := key.ReadValueNames(0)
	if err != nil {
		return nil, err
	}
	ports := make([]string, 0, len(names))
	for _, name := range names {
		// One unplugged just now has no value any more.
		if port, _, err := key.GetStringValue(name); err == nil && port != "" {
			ports = append(ports, port)
		}
	}
	sortPorts(ports)
	return ports, nil
}
