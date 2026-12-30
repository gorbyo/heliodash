// Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0, from SPDG/srne-inverter-to-mqtt).
// Distributed as part of HelioDash; see NOTICE and LICENSES/Apache-2.0.txt.

//go:build !windows

package serialdetect

import (
	"os"
	"path/filepath"
	"sort"
)

func List() ([]string, error) {
	patterns := []string{
		"/dev/ttyUSB*",
		"/dev/ttyACM*",
		"/dev/ttyS*",
		"/dev/ttyAMA*",
		"/dev/serial/by-id/*",
	}

	seen := make(map[string]struct{})
	ports := make([]string, 0)

	for _, pattern := range patterns {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return nil, err
		}

		for _, match := range matches {
			if _, err := os.Stat(match); err != nil {
				continue
			}

			if _, ok := seen[match]; ok {
				continue
			}

			seen[match] = struct{}{}
			ports = append(ports, match)
		}
	}

	ports = append(ports, hidPorts("/sys/class/hidraw", "/dev")...)
	sort.Strings(ports)
	return ports, nil
}
