// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/ahcounter"
	"github.com/gorbyo/heliodash/internal/config"
)

func TestBackupLeavesSecretsOutUnlessWanted(t *testing.T) {
	dir := t.TempDir()
	a := &App{configPath: filepath.Join(dir, "config.yaml")}
	a.cfg = config.Default()
	a.cfg.MQTT.Password = "hush"
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(ProfileDir(a.configPath), "acme", "one.yaml"), "own profile")
	write(filepath.Join(ProfileDir(a.configPath), "acme", "one.yaml.previous"), "older profile")
	write(ahcounter.Path(a.configPath), "counted")
	write(filepath.Join(dir, "auth.json"), "login")
	write(a.configPath+".storm-charge-state.yaml", "settings to put back")

	for _, secrets := range []bool{false, true} {
		save, done, err := a.Backup(context.Background(), secrets)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err = save(&out)
		done()
		if err != nil {
			t.Fatal(err)
		}
		zipped, err := gzip.NewReader(&out)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(zipped)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Contains(text, "hush") != secrets || strings.Contains(text, "mqtt.password") == secrets {
			t.Errorf("secrets wanted %t:\n%s", secrets, text)
		}
		for part, want := range map[string]bool{
			"own profile": true, "counted": true, "older profile": false, "login": false, "settings to put back": false,
		} {
			if strings.Contains(text, part) != want {
				t.Errorf("%q in the archive: %t", part, !want)
			}
		}
	}
}
