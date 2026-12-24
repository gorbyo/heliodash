// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package ahcounter

import (
	"strings"
	"testing"
)

func TestRestoredCountIsApproximate(t *testing.T) {
	data, err := Restored([]byte("version: 1\nah: 400\ncapacity_ah: 900\napproximate: false\nclean: true\n"))
	if err != nil || !strings.Contains(string(data), "approximate: true") || !strings.Contains(string(data), "ah: 400") {
		t.Errorf("%s, %v", data, err)
	}
	for _, bad := range []string{"version: 2\n", "ah: [", "version: 1\nah: .nan\n"} {
		if _, err := Restored([]byte(bad)); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}
