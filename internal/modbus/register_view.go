// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"cmp"
	"encoding/binary"
	"errors"
	"time"

	gomodbus "github.com/goburrow/modbus"
)

// registerSource is a device that HelioDash reads in the device's own
// protocol and whose answers it lays out as registers.
type registerSource interface {
	// registersAt reads the answer that holds the register at address and
	// returns all of its registers. A *gomodbus.ModbusError refuses.
	registersAt(address uint16) (map[uint16]uint16, error)
}

// registerView puts a registerSource behind the interface of a Modbus client:
// it answers reads of one table of registers and refuses everything else. Its
// frames are bare Modbus PDUs and never leave the process. The caller
// serializes requests.
type registerView struct {
	line   *rawLine
	source registerSource
	// function reads the table; 0 stands for the holding registers.
	function byte
}

func (v *registerView) Close() error { return v.line.conn.Close() }

func (v *registerView) setTimeout(d time.Duration) { v.line.timeout = d }

func (v *registerView) Encode(pdu *gomodbus.ProtocolDataUnit) ([]byte, error) {
	return append([]byte{pdu.FunctionCode}, pdu.Data...), nil
}

func (v *registerView) Verify(_, response []byte) error {
	if len(response) < 2 {
		return errors.New("empty answer")
	}
	return nil
}

func (v *registerView) Decode(response []byte) (*gomodbus.ProtocolDataUnit, error) {
	return &gomodbus.ProtocolDataUnit{FunctionCode: response[0], Data: response[1:]}, nil
}

// Send answers a Modbus request.
func (v *registerView) Send(request []byte) ([]byte, error) {
	refuse := func(code byte) ([]byte, error) { return []byte{request[0] | 0x80, code}, nil }
	if request[0] != cmp.Or(v.function, gomodbus.FuncCodeReadHoldingRegisters) || len(request) != 5 {
		return refuse(gomodbus.ExceptionCodeIllegalFunction)
	}
	address, count := binary.BigEndian.Uint16(request[1:]), binary.BigEndian.Uint16(request[3:])
	words, err := v.source.registersAt(address)
	var refused *gomodbus.ModbusError
	if errors.As(err, &refused) {
		return refuse(refused.ExceptionCode)
	}
	if err != nil {
		return nil, err
	}
	response := []byte{request[0], byte(2 * count)}
	for i := range count {
		value, ok := words[address+i]
		if !ok {
			return refuse(gomodbus.ExceptionCodeIllegalDataAddress)
		}
		response = binary.BigEndian.AppendUint16(response, value)
	}
	return response, nil
}
