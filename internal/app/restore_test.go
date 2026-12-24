// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/ahcounter"
	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/config"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func text(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// station is an application with files, not run.
func station(t *testing.T, listen string) *App {
	t.Helper()
	a, err := New(filepath.Join(t.TempDir(), "config.yaml"), buildinfo.Info{Version: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	a.cfg = config.Default()
	a.cfg.HTTP.Listen = listen
	if err := config.Save(a.configPath, a.cfg); err != nil {
		t.Fatal(err)
	}
	return a
}

func archived(t *testing.T, a *App) []byte {
	t.Helper()
	write, done, err := a.Backup(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	var out bytes.Buffer
	if err := write(&out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestRestoreOnAnotherMachine(t *testing.T) {
	old := station(t, "0.0.0.0:1111")
	old.cfg.Mode = config.ModeFull
	old.cfg.MQTT.Broker, old.cfg.MQTT.Password = "tcp://10.0.0.1:1883", "hush"
	old.cfg.Buses = []config.BusConfig{{ID: "one", SerialConfig: config.DefaultSerial()}}
	old.cfg.Buses[0].Port = "tcp://10.0.0.5:502"
	old.cfg.Devices = []config.DeviceConfig{{ID: "inv", Name: "Inverter", Bus: "one", SlaveID: 1, Profile: "acme/one"}}
	put(t, filepath.Join(ProfileDir(old.configPath), "acme", "one.yaml"), "schema: 2\nextends: srne/asp\nmodel: One\n")
	put(t, ahcounter.Path(old.configPath), "version: 1\nah: 400\ncapacity_ah: 900\nclean: true\n")
	archive := archived(t, old)

	a := station(t, "0.0.0.0:2222")
	home := filepath.Dir(a.configPath)
	put(t, filepath.Join(home, "auth.json"), "login")
	put(t, a.configPath+".grid.yaml", "old grid")
	put(t, filepath.Join(ProfileDir(a.configPath), "mine", "x.yaml"), "old profile")
	put(t, filepath.Join(home, "history.db"), "old history")

	plan, err := a.StageRestore(context.Background(), bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Devices) != 1 || plan.Devices[0] != "Inverter" || len(plan.Missing) != 1 || plan.Missing[0] != "mqtt.password" {
		t.Errorf("%+v", plan)
	}
	if text(t, a.configPath+".grid.yaml") != "old grid" {
		t.Error("the check changed the data")
	}
	if err := a.ApplyRestore("other"); err == nil {
		t.Error("restored a backup nobody checked")
	}
	if err := a.ApplyRestore(plan.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.restoreLoop(context.Background()); err != ErrRestore {
		t.Fatalf("the run goes on: %v", err)
	}
	result := a.FinishRestore()
	if result.Error != "" || len(result.Missing) != 1 {
		t.Fatalf("%+v", result)
	}

	cfg, err := config.Load(a.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.WritesAllowed() || cfg.HTTP.Listen != "0.0.0.0:2222" || cfg.MQTT.Password != "" || cfg.Devices[0].Profile != "acme/one" {
		t.Errorf("%+v", cfg)
	}
	if !strings.Contains(text(t, ahcounter.Path(a.configPath)), "approximate: true") {
		t.Error("the restored count passes for exact")
	}
	text(t, filepath.Join(ProfileDir(a.configPath), "acme", "one.yaml"))
	if text(t, filepath.Join(home, "auth.json")) != "login" || text(t, filepath.Join(home, "history.db")) != "old history" {
		t.Error("the login or, with none in the backup, the history was not left alone")
	}
	if _, err := os.Stat(a.configPath + ".grid.yaml"); err == nil {
		t.Error("the state of the station before is still in use")
	}
	kept := filepath.Join(config.BackupDir(a.configPath), result.Kept)
	if text(t, filepath.Join(kept, "config.yaml.grid.yaml")) != "old grid" || text(t, filepath.Join(kept, "profiles", "mine", "x.yaml")) != "old profile" {
		t.Error("the data before were not kept")
	}
}

func TestStageRestoreRefusesABadBackupAndCleansUp(t *testing.T) {
	old := station(t, "0.0.0.0:1111")
	old.cfg.Buses = []config.BusConfig{{ID: "one", SerialConfig: config.DefaultSerial()}}
	old.cfg.Devices = []config.DeviceConfig{{ID: "inv", Name: "I", Bus: "one", SlaveID: 1, Profile: "acme/gone"}}
	a := station(t, "0.0.0.0:2222")
	// This machine's own profile must not hide that the backup lacks one.
	put(t, filepath.Join(ProfileDir(a.configPath), "acme", "gone.yaml"), "schema: 2\nextends: srne/asp\n")
	for name, archive := range map[string][]byte{"no archive": []byte("x"), "a profile missing": archived(t, old)} {
		if _, err := a.StageRestore(context.Background(), bytes.NewReader(archive)); err == nil {
			t.Errorf("%s: taken", name)
		}
		if _, err := os.Stat(a.restoreDir()); err == nil {
			t.Errorf("%s: files are left", name)
		}
		if a.staged != nil {
			t.Errorf("%s: can be restored", name)
		}
	}
}

func TestSwapDataUndoesItselfOnError(t *testing.T) {
	home := t.TempDir()
	configPath := filepath.Join(home, "config.yaml")
	put(t, configPath, "old")
	put(t, configPath+".grid.yaml", "old grid")
	put(t, filepath.Join(home, "history.db"), "old history")
	staged := filepath.Join(home, restoreDirName)
	put(t, filepath.Join(staged, "config.yaml"), "new")
	put(t, filepath.Join(staged, "history.db"), "new history")
	put(t, filepath.Join(staged, "battery-counter.yaml"), "new count")
	// A folder stands where the old history goes, after the configuration has
	// been moved.
	now := time.Now()
	kept := filepath.Join(config.BackupDir(configPath), keptPrefix+now.UTC().Format("20060102T150405.000Z"))
	put(t, filepath.Join(kept, "history.db", "in the way"), "x")

	if _, err := swapData(configPath, staged, now); err == nil {
		t.Fatal("no error")
	}
	if text(t, configPath) != "old" || text(t, configPath+".grid.yaml") != "old grid" || text(t, filepath.Join(home, "history.db")) != "old history" {
		t.Error("the data are not as before")
	}
}

func TestPruneKeptLeavesConfigBackups(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"1", "2", "3", "4", "5"} {
		put(t, filepath.Join(dir, keptPrefix+name, "config.yaml"), name)
	}
	put(t, filepath.Join(dir, "config-1.yaml"), "a config backup")
	pruneKept(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, " "); got != "before-restore-3 before-restore-4 before-restore-5 config-1.yaml" {
		t.Error(got)
	}
}
