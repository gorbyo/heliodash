// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ownMeter = `schema: 2
manufacturer: Acme
model: Meter
kind: meter
points:
  - {id: voltage, name: Voltage, address: 0x10, unit: V}
  - {id: limit, name: Limit, address: 0x20, unit: A, writable: true, min: 1, max: 10, step: 1}
`

func ownDir(t *testing.T) string {
	t.Helper()
	before := Dir()
	t.Cleanup(func() { SetDir(before) })
	dir := filepath.Join(t.TempDir(), "profiles")
	SetDir(dir)
	return dir
}

func save(t *testing.T, name, text string) {
	t.Helper()
	draft, err := NewDraft(name, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if err := draft.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestSaveKeepsThePreviousVersion(t *testing.T) {
	dir := ownDir(t)
	second := strings.Replace(ownMeter, "max: 10", "max: 20", 1)
	save(t, "Acme/Meter.yaml", ownMeter)
	if own := OwnProfile("acme/meter"); !own.Saved || own.HasPrevious || own.BuiltIn {
		t.Fatalf("after the first save: %+v", own)
	}
	save(t, "acme/meter", second)
	save(t, "acme/meter", second) // the same text again loses nothing
	previous, err := Previous("acme/meter")
	if err != nil || string(previous) != ownMeter {
		t.Fatalf("previous %q, %v", previous, err)
	}
	save(t, "acme/meter", string(previous))
	if back, _ := Previous("acme/meter"); string(back) != second || UserSource("acme/meter") != ownMeter {
		t.Fatal("restoring does not swap the two versions")
	}

	removal, err := NewRemoval("acme/meter")
	if err != nil {
		t.Fatal(err)
	}
	if err := removal.Save(); err != nil {
		t.Fatal(err)
	}
	list := OwnProfiles()
	if len(list) != 1 || list[0].Saved || !list[0].HasPrevious || UserSource("acme/meter") != "" {
		t.Fatalf("after the removal: %+v", list)
	}
	if err := removal.Save(); err == nil {
		t.Fatal("a profile was removed twice")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*", "*")); len(left) != 1 {
		t.Fatalf("files left: %v", left)
	}

	save(t, "acme/other", ownMeter)
	if err := Forget("acme/other"); err == nil {
		t.Fatal("a profile in the folder was forgotten")
	}
	if err := Forget("acme/meter"); err != nil {
		t.Fatal(err)
	}
	if err := Forget("acme/meter"); !errors.Is(err, ErrNoPrevious) {
		t.Fatalf("forgotten twice: %v", err)
	}
	if list := OwnProfiles(); len(list) != 1 || list[0].Name != "acme/other" {
		t.Fatalf("after forgetting: %+v", list)
	}
}

func TestSaveKeepsTheFileExtension(t *testing.T) {
	dir := ownDir(t)
	path := filepath.Join(dir, "acme", "meter.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("schema: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	save(t, "acme/meter", ownMeter)
	if data, err := os.ReadFile(path); err != nil || string(data) != ownMeter {
		t.Fatalf("%s: %q, %v", path, data, err)
	}
	if previous, err := Previous("acme/meter"); err != nil || string(previous) != "schema: 1\n" {
		t.Fatalf("previous %q, %v", previous, err)
	}
}

func TestDraftStaysInTheFolder(t *testing.T) {
	dir := ownDir(t)
	for _, name := range []string{"../meter", "acme/../../meter", "/etc/meter", "meter", "", "acme/me.ter"} {
		if _, err := NewDraft(name, []byte(ownMeter)); err == nil {
			t.Errorf("%q was taken for a name", name)
		}
	}
	outside := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "acme")); err != nil {
		t.Fatal(err)
	}
	draft, err := NewDraft("acme/meter", []byte(ownMeter))
	if err != nil {
		t.Fatal(err)
	}
	if err := draft.Save(); err == nil {
		t.Error("a link led outside of the folder")
	}
	if files, _ := os.ReadDir(outside); len(files) != 0 {
		t.Errorf("written outside: %v", files)
	}
}

func TestUnknownFieldIsNamedPlainly(t *testing.T) {
	_, err := Parse([]byte("schema: 2\npoints:\n  - {id: a, adress: 1}\n"))
	if err == nil || err.Error() != `line 3: unknown field "adress"` {
		t.Errorf("error %v", err)
	}
}

func TestDraftIsSeenBeforeItIsSaved(t *testing.T) {
	ownDir(t)
	save(t, "acme/meter", ownMeter)
	save(t, "acme/big", "schema: 2\nextends: meter\nmodel: Big\n")

	draft, err := NewDraft("acme/meter", []byte(strings.ReplaceAll(ownMeter, "0x20", "0x30")))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"acme/meter": true, "acme/big": true, "srne/asp": false} {
		if got := draft.Affects(name); got != want {
			t.Errorf("affects %s: %t", name, got)
		}
	}
	now, err := Resolve("acme/big")
	if err != nil {
		t.Fatal(err)
	}
	next, err := draft.Resolve("acme/big")
	if err != nil {
		t.Fatal(err)
	}
	points := next.Writable(now)
	if len(points) != 1 || points[0].Address != 0x30 || points[0].Max != 10 || points[0].Change != PointChanged {
		t.Errorf("writable %+v", points)
	}
	if points := next.Writable(&Profile{}); points[0].Change != PointNew {
		t.Errorf("a new writable point: %+v", points)
	}

	removal, err := NewRemoval("acme/meter")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := removal.Open("acme/big"); err == nil {
		t.Error("a profile opened without its base")
	}
	// The own profile gives way to the built-in one.
	save(t, "eastron/sdm120", ownMeter)
	removal, _ = NewRemoval("eastron/sdm120")
	if d, err := removal.Open("eastron/sdm120"); err != nil || d.Info().Manufacturer == "Acme" {
		t.Errorf("the built-in profile: %v", err)
	}
	if _, err := Previous("srne/asp"); !errors.Is(err, ErrNoPrevious) {
		t.Errorf("previous of a built-in profile: %v", err)
	}
}
