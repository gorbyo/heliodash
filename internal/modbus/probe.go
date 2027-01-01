// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"context"
	"errors"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

const (
	// probeTimeout is the longest wait for one answer in a test: someone is
	// watching, and other devices on the bus wait meanwhile.
	probeTimeout = 5 * time.Second
	// probeReads is the most ranges a test reads.
	probeReads = 6
	// probeSilence is after how many ranges without an answer a device that
	// has not answered at all is given up.
	probeSilence = 2
	// knockTimeout is the wait for each knock: a device that is there answers
	// well within it.
	knockTimeout = 1500 * time.Millisecond
	probePause   = 200 * time.Millisecond
)

// Knock is a register some other model has. Many devices do not answer at all
// for a register they do not have, SRNE inverters among them, so silence to
// one profile does not mean that nothing is there.
type Knock struct {
	Table          registers.Table
	Address, Count uint16
}

// ProbeResult is what a test of a device found.
type ProbeResult struct {
	// Values are the points read.
	Values []registers.DecodedValue
	// Read counts the ranges read, and Failures holds the errors of the
	// others.
	Read     int
	Failures []*ReadError
	// Alive reports that a device silent to every request of the profile
	// answered a knock: it is there, but of another model.
	Alive bool
}

// Probe connects b with settings that need not be those it runs with, and
// reads what a poll of drv first reads; drv may be nil to try the connection
// alone. When the device is silent to all of it, knocks tell whether it is
// there. The bus is held for the whole test, so its devices wait, and
// connects with its own settings again at the next request. Once ctx is done no
// further request is sent, and the error is that of ctx.
func (b *Bus) Probe(ctx context.Context, serial config.SerialConfig, slave uint8, drv driver.Driver, knocks []Knock) (ProbeResult, error) {
	serial.Timeout.Duration = min(serial.Timeout.Duration, probeTimeout)
	target := link{Serial: serial, SlaveID: slave, Protocol: driver.ProtocolOf(drv), Pause: driver.RequestPauseOf(drv)}
	s := &Service{bus: b, stopped: ctx.Err}

	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return ProbeResult{}, err
	}
	// A serial port or a gateway may take one connection only, so the one in
	// use goes first.
	b.closeLocked()
	defer b.closeLocked()
	if _, err := b.clientLocked(serial, slave, target.Protocol); err != nil {
		return ProbeResult{}, &ReadError{NotConnected, err}
	}
	if drv == nil {
		b.closeLocked()
		if err := checkGatewayRoom(serial); err != nil {
			return ProbeResult{}, &ReadError{NotConnected, err}
		}
		return ProbeResult{}, nil
	}

	plan := driver.ReadPlan(drv, registers.GroupFast)
	if len(plan) == 0 {
		plan = driver.ReadPlan(drv, registers.GroupSlow)
	}
	if len(plan) == 0 {
		return ProbeResult{}, errors.New("the profile reads nothing")
	}
	var result ProbeResult
	silent := 0
	for i, r := range plan[:min(len(plan), probeReads)] {
		if i > 0 {
			time.Sleep(probePause)
		}
		words, err := s.readRangeLocked(target, r.Table, r.Start, r.Count)
		if err := ctx.Err(); err != nil {
			return ProbeResult{}, err
		}
		if shouldReopenPerRange(target) {
			b.closeLocked()
		}
		var failure *ReadError
		if errors.As(err, &failure) {
			if errors.Is(err, ErrGatewayFull) {
				return ProbeResult{}, &ReadError{NotConnected, err}
			}
			if r.Optional && isAbsence(err) {
				continue
			}
			result.Failures = append(result.Failures, failure)
			if failure.Failure == NoAnswer || failure.Failure == NotConnected {
				silent++
			}
			if silent == len(result.Failures) && silent >= probeSilence && result.Read == 0 {
				break
			}
			continue
		}
		result.Read++
		result.Values = append(result.Values, decodeRange(r, words)...)
	}
	if result.Read == 0 && silent == len(result.Failures) && !target.Protocol.Linked() {
		result.Alive = b.knockLocked(ctx, target, knocks)
	}
	return result, ctx.Err()
}

// knockLocked reports whether the device answers any of the knocks, be it
// with a refusal.
func (b *Bus) knockLocked(ctx context.Context, target link, knocks []Knock) bool {
	serial := target.Serial
	serial.Timeout.Duration = min(serial.Timeout.Duration, knockTimeout)
	for _, k := range knocks {
		time.Sleep(probePause)
		if ctx.Err() != nil {
			return false
		}
		// A new connection each time: an answer that comes late must not be
		// taken for that of the next request.
		b.closeLocked()
		client, err := b.clientLocked(serial, target.SlaveID, driver.ProtocolModbus)
		if err != nil {
			return false
		}
		client = b.pacedLocked(client, target.Pause)
		if _, err = readTable(client, k.Table, k.Address, k.Count); err == nil || readFailure(err) != NoAnswer {
			return true
		}
	}
	return false
}

// decodeRange returns the points of r that its words give a value for.
func decodeRange(r registers.ReadRange, words []uint16) []registers.DecodedValue {
	now := time.Now()
	var values []registers.DecodedValue
	for _, reg := range r.Registers {
		from := int(reg.Address - r.Start)
		to := from + int(reg.Count)
		if to > len(words) {
			continue
		}
		if value, err := reg.Decode(words[from:to], now); err == nil {
			values = append(values, value)
		}
	}
	return values
}
