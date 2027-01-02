// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"fmt"
	"strings"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/jbd"
	"github.com/gorbyo/heliodash/internal/jk"
	"github.com/gorbyo/heliodash/internal/pace"
	"github.com/gorbyo/heliodash/internal/pi30"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/rfn"
	"github.com/gorbyo/heliodash/internal/seplos"
)

// ownRegisters tells, for each protocol other than Modbus, whether its
// package lays out a register at an address.
var ownRegisters = map[driver.Protocol]func(address uint16) bool{
	driver.ProtocolJBD:          func(address uint16) bool { _, ok := jbd.CommandAt(address); return ok },
	driver.ProtocolPACE:         func(address uint16) bool { _, ok := pace.CommandAt(address); return ok },
	driver.ProtocolPI30:         func(address uint16) bool { _, ok := pi30.CommandAt(address); return ok },
	driver.ProtocolJKListen:     jk.HasRegister,
	driver.ProtocolRFN:          func(address uint16) bool { _, ok := rfn.QuestionAt(address); return ok },
	driver.ProtocolRFNLink:      rfn.HasRegister,
	driver.ProtocolSeplosListen: seplos.HasRegister,
}

// ownTable returns the table that protocol's package lays registers out in:
// the one of the vendor's document.
func ownTable(protocol driver.Protocol) registers.Table {
	if protocol == driver.ProtocolSeplosListen {
		return registers.TableInput
	}
	return registers.TableHolding
}

// checkProtocol returns the profile's protocol. A device that does not speak
// Modbus is only read, and has no registers but those of its package.
func (m merged) checkProtocol() (driver.Protocol, error) {
	protocol := driver.Protocol(strings.TrimSpace(m.protocol))
	if protocol.IsModbus() {
		return driver.ProtocolModbus, nil
	}
	has, ok := ownRegisters[protocol]
	if !ok {
		return "", fmt.Errorf("protocol %q must be %s, %s, %s, %s, %s, %s, %s or %s", m.protocol, driver.ProtocolModbus, driver.ProtocolJBD, driver.ProtocolJKListen, driver.ProtocolPACE, driver.ProtocolPI30, driver.ProtocolRFN, driver.ProtocolRFNLink, driver.ProtocolSeplosListen)
	}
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
		if !has(reg.Address) || reg.ReadTable() != ownTable(protocol) {
			return "", fmt.Errorf("point %s: protocol %s has no such register", reg.ID, protocol)
		}
	}
	return protocol, nil
}
