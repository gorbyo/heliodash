// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package hostclock

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestFromTimex(t *testing.T) {
	// The Orange Pi under DietPi, whose timesyncd stops after each hourly
	// sync: synced, with the error bound grown to 3.7 s.
	got := fromTimex(unix.TIME_OK, 0x6001, 3_700_000)
	if !got.Synced || got.MaxError != 3700*time.Millisecond {
		t.Errorf("got %+v", got)
	}
	if fromTimex(unix.TIME_OK, unix.STA_UNSYNC, 0).Synced {
		t.Error("STA_UNSYNC read as synced")
	}
	if fromTimex(unix.TIME_ERROR, 0, 0).Synced {
		t.Error("TIME_ERROR read as synced")
	}
}
