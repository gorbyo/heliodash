// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package diagnostics

import (
	"reflect"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/linkquality"
)

func TestLinkLines(t *testing.T) {
	at := time.Date(2026, 12, 24, 21, 0, 0, 0, time.Local)
	got := linkLines([]linkquality.Hour{
		{Start: at, Counts: linkquality.Counts{Reads: 200, Recovered: 1, Lost: 1, Timeouts: 2, Answers: 199, AnswerTime: 199 * 45 * time.Millisecond, Slowest: 320 * time.Millisecond}},
		{Start: at.Add(time.Hour), Counts: linkquality.Counts{Writes: 1}},
	})
	want := []string{
		"since 2026-12-24 21:00:00 99.0% reads=200 recovered=1 lost=1 timeout=2 writes=1 answer=45ms slowest=320ms",
		"21:00 99.0% reads=200 recovered=1 lost=1 timeout=2 answer=45ms slowest=320ms",
		"22:00 writes=1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if linkLines(nil) != nil {
		t.Error("lines without counts")
	}
}
