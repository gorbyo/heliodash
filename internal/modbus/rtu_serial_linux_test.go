// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	gomodbus "github.com/goburrow/modbus"
	"golang.org/x/sys/unix"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/linkquality"
)

// openTestLine returns the device's end of a pseudo-terminal and the path of
// the serial port at the other end.
func openTestLine(t *testing.T) (*os.File, string) {
	t.Helper()
	device, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminals here: %v", err)
	}
	t.Cleanup(func() { _ = device.Close() })
	if err := unix.IoctlSetPointerInt(int(device.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatalf("unlock the pseudo-terminal: %v", err)
	}
	number, err := unix.IoctlGetInt(int(device.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatalf("number of the pseudo-terminal: %v", err)
	}
	return device, fmt.Sprintf("/dev/pts/%d", number)
}

func openTestSerial(t *testing.T, port string, timeout time.Duration) gomodbus.Client {
	t.Helper()
	conn, err := openConnection(config.SerialConfig{
		Port:     port,
		BaudRate: 9600, DataBits: 8, StopBits: 1, Parity: "N",
		Timeout: config.Duration{Duration: timeout},
	}, 1)
	if err != nil {
		t.Fatalf("openConnection() error = %v", err)
	}
	t.Cleanup(func() { _ = conn.handler.Close() })
	return conn.client
}

// answerInParts takes one request and sends the frame of body in two parts,
// the first of size bytes, late enough for the reader to be waiting.
func answerInParts(device *os.File, body []byte, size int) <-chan error {
	done := make(chan error, 1)
	go func() {
		if _, err := io.ReadFull(device, make([]byte, 8)); err != nil {
			done <- err
			return
		}
		frame := append(bytes.Clone(body), 0, 0)
		appendCRC(frame)
		time.Sleep(100 * time.Millisecond)
		_, err := device.Write(frame[:size])
		time.Sleep(50 * time.Millisecond)
		if err == nil {
			_, err = device.Write(frame[size:])
		}
		done <- err
	}()
	return done
}

func TestRTUSerialReadsAnswerInParts(t *testing.T) {
	device, port := openTestLine(t)
	client := openTestSerial(t, port, time.Second)
	sent := answerInParts(device, []byte{1, 3, 4, 0, 42, 0, 43}, 4)

	got, err := client.ReadHoldingRegisters(0x0100, 2)
	if err != nil {
		t.Fatalf("ReadHoldingRegisters() error = %v", err)
	}
	if want := []byte{0, 42, 0, 43}; !bytes.Equal(got, want) {
		t.Errorf("ReadHoldingRegisters() = % X, want % X", got, want)
	}
	if err := <-sent; err != nil {
		t.Errorf("device error = %v", err)
	}
}

func TestRTUSerialReadsRefusalInParts(t *testing.T) {
	device, port := openTestLine(t)
	client := openTestSerial(t, port, time.Second)
	sent := answerInParts(device, []byte{1, 0x83, gomodbus.ExceptionCodeIllegalDataAddress}, 4)

	_, err := client.ReadHoldingRegisters(0x0100, 1)
	var refusal *gomodbus.ModbusError
	if !errors.As(err, &refusal) || refusal.ExceptionCode != gomodbus.ExceptionCodeIllegalDataAddress {
		t.Errorf("ReadHoldingRegisters() error = %v, want the refusal of the address", err)
	}
	if got := readFailure(err); got != NoRegister {
		t.Errorf("readFailure() = %v, want %v", got, NoRegister)
	}
	if err := <-sent; err != nil {
		t.Errorf("device error = %v", err)
	}
}

// idlePort reads as an unplugged adapter does.
type idlePort struct{}

func (idlePort) Read([]byte) (int, error) { return 0, nil }

func TestSerialReaderEndsOnUnpluggedPort(t *testing.T) {
	_, err := readRTUResponse(serialReader{idlePort{}}, []byte{1, 3, 1, 0, 0, 1, 0, 0})
	if !errors.Is(err, io.EOF) {
		t.Errorf("readRTUResponse() error = %v, want %v", err, io.EOF)
	}
}

func TestRTUSerialRecoversAfterSilence(t *testing.T) {
	device, port := openTestLine(t)
	// The device's end fails while nobody has the port open, as between the
	// close after the silence and the next request.
	held, err := os.OpenFile(port, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	client := openTestSerial(t, port, 500*time.Millisecond)

	_, err = client.ReadHoldingRegisters(0x0100, 1)
	if got := linkCause(err); got != linkquality.Timeout {
		t.Fatalf("linkCause(%v) = %v, want %v", err, got, linkquality.Timeout)
	}
	if _, err := io.ReadFull(device, make([]byte, 8)); err != nil {
		t.Fatal(err)
	}

	sent := answerInParts(device, []byte{1, 3, 2, 0, 42}, 4)
	got, err := client.ReadHoldingRegisters(0x0100, 1)
	if err != nil || !bytes.Equal(got, []byte{0, 42}) {
		t.Errorf("ReadHoldingRegisters() = % X, %v", got, err)
	}
	if err := <-sent; err != nil {
		t.Errorf("device error = %v", err)
	}
}
