// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"fmt"
	"strings"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/jbd"
	"github.com/gorbyo/heliodash/internal/registers"
)

// checkProtocol returns the profile's protocol. A JBD BMS is only read, and
// has no registers but those of package jbd.
func (m merged) checkProtocol() (driver.Protocol, error) {
	switch protocol := driver.Protocol(strings.TrimSpace(m.protocol)); protocol {
	case "", driver.ProtocolModbus:
		return driver.ProtocolModbus, nil
	case driver.ProtocolJBD:
		if len(m.writePrepare) > 0 || m.clock != nil || m.gridCharge != nil {
			return "", fmt.Errorf("protocol %s only reads: drop write_prepare, clock and grid_charge", protocol)
		}
		for _, reg := range m.catalog {
			if reg.Writable || reg.WriteOnly {
				return "", fmt.Errorf("point %s: protocol %s only reads", reg.ID, protocol)
			}
			if reg.Synthetic {
				continue
			}
			if _, ok := jbd.CommandAt(reg.Address); !ok || reg.ReadTable() != registers.TableHolding {
				return "", fmt.Errorf("point %s: protocol %s has no such register", reg.ID, protocol)
			}
		}
		return protocol, nil
	default:
		return "", fmt.Errorf("protocol %q must be %s or %s", m.protocol, driver.ProtocolModbus, driver.ProtocolJBD)
	}
}
