// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package linkquality

import (
	"path/filepath"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 24, 20, 30, 0, 0, time.UTC)

func TestReadsAreCountedByTheirFirstAttempt(t *testing.T) {
	a, b := Range{"holding", 0x100, 10}, Range{"holding", 0x200, 4}
	d := &Device{}
	for _, r := range []Read{
		{Range: a, Took: 40 * time.Millisecond},
		{Range: a, First: Timeout, Took: 80 * time.Millisecond},
		{Range: a, First: Garbled, Lost: true},
		{Range: b, First: Timeout, Lost: true}, // never answered yet: not the link
		{Range: b, First: Connection, Lost: true},
		{Range: b, First: Refused, Lost: true},
		{Range: b, Took: 30 * time.Millisecond},
		{Range: b, First: Timeout, Lost: true}, // it has answered since
	} {
		d.Read(start, r)
	}
	d.Write(start)
	d.Rewrite(start)
	got, since := Total(d.Hours(start))
	want := Counts{
		Reads: 7, Recovered: 1, Lost: 3, Timeouts: 2, Garbled: 1, Connection: 1, Refused: 1, Unsupported: 1,
		Answers: 3, AnswerTime: 150 * time.Millisecond, Slowest: 80 * time.Millisecond, Writes: 1, Rewrites: 1,
	}
	if got != want || !since.Equal(start) {
		t.Errorf("since %v: %+v\nwant %+v", since, got, want)
	}
	if q, ok := got.Quality(); !ok || int(q) != 42 { // 3 of 7
		t.Errorf("quality %v, %t", q, ok)
	}
	if got.Answer() != 50*time.Millisecond {
		t.Errorf("answer %v", got.Answer())
	}
	if _, ok := (Counts{}).Quality(); ok {
		t.Error("a quality without reads")
	}
	var none *Device
	none.Read(start, Read{})
	none.Write(start)
	none.Rewrite(start)
	if none.Hours(start) != nil {
		t.Error("a nil device has hours")
	}
}

func TestADeviceSilentFromTheStartLosesItsReads(t *testing.T) {
	d := &Device{}
	d.Read(start, Read{First: Timeout, Lost: true})
	if got, _ := Total(d.Hours(start)); got.Lost != 1 || got.Unsupported != 0 {
		t.Errorf("%+v", got)
	}
}

func TestADayIsKept(t *testing.T) {
	d := &Device{}
	for h := range 30 {
		d.Read(start.Add(time.Duration(h)*time.Hour), Read{})
	}
	end := start.Add(29 * time.Hour)
	hours := d.Hours(end)
	if len(hours) != 24 || !hours[0].Start.Equal(start.Add(6*time.Hour)) {
		t.Fatalf("%d hours from %v", len(hours), hours[0].Start)
	}
	d.Read(end.Add(-2*time.Hour), Read{}) // the clock was set back
	if hours = d.Hours(end); len(hours) != 24 || hours[23].Reads != 2 {
		t.Errorf("%d hours, the last with %d reads", len(hours), hours[len(hours)-1].Reads)
	}
	if hours = d.Hours(end.Add(Window)); hours != nil {
		t.Errorf("a day later: %v", hours)
	}
}

func TestStoreKeepsTheCountsOfConfiguredDevices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "q.yaml")
	s, err := Open(path, start)
	if err != nil {
		t.Fatal(err)
	}
	s.Device("inv").Read(start, Read{Took: time.Second})
	s.Device("gone").Read(start, Read{})
	if err := s.Save([]string{"inv", "new"}, start); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got, since := Total(s.Device("inv").Hours(start)); got.Reads != 1 || got.Slowest != time.Second || !since.Equal(start) {
		t.Errorf("since %v: %+v", since, got)
	}
	if hours := s.Device("gone").Hours(start); hours != nil {
		t.Errorf("a removed device has %v", hours)
	}
	var none *Store
	if none.Device("inv") != nil || none.Save(nil, start) != nil {
		t.Error("a nil store does something")
	}
}
