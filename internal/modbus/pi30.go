// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"fmt"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/pi30"
)

const (
	// pi30Tries is how often an inquiry is sent before the inverter counts
	// as silent.
	pi30Tries = 2
	// pi30Wait is the least wait for an answer: the longest one takes half a
	// second at 2400 baud.
	pi30Wait = 1500 * time.Millisecond
)

// pi30Inverter reads a Voltronic inverter, laid out as package pi30 describes.
type pi30Inverter struct{ line *rawLine }

func newPI30ClientHandler(cfg config.SerialConfig) (*registerView, error) {
	line, err := openPI30Line(cfg)
	if err != nil {
		return nil, err
	}
	return &registerView{line: line, source: pi30Inverter{line}}, nil
}

// openPI30Line opens the inverter's USB port, a HID device, or its RS232 one.
func openPI30Line(cfg config.SerialConfig) (*rawLine, error) {
	if mode, err := cfg.ConnectionMode(); err == nil && mode == config.ConnectionModeRTU && isHIDPort(cfg.Port) {
		conn, err := openHIDLine(cfg.Port)
		if err != nil {
			return nil, err
		}
		return &rawLine{conn, cfg.Timeout.Duration}, nil
	}
	return openRawLine(cfg, "a Voltronic inverter")
}

func (i pi30Inverter) registersAt(address uint16) (map[uint16]uint16, error) {
	command, ok := pi30.CommandAt(address)
	if !ok {
		return nil, &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeIllegalDataAddress}
	}
	text, err := i.ask(command)
	if errors.Is(err, pi30.ErrRefused) {
		// So an inverter answers an inquiry it does not know.
		return nil, &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeIllegalDataAddress}
	}
	if err != nil {
		return nil, err
	}
	return pi30.Registers(command, text)
}

// ask sends command, again when no answer comes, and returns the answer's text.
func (i pi30Inverter) ask(command pi30.Command) (string, error) {
	var received []byte
	for range pi30Tries {
		var text string
		var answered bool
		var refused, err error
		received, err = i.line.exchange(pi30.Request(command), max(i.line.timeout/pi30Tries, pi30Wait), func(received []byte) bool {
			text, answered, refused = pi30.Answer(received)
			return answered
		})
		if err != nil {
			return "", fmt.Errorf("pi30: %w", err)
		}
		if answered {
			return text, refused
		}
	}
	return "", fmt.Errorf("pi30: %w", noAnswer(string(command), received))
}
