// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import "testing"

func TestValidFileName(t *testing.T) {
	for file, want := range map[string]bool{
		"acme/one.yaml": true, "acme/one.yml": true, "acme/one.yaml.previous": false, "one.yaml": false,
		"../one.yaml": false, "a/../b.yaml": false, "a/b/c.yaml": false, "/a/b.yaml": false, "Acme/one.yaml": false,
		`a\b/c.yaml`: false, "a/.yaml": false,
	} {
		if got := ValidFileName(file); got != want {
			t.Errorf("%s: %t", file, got)
		}
	}
}

func TestFilesOpenDevice(t *testing.T) {
	files := Files{
		"acme/one.yaml": []byte("schema: 2\nextends: srne/asp\nmodel: One\n"),
		"acme/bad.yaml": []byte("points: 5\n"),
	}
	for name, ok := range map[string]bool{
		"srne/asp": true, "acme/one": true, "Acme/One.yaml": true, "acme/bad": false, "acme/none": false, "../etc": false,
	} {
		drv, err := files.OpenDevice(name)
		if (err == nil) != ok {
			t.Errorf("%s: %v", name, err)
		}
		if ok && name == "Acme/One.yaml" && drv.Profile() != "acme/one" {
			t.Errorf("opened as %s", drv.Profile())
		}
	}
}
