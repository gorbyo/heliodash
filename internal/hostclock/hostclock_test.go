// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package hostclock

import (
	"strings"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	cases := []struct {
		name   string
		status Status
		want   string
	}{
		{"synced", Status{Supported: true, Synced: true, MaxError: 2 * time.Second}, ""},
		{"unsupported", Status{}, "cannot be read"},
		{"unsynced", Status{Supported: true, MaxError: time.Second}, "not synchronised"},
		{"stale", Status{Supported: true, Synced: true, MaxError: 12 * time.Second}, "error bound"},
	}
	for _, tc := range cases {
		err := Check(tc.status, 10*time.Second)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: %v", tc.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
}
