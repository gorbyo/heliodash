// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"bytes"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/pi30"
)

// serveHID is an inverter at the other end of a HID device: it gets reports of
// nine bytes, a zero first, and answers in reports of eight.
func serveHID(t *testing.T, conn net.Conn) {
	var request []byte
	report := make([]byte, 1+hidReport)
	for {
		n, err := conn.Read(report)
		if err != nil {
			return
		}
		if n != len(report) || report[0] != 0 {
			t.Errorf("a report of %d bytes: % X", n, report[:n])
			return
		}
		request = append(request, report[1:]...)
		end := bytes.IndexByte(request, '\r')
		if end < 0 {
			continue
		}
		for _, b := range request[end+1:] {
			if b != 0 {
				t.Errorf("after the end of the request: % X", request[end+1:])
			}
		}
		for command, text := range axpertAnswers() {
			if string(request[:end+1]) != string(pi30.Request(command)) {
				continue
			}
			for answer := pi30Frame(text); len(answer) > 0; {
				piece := make([]byte, hidReport)
				answer = answer[copy(piece, answer):]
				_, _ = conn.Write(piece)
			}
		}
		request = nil
	}
}

func TestPI30OverHID(t *testing.T) {
	t.Parallel()
	ours, theirs := net.Pipe()
	go serveHID(t, theirs)
	line := &rawLine{hidLine{ours}, time.Second}
	view := &registerView{line: line, source: pi30Inverter{line}}
	defer view.Close()
	client := gomodbus.NewClient(view)

	for range 2 { // the zeros after an answer must not harm the next
		for address, want := range map[uint16]uint16{
			pi30.RegisterGridVoltage: 2304, pi30.RegisterBulkVoltage: 564, pi30.RegisterMode: 'L', pi30.RegisterWarningsLow: 1 << 5,
		} {
			words, err := client.ReadHoldingRegisters(address, 1)
			if err != nil || binary.BigEndian.Uint16(words) != want {
				t.Errorf("0x%04X: % X, %v; want %d", address, words, err, want)
			}
		}
	}
}

func TestIsHIDPort(t *testing.T) {
	dir := t.TempDir()
	device, link := filepath.Join(dir, "hidraw3"), filepath.Join(dir, "voltronic")
	if err := os.WriteFile(device, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(device, link); err != nil {
		t.Fatal(err)
	}
	for port, want := range map[string]bool{
		device: true, link: true, "/dev/hidraw99": true, "/dev/ttyUSB0": false, dir: false,
	} {
		if got := isHIDPort(port); got != want {
			t.Errorf("%s: %v, want %v", port, got, want)
		}
	}
}

// A terminal is a device file that Linux lets wait, like a HID one.
func TestHIDReadTimesOut(t *testing.T) {
	line, err := openHIDLine("/dev/ptmx")
	if err != nil {
		t.Skip(err)
	}
	defer line.Close()
	start := time.Now()
	if n, err := line.Read(make([]byte, hidReport)); n != 0 || !isPause(err) || time.Since(start) > time.Second {
		t.Errorf("read %d bytes, %v, in %s", n, err, time.Since(start))
	}
}

func TestHIDNeedsADevice(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "hidraw0")
	if err := os.WriteFile(plain, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, port := range []string{"/dev/hidraw99", plain} {
		cfg := config.DefaultSerial()
		cfg.Port = port
		if _, err := openProtocol(cfg, 1, driver.ProtocolPI30); err == nil || !strings.Contains(err.Error(), "USB HID") {
			t.Errorf("%s: error = %v", port, err)
		}
	}
}
