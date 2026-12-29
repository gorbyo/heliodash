// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"testing"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/registers"
)

func TestOptionalReads(t *testing.T) {
	refused := &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeIllegalDataAddress}
	busy := &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeServerDeviceBusy}
	now := time.Unix(1000, 0)
	optional := registers.ReadRange{Start: 1, Optional: true}

	var o optionalReads
	o.follow(nil)
	if o.absent(registers.ReadRange{Start: 9}, refused, now) {
		t.Error("a point that is not optional counts as absent")
	}
	if o.absent(optional, busy, now) || o.absent(optional, errors.New("timeout"), now) {
		t.Error("a device that is busy or silent counts as without the point")
	}
	if !o.absent(optional, refused, now) || !o.skip(optional, now.Add(time.Minute)) || o.skip(optional, now.Add(absentRetry)) {
		t.Error("a refused range must be left alone for a while, not for ever")
	}
	if o.absent(optional, nil, now) || o.skip(optional, now) || o.absent(optional, refused, now) {
		t.Error("once answered, a refusal is an error")
	}
}
