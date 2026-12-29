// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package launcher

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestPrepareWritesAConfigurationThatLoads(t *testing.T) {
	data := filepath.Join(t.TempDir(), "new", "HelioDash")
	from, err := Prepare(data, []string{t.TempDir()}, 8093)
	if err != nil || from != "" {
		t.Fatalf("Prepare = %q, %v", from, err)
	}
	if _, err := config.Load(filepath.Join(data, ConfigName)); err != nil {
		t.Fatal(err)
	}
	if url, err := PanelURL(data); err != nil || url != "http://localhost:8093" {
		t.Fatalf("PanelURL = %q, %v", url, err)
	}
}

func TestPrepareBringsTheDataOfAnOldFolder(t *testing.T) {
	old, data := t.TempDir(), t.TempDir()
	write(t, filepath.Join(old, "config.yaml"), "mode: full\n")
	write(t, filepath.Join(old, "history.db"), "history")
	write(t, filepath.Join(old, "profiles", "own", "one.yaml"), "own")
	write(t, filepath.Join(old, "HelioDash.exe"), "program")
	write(t, filepath.Join(old, "ІНСТРУКЦІЯ.txt"), "guide")
	write(t, filepath.Join(old, "LICENSES", "a.txt"), "license")
	// A copy cut short left a part of the history and no configuration.
	write(t, filepath.Join(data, "history.db"), "hi")

	from, err := Prepare(data, []string{filepath.Join(old, "missing"), old}, 8080)
	if err != nil || from != old {
		t.Fatalf("Prepare = %q, %v", from, err)
	}
	if read(t, filepath.Join(data, "config.yaml")) != "mode: full\n" || read(t, filepath.Join(data, "history.db")) != "history" ||
		read(t, filepath.Join(data, "profiles", "own", "one.yaml")) != "own" {
		t.Error("the data were not copied whole")
	}
	entries, _ := os.ReadDir(data)
	if len(entries) != 3 {
		t.Errorf("the data folder has %v, want no program files", entries)
	}
	if read(t, filepath.Join(old, "history.db")) != "history" {
		t.Error("the old data are gone")
	}
}

func TestPrepareLeavesExistingDataAlone(t *testing.T) {
	old, data := t.TempDir(), t.TempDir()
	write(t, filepath.Join(old, "config.yaml"), "old")
	write(t, filepath.Join(old, "history.db"), "old")
	write(t, filepath.Join(data, "config.yaml"), "new")
	if from, err := Prepare(data, []string{old}, 8080); err != nil || from != "" {
		t.Fatalf("Prepare = %q, %v", from, err)
	}
	if read(t, filepath.Join(data, "config.yaml")) != "new" {
		t.Error("the configuration was replaced")
	}
	if _, err := os.Stat(filepath.Join(data, "history.db")); err == nil {
		t.Error("old history was copied over an existing installation")
	}
}

func TestPanelURL(t *testing.T) {
	for listen, want := range map[string]string{
		`127.0.0.1:8090`:    "http://localhost:8090",
		`"0.0.0.0:8080"`:    "http://localhost:8080",
		`":8081"`:           "http://localhost:8081",
		`"[::]:8082"`:       "http://localhost:8082",
		`192.168.1.20:8080`: "http://192.168.1.20:8080",
		`""`:                "http://localhost:8080",
	} {
		data := t.TempDir()
		write(t, filepath.Join(data, "config.yaml"), "http:\n  listen: "+listen+"\n")
		if url, err := PanelURL(data); err != nil || url != want {
			t.Errorf("listen %s: %q, %v, want %q", listen, url, err, want)
		}
	}
}

func TestLastLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	write(t, path, "one\ntwo\nthree\n")
	if got := LastLines(path, 2); got != "two\nthree" {
		t.Errorf("LastLines = %q", got)
	}
	if got := LastLines(path, 9); got != "one\ntwo\nthree" {
		t.Errorf("LastLines = %q", got)
	}
}
