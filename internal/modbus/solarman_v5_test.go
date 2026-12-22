// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbus

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	gomodbus "github.com/goburrow/modbus"
)

const testLoggerSerial = 2712345678

// v5ResponseFrame builds a frame of the logger with the given control code
// and sequence, carrying rtu after a response prefix.
func v5ResponseFrame(control uint16, sequence byte, rtu []byte) []byte {
	payloadLen := v5ResponsePrefix + len(rtu)
	frame := make([]byte, v5HeaderSize+payloadLen+v5TrailerSize)
	frame[0] = v5Start
	binary.LittleEndian.PutUint16(frame[1:], uint16(payloadLen))
	binary.LittleEndian.PutUint16(frame[3:], control)
	frame[5] = sequence
	frame[6] = 0x01
	binary.LittleEndian.PutUint32(frame[7:], testLoggerSerial)
	frame[v5HeaderSize] = 0x02
	frame[v5HeaderSize+1] = 0x01
	copy(frame[v5HeaderSize+v5ResponsePrefix:], rtu)
	frame[len(frame)-2] = v5Checksum(frame)
	frame[len(frame)-1] = v5End
	return frame
}

func rtuWithCRC(body ...byte) []byte {
	frame := append(body, 0, 0)
	appendCRC(frame)
	return frame
}

// fakeLogger accepts one connection, reads one request, checks it and
// answers with what reply builds from the request's sequence number.
func fakeLogger(t *testing.T, wantRTU []byte, reply func(sequence byte) []byte) (string, <-chan error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	t.Cleanup(func() { listener.Close() })

	errs := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			errs <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

		request, err := readV5Frame(conn)
		if err != nil {
			errs <- err
			return
		}
		if got := binary.LittleEndian.Uint16(request[3:]); got != v5ControlRequest {
			errs <- fmt.Errorf("control = 0x%04X, want 0x%04X", got, v5ControlRequest)
			return
		}
		if got := binary.LittleEndian.Uint32(request[7:]); got != testLoggerSerial {
			errs <- fmt.Errorf("logger serial = %d, want %d", got, testLoggerSerial)
			return
		}
		if got := request[v5HeaderSize]; got != 0x02 {
			errs <- fmt.Errorf("frame type = 0x%02X, want 0x02", got)
			return
		}
		rtu := request[v5HeaderSize+v5RequestPrefix : len(request)-v5TrailerSize]
		if !bytes.Equal(rtu, wantRTU) {
			errs <- fmt.Errorf("rtu = % X, want % X", rtu, wantRTU)
			return
		}
		_, err = conn.Write(reply(request[5]))
		errs <- err
	}()
	return listener.Addr().String(), errs
}

func TestSolarmanV5ReadHoldingRegisters(t *testing.T) {
	t.Parallel()

	address, errs := fakeLogger(t, rtuWithCRC(1, 3, 0x01, 0x00, 0, 2), func(sequence byte) []byte {
		var out []byte
		// A heartbeat and a late answer to an earlier request come first.
		out = append(out, v5ResponseFrame(0x4710, 0, []byte{0})...)
		out = append(out, v5ResponseFrame(v5ControlResponse, sequence-1, rtuWithCRC(1, 3, 4, 9, 9, 9, 9))...)
		// The answer is padded with two bytes, as some loggers do.
		padded := append(rtuWithCRC(1, 3, 4, 0, 42, 0, 7), 0, 0)
		return append(out, v5ResponseFrame(v5ControlResponse, sequence, padded)...)
	})

	handler := newSolarmanV5ClientHandler(address, testLoggerSerial, 1, time.Second)
	defer handler.Close()
	result, err := gomodbus.NewClient(handler).ReadHoldingRegisters(0x0100, 2)
	if err != nil {
		t.Fatalf("ReadHoldingRegisters() error = %v", err)
	}
	if want := []byte{0, 42, 0, 7}; !bytes.Equal(result, want) {
		t.Fatalf("ReadHoldingRegisters() = % X, want % X", result, want)
	}
	if err := <-errs; err != nil {
		t.Fatalf("logger error = %v", err)
	}
}

func TestSolarmanV5Exception(t *testing.T) {
	t.Parallel()

	address, errs := fakeLogger(t, rtuWithCRC(1, 3, 0x01, 0x00, 0, 1), func(sequence byte) []byte {
		return v5ResponseFrame(v5ControlResponse, sequence, rtuWithCRC(1, 0x83, 2))
	})

	handler := newSolarmanV5ClientHandler(address, testLoggerSerial, 1, time.Second)
	defer handler.Close()
	_, err := gomodbus.NewClient(handler).ReadHoldingRegisters(0x0100, 1)
	var modbusErr *gomodbus.ModbusError
	if !errors.As(err, &modbusErr) || modbusErr.ExceptionCode != 2 {
		t.Fatalf("ReadHoldingRegisters() error = %v, want exception 2", err)
	}
	if err := <-errs; err != nil {
		t.Fatalf("logger error = %v", err)
	}
}

func TestSolarmanV5NoModbusResponse(t *testing.T) {
	t.Parallel()

	address, errs := fakeLogger(t, rtuWithCRC(1, 3, 0x01, 0x00, 0, 1), func(sequence byte) []byte {
		return v5ResponseFrame(v5ControlResponse, sequence, nil)
	})

	handler := newSolarmanV5ClientHandler(address, testLoggerSerial, 1, time.Second)
	defer handler.Close()
	if _, err := gomodbus.NewClient(handler).ReadHoldingRegisters(0x0100, 1); !errors.Is(err, errV5NoModbusResponse) {
		t.Fatalf("ReadHoldingRegisters() error = %v, want %v", err, errV5NoModbusResponse)
	}
	if err := <-errs; err != nil {
		t.Fatalf("logger error = %v", err)
	}
}

func TestReadV5FrameRejectsBadChecksum(t *testing.T) {
	t.Parallel()

	frame := v5ResponseFrame(v5ControlResponse, 1, rtuWithCRC(1, 3, 2, 0, 1))
	frame[len(frame)-2]++
	if _, err := readV5Frame(bytes.NewReader(frame)); err == nil {
		t.Fatal("readV5Frame() error = nil, want a checksum error")
	}
}

// TestEncodeV5Request checks a request laid out by hand from the protocol:
// logger 1234567890, sequence 0x01, reading one holding register at 0x0100
// of slave 1.
func TestEncodeV5Request(t *testing.T) {
	t.Parallel()

	got := encodeV5Request(rtuWithCRC(1, 3, 0x01, 0x00, 0, 1), 0x01, 1234567890)
	want := []byte{
		0xA5, 0x17, 0x00, 0x10, 0x45, 0x01, 0x00, 0xD2, 0x02, 0x96, 0x49,
		0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x01, 0x03, 0x01, 0x00, 0x00, 0x01, 0x85, 0xF6,
	}
	want = append(want, 0, v5End)
	want[len(want)-2] = v5Checksum(want)
	if !bytes.Equal(got, want) {
		t.Fatalf("encodeV5Request() = % X\nwant                % X", got, want)
	}
}
