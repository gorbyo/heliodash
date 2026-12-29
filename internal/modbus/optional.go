// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// absentRetry is how long a range the device does not have is left alone.
const absentRetry = time.Hour

// optionalReads follows the ranges of optional points: a device that refuses
// one from the start does not have it, which is no fault. Once a range was
// answered, a refusal is an error like any other.
type optionalReads struct {
	// drv is the driver the ranges belong to.
	drv      driver.Driver
	answered map[rangeKey]bool
	askAgain map[rangeKey]time.Time
}

type rangeKey struct {
	table registers.Table
	start uint16
}

func keyOf(r registers.ReadRange) rangeKey { return rangeKey{r.Table, r.Start} }

// follow forgets everything when the device has got another driver.
func (o *optionalReads) follow(drv driver.Driver) {
	if o.drv != drv || o.answered == nil {
		*o = optionalReads{drv: drv, answered: map[rangeKey]bool{}, askAgain: map[rangeKey]time.Time{}}
	}
}

// skip reports whether r is known to be absent and not yet to be asked again.
func (o *optionalReads) skip(r registers.ReadRange, now time.Time) bool {
	return now.Before(o.askAgain[keyOf(r)])
}

// absent takes in the outcome of a read of r and reports whether it means
// that the device does not have the range.
func (o *optionalReads) absent(r registers.ReadRange, err error, now time.Time) bool {
	key := keyOf(r)
	if err == nil {
		o.answered[key] = true
		delete(o.askAgain, key)
		return false
	}
	if !r.Optional || o.answered[key] || !isAbsence(err) {
		return false
	}
	o.askAgain[key] = now.Add(absentRetry)
	return true
}

// isAbsence reports whether err is the refusal of a device that does not have
// what was asked for.
func isAbsence(err error) bool {
	var refusal *gomodbus.ModbusError
	if !errors.As(err, &refusal) {
		return false
	}
	failure := readFailure(err)
	return failure == NoRegister || failure == NoTable
}

func pointIDs(r registers.ReadRange) []string {
	ids := make([]string, len(r.Registers))
	for i, reg := range r.Registers {
		ids[i] = reg.ID
	}
	return ids
}
