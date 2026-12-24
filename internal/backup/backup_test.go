// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestWrite(t *testing.T) {
	snapshot := filepath.Join(t.TempDir(), "snapshot")
	if err := os.WriteFile(snapshot, []byte("SQLite"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := Write(&out, Contents{
		Manifest: Manifest{Version: "v1", Created: time.Unix(1_800_000_000, 0), Devices: []string{"inv"}, Hidden: []string{"mqtt.password"}},
		Config:   []byte("mode: full\n"),
		Profiles: map[string][]byte{"b/two.yaml": []byte("2"), "a/one.yaml": []byte("1")},
		Counter:  []byte("ah: 5\n"), History: snapshot,
	})
	if err != nil {
		t.Fatal(err)
	}
	zipped, err := gzip.NewReader(&out)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	files := map[string]string{}
	for archive := tar.NewReader(zipped); ; {
		head, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		if head.Mode != 0o600 {
			t.Errorf("%s has mode %o", head.Name, head.Mode)
		}
		names = append(names, head.Name)
		files[head.Name] = string(data)
	}
	want := []string{"manifest.yaml", "config.yaml", "profiles/a/one.yaml", "profiles/b/two.yaml", "battery-counter.yaml", "history.db"}
	if !reflect.DeepEqual(names, want) || files["history.db"] != "SQLite" || files["profiles/b/two.yaml"] != "2" {
		t.Errorf("files %q: %q", names, files)
	}
	var manifest Manifest
	if err := yaml.Unmarshal([]byte(files[ManifestName]), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Format != Format || manifest.Profiles != 2 || !manifest.History || manifest.Hidden[0] != "mqtt.password" {
		t.Errorf("%+v", manifest)
	}
}
