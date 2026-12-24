// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"testing"
	"time"
)

func TestDeviceLinks(t *testing.T) {
	const silence = 5 * time.Minute
	start := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	var links deviceLinks
	links.resume(map[string]time.Time{"stalled": at(-2)})

	for _, step := range []struct {
		name          string
		id            string
		answered      time.Time
		now           time.Time
		online, known bool
	}{
		{"not asked yet", "new", time.Time{}, at(0), false, false},
		{"first answer", "new", at(1), at(1), true, true},
		{"a short silence", "new", at(1), at(6), true, true},
		{"its state starts anew", "new", time.Time{}, at(6), true, true},
		{"a long silence", "new", at(1), at(7), false, true},
		{"answers again", "new", at(8), at(8), true, true},
		{"never answers, at first", "dead", time.Time{}, at(0), false, false},
		{"never answers", "dead", time.Time{}, at(6), false, true},
		{"silent since before the restart", "stalled", time.Time{}, at(2), false, false},
		{"that silence is long enough", "stalled", time.Time{}, at(4), false, true},
	} {
		online, known := links.online(step.id, step.answered, silence, step.now)
		if online != step.online || known != step.known {
			t.Errorf("%s: online %t, known %t; want %t, %t", step.name, online, known, step.online, step.known)
		}
	}
}
