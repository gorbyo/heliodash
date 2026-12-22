// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

// Package hostclock tells whether the host clock is kept by NTP, as the
// kernel reports it, so that HelioDash does not pass a wrong time on to the
// devices.
package hostclock

import (
	"fmt"
	"time"
)

// Status is the kernel's view of the host clock.
type Status struct {
	// Synced is set when an NTP client keeps the clock: the kernel's clock
	// is not marked unsynchronised.
	Synced bool
	// MaxError is the kernel's bound on the clock's error. It grows by half
	// a millisecond a second after the last NTP update, and the kernel marks
	// the clock unsynchronised once it passes 16 seconds.
	MaxError time.Duration
	// Supported is false where the kernel cannot be asked, as outside Linux.
	Supported bool
}

// Read returns the kernel's view of the host clock.
func Read() (Status, error) { return read() }

// Check returns nil when the host clock is synchronised by NTP with an
// error bound below maxError, else the reason it may not be trusted.
func Check(status Status, maxError time.Duration) error {
	switch {
	case !status.Supported:
		return fmt.Errorf("the host clock's NTP state cannot be read on this system")
	case !status.Synced:
		return fmt.Errorf("the host clock is not synchronised by NTP")
	case status.MaxError > maxError:
		return fmt.Errorf("the host clock's error bound is %s, more than %s: the last NTP update is too old", status.MaxError.Round(time.Millisecond), maxError)
	}
	return nil
}
