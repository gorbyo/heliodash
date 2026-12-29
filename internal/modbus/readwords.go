// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"fmt"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// ReadFailure says in general terms why registers could not be read.
type ReadFailure string

const (
	// NotConnected is a bus that cannot be opened.
	NotConnected ReadFailure = "not_connected"
	// NoAnswer is a request the device did not answer properly.
	NoAnswer ReadFailure = "no_answer"
	// NoRegister is a range the device has not, or not all of it.
	NoRegister ReadFailure = "no_register"
	// NoTable is a table the device does not serve.
	NoTable ReadFailure = "no_table"
	// Refused is any other refusal by the device.
	Refused ReadFailure = "refused"
)

// ReadError is the error of ReadWords.
type ReadError struct {
	Failure ReadFailure
	Err     error
}

func (e *ReadError) Error() string { return e.Err.Error() }
func (e *ReadError) Unwrap() error { return e.Err }

// ReadWords reads any registers of the device, for the panel's register
// reader. Unlike a poll it leaves the device's status alone: an address the
// device does not have says nothing about its health.
func (s *Service) ReadWords(table registers.Table, address, count uint16) ([]uint16, error) {
	if count == 0 || int(address)+int(count) > 1<<16 {
		return nil, fmt.Errorf("no such range: 0x%04X/%d", address, count)
	}
	cfg, drv, err := s.target()
	if err != nil {
		return nil, err
	}
	limit := uint16(registers.MaxReadWords)
	if limiter, ok := drv.(driver.ReadSizeLimiter); ok {
		if n := limiter.MaxReadWords(); n > 0 {
			limit = min(limit, n)
		}
	}

	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	words := make([]uint16, 0, count)
	for done := uint16(0); done < count; {
		n := min(limit, count-done)
		part, err := s.readRangeLocked(cfg, table, address+done, n)
		if err != nil {
			return nil, err
		}
		words = append(words, part...)
		done += n
	}
	return words, nil
}

// readRangeLocked reads one range, a second time over a new connection when
// there was no proper answer. A refusal is an answer, and is not repeated. Nor is listening, which has taken its time.
func (s *Service) readRangeLocked(cfg link, table registers.Table, address, count uint16) ([]uint16, error) {
	var last *ReadError
	for attempt := range 2 {
		if attempt > 0 {
			if s.stopped != nil && s.stopped() != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		client, err := s.ensureClientLocked(cfg)
		if err != nil {
			last = &ReadError{NotConnected, err}
			continue
		}
		payload, err := readTable(client, table, address, count)
		if err == nil {
			var words []uint16
			if words, err = registers.WordsFromBytes(payload, count); err == nil {
				return words[:count], nil
			}
		}
		last = &ReadError{readFailure(err), fmt.Errorf("read 0x%04X/%d: %w", address, count, err)}
		if last.Failure != NoAnswer || errors.Is(err, errNotHeard) {
			return nil, last
		}
		// A late answer must not be taken for that of the next request.
		s.closeLocked()
	}
	return nil, last
}

// readFailure sorts the error of a request that was sent.
func readFailure(err error) ReadFailure {
	var refusal *gomodbus.ModbusError
	if !errors.As(err, &refusal) {
		return NoAnswer
	}
	switch refusal.ExceptionCode {
	case gomodbus.ExceptionCodeIllegalFunction:
		return NoTable
	case gomodbus.ExceptionCodeIllegalDataAddress, gomodbus.ExceptionCodeIllegalDataValue:
		return NoRegister
	case gomodbus.ExceptionCodeGatewayPathUnavailable, gomodbus.ExceptionCodeGatewayTargetDeviceFailedToRespond:
		return NoAnswer
	default:
		return Refused
	}
}
