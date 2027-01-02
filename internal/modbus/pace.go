// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"fmt"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/pace"
)

// paceWait is the least wait for an answer: PACE's documents give the BMS
// 500 ms.
const paceWait = 500 * time.Millisecond

// paceBMS reads PACE BMSes on one line, laid out as package pace describes.
type paceBMS struct {
	line *rawLine
	// battery is the number of the one that is read, its slave ID.
	battery byte
	// known has the route each battery has answered over.
	known map[byte]pace.Route
}

func newPACEClientHandler(cfg config.SerialConfig, battery byte) (*registerView, *paceBMS, error) {
	line, err := openRawLine(cfg, "a PACE BMS")
	if err != nil {
		return nil, nil, err
	}
	bms := &paceBMS{line: line, battery: battery, known: map[byte]pace.Route{}}
	return &registerView{line: line, source: bms}, bms, nil
}

func (b *paceBMS) setBattery(number byte) { b.battery = number }

func (b *paceBMS) registersAt(address uint16) (map[uint16]uint16, error) {
	command, ok := pace.CommandAt(address)
	if !ok {
		return nil, &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeIllegalDataAddress}
	}
	data, err := b.ask(command)
	var refused *pace.StatusError
	if errors.As(err, &refused) {
		return nil, &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeServerDeviceFailure}
	}
	if err != nil {
		return nil, err
	}
	return pace.Registers(command, data)
}

// ask sends command over the route the battery is known by, twice if need be,
// or else over each it may have, and returns the answer's data.
func (b *paceBMS) ask(command pace.Command) ([]byte, error) {
	routes := pace.Routes(b.battery)
	if route, ok := b.known[b.battery]; ok {
		routes = []pace.Route{route, route}
	}
	wait := max(b.line.timeout/time.Duration(len(routes)), paceWait)
	var refused error
	var strange []byte
	for _, route := range routes {
		var data []byte
		var answered bool
		var status error
		received, err := b.line.exchange(pace.Request(command, route), wait, func(received []byte) bool {
			data, answered, status = pace.Answer(received, command, route)
			return answered
		})
		switch {
		case err != nil:
			return nil, fmt.Errorf("pace: %w", err)
		case answered && status == nil:
			b.known[b.battery] = route
			return data, nil
		case answered:
			refused = status
		case len(received) > 0:
			strange = received
		}
	}
	if refused != nil {
		return nil, refused
	}
	return nil, fmt.Errorf("pace: %w", noAnswer(fmt.Sprintf("command 0x%02X for battery %d", byte(command), b.battery), strange))
}
