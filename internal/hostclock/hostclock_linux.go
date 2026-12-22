// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package hostclock

import (
	"time"

	"golang.org/x/sys/unix"
)

// read asks the kernel with adjtimex, which with no modes set only reads and
// needs no privilege; container seccomp profiles allow it.
func read() (Status, error) {
	var tx unix.Timex
	state, err := unix.Adjtimex(&tx)
	if err != nil {
		return Status{}, err
	}
	return fromTimex(state, tx.Status, int64(tx.Maxerror)), nil
}

func fromTimex(state int, status int32, maxErrorMicros int64) Status {
	return Status{
		Supported: true,
		Synced:    state != unix.TIME_ERROR && status&unix.STA_UNSYNC == 0,
		MaxError:  time.Duration(maxErrorMicros) * time.Microsecond,
	}
}
