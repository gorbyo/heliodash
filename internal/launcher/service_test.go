// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package launcher

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAddress(t *testing.T) {
	data := t.TempDir()
	if _, err := Address(data); err == nil {
		t.Error("an address without a file")
	}
	write(t, filepath.Join(data, ConfigName), "http:\n  listen: 0.0.0.0:8091\n")
	if err := WriteAddress(data); err != nil {
		t.Fatal(err)
	}
	if got, err := Address(data); err != nil || got != "http://localhost:8091" {
		t.Fatalf("Address = %q, %v", got, err)
	}
	for _, other := range []string{"", `C:\Windows\System32\calc.exe`, "file:///C:/a.exe", "http://", "https://example.org"} {
		write(t, filepath.Join(data, AddressName), other)
		if got, err := Address(data); err == nil {
			t.Errorf("%q passed as the address %q", other, got)
		}
	}
}

func TestOpenLogStartsAnewWhenLarge(t *testing.T) {
	data := t.TempDir()
	add := func(text string) {
		t.Helper()
		file, err := OpenLog(data)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, err := file.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	add("one\n")
	add("two\n")
	if got := read(t, filepath.Join(data, LogName)); got != "one\ntwo\n" {
		t.Fatalf("log = %q", got)
	}
	add(strings.Repeat("x", logLimit))
	add("three\n")
	if got := read(t, filepath.Join(data, LogName)); got != "three\n" {
		t.Errorf("the new log has %d bytes", len(got))
	}
	if got := read(t, filepath.Join(data, OldLogName)); !strings.HasPrefix(got, "one\ntwo\n") {
		t.Error("the old log is gone")
	}
}
