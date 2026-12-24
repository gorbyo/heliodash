// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"testing"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/registers"
)

// answers replays one answer per read; nil stands for the registers 1, 2, ….
type answers struct {
	gomodbus.Client
	errs  []error
	reads []uint16
}

func (c *answers) ReadHoldingRegisters(_, quantity uint16) ([]byte, error) {
	err := c.errs[len(c.reads)]
	c.reads = append(c.reads, quantity)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, 0, 2*quantity)
	for i := range quantity {
		payload = append(payload, 0, byte(i+1))
	}
	return payload, nil
}

func TestReadRangeSortsFailures(t *testing.T) {
	refusal := func(code byte) error { return &gomodbus.ModbusError{FunctionCode: 3, ExceptionCode: code} }
	for _, tc := range []struct {
		name  string
		err   error
		want  ReadFailure
		reads int
	}{
		{"read", nil, "", 1},
		{"no function", refusal(1), NoTable, 1},
		{"no address", refusal(2), NoRegister, 1},
		{"too many", refusal(3), NoRegister, 1},
		{"busy", refusal(6), Refused, 1},
	} {
		client := &answers{errs: []error{tc.err}}
		cfg := link{Serial: config.DefaultSerial(), SlaveID: 1}
		bus := &Bus{client: client, setSlave: func(byte) {}, key: serialKey(cfg.Serial)}
		s := &Service{bus: bus}
		words, err := s.readRangeLocked(cfg, registers.TableHolding, 0x100, 2)
		var failure *ReadError
		if tc.want == "" {
			if err != nil || len(words) != 2 || words[1] != 2 {
				t.Errorf("%s: %v, %v", tc.name, words, err)
			}
		} else if !errors.As(err, &failure) || failure.Failure != tc.want {
			t.Errorf("%s: %v, want %s", tc.name, err, tc.want)
		}
		if len(client.reads) != tc.reads {
			t.Errorf("%s: read %d times, want %d", tc.name, len(client.reads), tc.reads)
		}
		if bus.client == nil {
			t.Errorf("%s: an answered request closed the connection", tc.name)
		}
	}
}

func TestReadRangeWithoutAnswer(t *testing.T) {
	// The second attempt opens the port anew, which is not there.
	serial := config.DefaultSerial()
	serial.Port, serial.Timeout = "/dev/heliodash-none", config.Duration{Duration: time.Millisecond}
	cfg := link{Serial: serial, SlaveID: 1}
	client := &answers{errs: []error{errors.New("timeout")}}
	s := &Service{bus: &Bus{client: client, setSlave: func(byte) {}, key: serialKey(serial)}}
	_, err := s.readRangeLocked(cfg, registers.TableHolding, 0x100, 1)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Failure != NotConnected || len(client.reads) != 1 {
		t.Errorf("%v after %d reads", err, len(client.reads))
	}
	if got := readFailure(errors.New("i/o timeout")); got != NoAnswer {
		t.Errorf("a timeout is %s", got)
	}
}
