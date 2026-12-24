// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package diagnostics

import (
	"bytes"
	"strings"
	"sync"
)

const (
	logLines      = 300
	maxLineLength = 500
)

// logPrefixes begin the lines that go into a report, after the date and
// time: what tells of the devices and the services. Others, such as changes
// of the configuration, may name what a report leaves out.
var logPrefixes = []string{
	"automatic clock sync", "battery counter", "charge before outage", "device ", "device log",
	"grid: ", "history", "inverter clock", "modbus ", "mqtt client",
	"night charge", "running as", "storm charge", "watchdog",
}

// Log keeps the last lines written to the standard logger that a report may
// show. It is an io.Writer for log.SetOutput.
type Log struct {
	mu    sync.Mutex
	lines []string
	next  int
}

func (l *Log) Write(p []byte) (int, error) {
	for line := range bytes.Lines(p) {
		if text := strings.TrimRight(string(line), "\r\n"); wanted(text) {
			l.add(text)
		}
	}
	return len(p), nil
}

func (l *Log) add(line string) {
	if len(line) > maxLineLength {
		line = strings.ToValidUTF8(line[:maxLineLength], "") + "…"
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.lines) < logLines {
		l.lines = append(l.lines, line)
		return
	}
	l.lines[l.next] = line
	l.next = (l.next + 1) % logLines
}

// Lines returns the kept lines, the oldest first. A nil Log has none.
func (l *Log) Lines() []string {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return append(append([]string{}, l.lines[l.next:]...), l.lines[:l.next]...)
}

// wanted reports whether a line of the standard logger may be shown.
func wanted(line string) bool {
	// The date and the time come first: 2026/12/24 10:00:00.
	parts := strings.SplitN(line, " ", 3)
	if len(parts) != 3 {
		return false
	}
	for _, prefix := range logPrefixes {
		if strings.HasPrefix(parts[2], prefix) {
			return true
		}
	}
	return false
}
