// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"fmt"
	"strings"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/jbd"
)

// jbdTries is how often a request is sent before the BMS counts as silent:
// the first one may only wake it.
const jbdTries = 2

// jbdBMS reads a JBD BMS, laid out as package jbd describes.
type jbdBMS struct{ line *rawLine }

func newJBDClientHandler(cfg config.SerialConfig) (*registerView, error) {
	line, err := openJBDLine(cfg)
	if err != nil {
		return nil, err
	}
	return &registerView{line: line, source: jbdBMS{line}}, nil
}

func openJBDLine(cfg config.SerialConfig) (*rawLine, error) {
	mode, err := cfg.ConnectionMode()
	if err != nil {
		return nil, err
	}
	switch mode {
	case config.ConnectionModeESPHomeBLE:
		handler, err := newBLEClientHandler(jbdBluetooth(cfg), 0)
		if err != nil {
			return nil, err
		}
		if err := handler.Connect(); err != nil {
			return nil, fmt.Errorf("connect esphome-ble: %w", err)
		}
		return &rawLine{&bleLine{link: handler}, cfg.Timeout.Duration}, nil
	case config.ConnectionModeBlueZBLE:
		handler, err := newBlueZClientHandler(jbdBluetooth(cfg), 0)
		if err != nil {
			return nil, err
		}
		if err := handler.Connect(); err != nil {
			return nil, err
		}
		return &rawLine{&bleLine{link: handler}, cfg.Timeout.Duration}, nil
	default:
		return openRawLine(cfg, "a JBD BMS without Bluetooth")
	}
}

// jbdBluetooth fills in the characteristics of a JBD BMS where the bus names
// none.
func jbdBluetooth(cfg config.SerialConfig) config.SerialConfig {
	if strings.TrimSpace(cfg.BLENotifyUUID) == "" {
		cfg.BLENotifyUUID = jbd.NotifyUUID
	}
	if strings.TrimSpace(cfg.BLEWriteUUID) == "" {
		cfg.BLEWriteUUID = jbd.WriteUUID
	}
	return cfg
}

func (b jbdBMS) registersAt(address uint16) (map[uint16]uint16, error) {
	command, ok := jbd.CommandAt(address)
	if !ok {
		return nil, &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeIllegalDataAddress}
	}
	data, err := b.ask(command)
	var refused *jbd.StatusError
	if errors.As(err, &refused) {
		return nil, &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeServerDeviceFailure}
	}
	if err != nil {
		return nil, err
	}
	return jbd.Registers(command, data)
}

// ask sends command, again when no answer comes, and returns the answer's data.
func (b jbdBMS) ask(command jbd.Command) ([]byte, error) {
	var received []byte
	for range jbdTries {
		var data []byte
		var answered bool
		var refused, err error
		received, err = b.line.exchange(jbd.Request(command), b.line.timeout/jbdTries, func(received []byte) bool {
			data, answered, refused = jbd.Answer(received, command)
			return answered
		})
		if err != nil {
			return nil, fmt.Errorf("jbd: %w", err)
		}
		if answered {
			return data, refused
		}
	}
	return nil, fmt.Errorf("jbd: %w", noAnswer(fmt.Sprintf("command 0x%02X", byte(command)), received))
}
