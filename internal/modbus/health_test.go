// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbus

import (
	"testing"
	"time"
)

func TestPollHealthLogsOnlyChanges(t *testing.T) {
	start := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	timeout := []string{"0x0100/32: i/o timeout"}
	steps := []struct {
		after   time.Duration
		outcome string
		errs    []string
		want    string
	}{
		{0, pollConnected, nil, "answering"},
		{15 * time.Second, pollConnected, nil, ""},
		{30 * time.Second, pollDegraded, timeout, "answering in part: 0x0100/32: i/o timeout"},
		{45 * time.Second, pollDegraded, timeout, ""},
		{60 * time.Second, pollConnected, nil, "answering in full again"},
		{75 * time.Second, pollError, []string{"a", "b", "c"}, "stopped answering: a (and 2 more)"},
		{90 * time.Second, pollError, []string{"a"}, ""},
		{3*time.Minute + 15*time.Second, pollConnected, nil, "answering again after 2m0s"},
		{4 * time.Minute, pollError, timeout, "stopped answering: 0x0100/32: i/o timeout"},
		{5 * time.Minute, pollDegraded, timeout, "answering in part again after 1m0s: 0x0100/32: i/o timeout"},
		{6 * time.Minute, pollError, nil, "stopped answering: no error reported"},
	}

	var h pollHealth
	for i, step := range steps {
		got := h.observe(start.Add(step.after), step.outcome, step.errs, false)
		if got != step.want {
			t.Errorf("step %d (%s): got %q, want %q", i, step.outcome, got, step.want)
		}
	}
}

func TestPollHealthFirstOutcome(t *testing.T) {
	now := time.Now()
	cases := []struct {
		outcome string
		quiet   bool
		want    string
	}{
		{pollConnected, false, "answering"},
		{pollConnected, true, ""},
		{pollDegraded, true, "answering in part: x"},
		{pollError, true, "not answering: x"},
	}
	for _, c := range cases {
		var h pollHealth
		if got := h.observe(now, c.outcome, []string{"x"}, c.quiet); got != c.want {
			t.Errorf("%s quiet=%v: got %q, want %q", c.outcome, c.quiet, got, c.want)
		}
	}
}

func TestDescribeLink(t *testing.T) {
	if got := describeLink("main", " /dev/ttyUSB0 "); got != "bus main (/dev/ttyUSB0)" {
		t.Errorf("got %q", got)
	}
	if got := describeLink("main", ""); got != "bus main" {
		t.Errorf("got %q", got)
	}
}
