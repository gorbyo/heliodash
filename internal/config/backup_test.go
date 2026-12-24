// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/notify"
)

func TestBackupKeepsTheNewest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	if name, err := Backup(path, time.Now(), 3); err != nil || name != "" {
		t.Fatalf("Backup() without a file = %q, %v; want nothing", name, err)
	}

	start := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	for i := range 5 {
		if err := os.WriteFile(path, []byte{byte('a' + i)}, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Backup(path, start.Add(time.Duration(i)*time.Minute), 3); err != nil {
			t.Fatalf("Backup() error = %v", err)
		}
	}

	matches, err := filepath.Glob(filepath.Join(BackupDir(path), "config-*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 3 {
		t.Fatalf("backups = %v, want 3", matches)
	}
	slices.Sort(matches)
	var contents string
	for _, match := range matches {
		data, err := os.ReadFile(match)
		if err != nil {
			t.Fatal(err)
		}
		contents += string(data)
		info, err := os.Stat(match)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s mode = %v, want 0600", match, mode)
		}
	}
	if contents != "cde" {
		t.Fatalf("kept backups hold %q, want the newest three, %q", contents, "cde")
	}
	if want := "config-20261218T090400.000Z.yaml"; filepath.Base(matches[2]) != want {
		t.Fatalf("newest backup = %s, want %s", filepath.Base(matches[2]), want)
	}
}

func TestChangesNamesSettingsByID(t *testing.T) {
	before := Default()
	before.Buses = append(before.Buses, BusConfig{ID: "charger", SerialConfig: DefaultSerial()})
	before.Buses[1].Port = "tcp://10.45.6.12:8002"
	before.MQTT.Password = "old secret"

	after := before
	after.Buses = slices.Clone(before.Buses)
	after.Buses[1].Port = "tcp://10.45.6.12:8001"
	after.MQTT.Password = "new secret"
	after.Notifications.Telegram.Token = "1:secret"
	after.Notifications.Webhook = notify.Webhook{URL: "https://ntfy.example/secret", Token: "secret"}
	after.Devices = append(slices.Clone(before.Devices), DeviceConfig{ID: "meter", Name: "Meter", Bus: "charger", SlaveID: 2})

	changes, err := Changes(before, after)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, change := range changes {
		lines = append(lines, change.String())
	}
	text := strings.Join(lines, "\n")
	for _, want := range []string{
		"mqtt.password: changed",
		"buses[charger].port: tcp://10.45.6.12:8002 -> tcp://10.45.6.12:8001",
		"devices[meter].name: set to Meter",
		"devices order: inverter -> inverter, meter",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("changes lack %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "secret") {
		t.Errorf("changes show a secret:\n%s", text)
	}
	if got, err := Changes(before, before); err != nil || len(got) != 0 {
		t.Errorf("Changes() of the same configuration = %v, want none", got)
	}
}
