// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// hidReport is the size of the reports in which the USB port of a Voltronic
// inverter carries the bytes of the RS232 one.
const hidReport = 8

// isHIDPort reports whether port is a HID device of Linux (hidraw), itself or
// behind a link, as a udev rule makes one.
func isHIDPort(port string) bool {
	if target, err := filepath.EvalSymlinks(port); err == nil {
		port = target
	}
	return strings.HasPrefix(filepath.Base(port), "hidraw")
}

// deadlineFile is a file whose reads can be cut short.
type deadlineFile interface {
	io.ReadWriteCloser
	SetReadDeadline(time.Time) error
}

// hidLine carries bytes over a HID device.
type hidLine struct{ file deadlineFile }

// openHIDLine opens port and checks that a read of it can time out, without
// which a silent inverter would hold the bus for ever.
func openHIDLine(port string) (hidLine, error) {
	file, err := os.OpenFile(port, os.O_RDWR, 0)
	if err != nil {
		return hidLine{}, fmt.Errorf("connect USB HID: %w", err)
	}
	if err := file.SetReadDeadline(time.Time{}); err != nil {
		file.Close()
		return hidLine{}, fmt.Errorf("connect USB HID %s: %w", port, err)
	}
	return hidLine{file}, nil
}

func (l hidLine) Close() error { return l.file.Close() }

// Read returns what one report holds. An inverter fills up the last report of
// an answer with zeros, which the protocol passes over.
func (l hidLine) Read(p []byte) (int, error) {
	if err := l.file.SetReadDeadline(time.Now().Add(linePiece)); err != nil {
		return 0, err
	}
	return l.file.Read(p)
}

// Write sends p in reports, the last one filled up with zeros. Linux wants the
// number of the report before each, 0 where a device has no numbers
// (Documentation/hid/hidraw.rst).
func (l hidLine) Write(p []byte) (int, error) {
	for sent := 0; sent < len(p); {
		report := make([]byte, 1+hidReport)
		n := copy(report[1:], p[sent:])
		if _, err := l.file.Write(report); err != nil {
			return sent, err
		}
		sent += n
	}
	return len(p), nil
}
