// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func written(t *testing.T) []byte {
	t.Helper()
	snapshot := filepath.Join(t.TempDir(), "h")
	if err := os.WriteFile(snapshot, bytes.Repeat([]byte("history "), 5000), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, Contents{Manifest: Manifest{Version: "v1"}, Config: []byte("mode: full\n"),
		Profiles: map[string][]byte{"a/one.yaml": []byte("1")}, Counter: []byte("ah: 5\n"), History: snapshot}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestReadWhatWasWritten(t *testing.T) {
	history := filepath.Join(t.TempDir(), "restored")
	c, err := Read(bytes.NewReader(written(t)), history)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(history)
	if err != nil || len(data) != 40000 || c.History != history {
		t.Errorf("history of %d bytes at %q, %v", len(data), c.History, err)
	}
	if string(c.Config) != "mode: full\n" || string(c.Profiles["a/one.yaml"]) != "1" || string(c.Counter) != "ah: 5\n" || c.Manifest.Version != "v1" {
		t.Errorf("%+v", c)
	}
}

func TestReadRefusesADamagedArchive(t *testing.T) {
	whole := written(t)
	for cut := range len(whole) {
		_, err := Read(bytes.NewReader(whole[:cut]), filepath.Join(t.TempDir(), "h"))
		if err == nil || !errors.Is(err, ErrNotBackup) && !strings.Contains(err.Error(), "damaged") {
			t.Fatalf("the first %d of %d bytes: %v", cut, len(whole), err)
		}
	}
	flipped := bytes.Clone(whole)
	flipped[len(flipped)-6] ^= 1 // the checksum
	if _, err := Read(bytes.NewReader(flipped), filepath.Join(t.TempDir(), "h")); err == nil {
		t.Error("a wrong checksum was taken")
	}
}

func TestReadRefusesOtherFiles(t *testing.T) {
	type entry struct {
		name, text string
		kind       byte
	}
	const manifest = "format: 1\nprofiles: 0\n"
	for name, test := range map[string]struct {
		entries []entry
		foreign bool
	}{
		"no manifest first": {[]entry{{ConfigName, "", tar.TypeReg}}, true},
		"empty":             {nil, true},
		"newer":             {[]entry{{ManifestName, "format: 2\n", tar.TypeReg}}, false},
		"no config":         {[]entry{{ManifestName, manifest, tar.TypeReg}}, false},
		"path outside":      {[]entry{{ManifestName, manifest, tar.TypeReg}, {"../auth.json", "x", tar.TypeReg}}, false},
		"login":             {[]entry{{ManifestName, manifest, tar.TypeReg}, {"auth.json", "x", tar.TypeReg}}, false},
		"link":              {[]entry{{ManifestName, manifest, tar.TypeReg}, {ConfigName, "", tar.TypeSymlink}}, false},
		"twice":             {[]entry{{ManifestName, manifest, tar.TypeReg}, {ConfigName, "", tar.TypeReg}, {ConfigName, "", tar.TypeReg}}, false},
		"profile missing":   {[]entry{{ManifestName, "format: 1\nprofiles: 1\n", tar.TypeReg}, {ConfigName, "", tar.TypeReg}}, false},
	} {
		var out bytes.Buffer
		zipped := gzip.NewWriter(&out)
		archive := tar.NewWriter(zipped)
		for _, e := range test.entries {
			if err := archive.WriteHeader(&tar.Header{Name: e.name, Typeflag: e.kind, Size: int64(len(e.text)), Linkname: map[bool]string{true: "/etc/passwd"}[e.kind == tar.TypeSymlink]}); err != nil {
				t.Fatal(err)
			}
			if _, err := archive.Write([]byte(e.text)); err != nil {
				t.Fatal(err)
			}
		}
		archive.Close()
		zipped.Close()
		_, err := Read(&out, filepath.Join(t.TempDir(), "h"))
		if err == nil || errors.Is(err, ErrNotBackup) != test.foreign {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Read(bytes.NewReader([]byte("a photo")), ""); !errors.Is(err, ErrNotBackup) {
		t.Errorf("no archive: %v", err)
	}
}
