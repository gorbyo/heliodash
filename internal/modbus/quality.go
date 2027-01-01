// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/linkquality"
	"github.com/gorbyo/heliodash/internal/registers"
)

// CountLink makes the service count in d how its requests get through. Call
// it before Run.
func (s *Service) CountLink(d *linkquality.Device) { s.quality = d }

// attempts is what a read with its repeat went through.
type attempts struct {
	// first is the error of the first attempt.
	first error
	// took is the time to the answer.
	took time.Duration
}

// countRead counts a poll's read of a range that ended with err.
func (s *Service) countRead(r registers.ReadRange, a attempts, err error) {
	read := linkquality.Read{
		Range: linkquality.Range{Table: string(r.Table), Address: r.Start, Count: r.Count},
		Lost:  err != nil, Took: a.took,
	}
	switch {
	case a.first != nil:
		read.First = linkCause(a.first)
	case err != nil:
		read.First = linkCause(err)
	}
	s.quality.Read(time.Now(), read)
}

// notConnectedError is the error of a bus that did not open, be it a timeout.
type notConnectedError struct{ error }

// linkCause sorts the error of a request.
func linkCause(err error) linkquality.Cause {
	var refusal *gomodbus.ModbusError
	if errors.As(err, &refusal) {
		// A gateway says so for a device silent to it.
		if readFailure(err) == NoAnswer {
			return linkquality.Timeout
		}
		return linkquality.Refused
	}
	var closed notConnectedError
	var network net.Error
	switch {
	case errors.As(err, &closed), errors.Is(err, ErrGatewayFull):
		return linkquality.Connection
	case errors.As(err, &network) && network.Timeout():
		return linkquality.Timeout
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed),
		errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE), errors.Is(err, errBLEDisconnected),
		errors.As(err, &network):
		return linkquality.Connection
	case strings.Contains(err.Error(), "timeout"):
		// The serial port's and Bluetooth's are plain errors.
		return linkquality.Timeout
	}
	return linkquality.Garbled
}
