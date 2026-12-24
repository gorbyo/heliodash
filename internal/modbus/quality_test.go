// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/linkquality"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestPollsAndWritesAreCounted(t *testing.T) {
	t.Parallel()
	const current = 0xE205
	device := &lossyServer{regs: map[uint16]uint16{current: 1000}, drop: map[uint16]bool{current: true}, writes: map[uint16]int{}}
	service := retryService(t, device.serve(t))
	quality := &linkquality.Device{}
	service.CountLink(quality)

	service.pollGroup(registers.GroupFast)
	total, _ := linkquality.Total(quality.Hours(time.Now()))
	if total.Reads == 0 || total.Answers != total.Reads || total.AnswerTime <= 0 || total.Recovered+total.Lost != 0 {
		t.Fatalf("a good poll: %+v", total)
	}
	if err := service.WriteRegister("mains_charge_current_limit", 80.0); err != nil {
		t.Fatal(err)
	}
	after, _ := linkquality.Total(quality.Hours(time.Now()))
	if after.Writes != 1 || after.Rewrites != 1 || after.Reads != total.Reads {
		t.Errorf("a write sent twice: %+v", after)
	}
}

func TestAPollWithoutConnectionLosesEveryRange(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := "tcp://" + listener.Addr().String()
	good := retryService(t, (&lossyServer{regs: map[uint16]uint16{}}).serve(t))
	listener.Close()
	count := func(service *Service) linkquality.Counts {
		quality := &linkquality.Device{}
		service.CountLink(quality)
		service.pollGroup(registers.GroupFast)
		total, _ := linkquality.Total(quality.Hours(time.Now()))
		return total
	}
	want := count(good).Reads
	got := count(retryService(t, port))
	if got.Reads != want || got.Lost != want || got.Connection != want {
		t.Errorf("%+v, want %d reads lost", got, want)
	}
}

func TestLinkCause(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want linkquality.Cause
	}{
		{&gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeIllegalDataAddress}, linkquality.Refused},
		{&gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeGatewayTargetDeviceFailedToRespond}, linkquality.Timeout},
		{&net.OpError{Op: "read", Err: timeoutError{}}, linkquality.Timeout},
		{errors.New("serial: timeout"), linkquality.Timeout},
		{errBLETimeout, linkquality.Timeout},
		{errBLEDisconnected, linkquality.Connection},
		{fmt.Errorf("read: %w", io.EOF), linkquality.Connection},
		{notConnectedError{&net.OpError{Op: "dial", Err: timeoutError{}}}, linkquality.Connection},
		{errors.New("modbus: response crc 1 does not match expected 2"), linkquality.Garbled},
	} {
		if got := linkCause(tc.err); got != tc.want {
			t.Errorf("%v: %s, want %s", tc.err, got, tc.want)
		}
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }
