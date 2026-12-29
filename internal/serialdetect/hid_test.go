// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package serialdetect

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestHIDPortsAreOnlyInverters(t *testing.T) {
	sys, dev := t.TempDir(), t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, id := range map[string]string{
		"hidraw0": "0003:00000627:00000001", "hidraw1": "0003:00000665:00005161", "hidraw2": "0003:00000665:00005161",
	} {
		write(filepath.Join(sys, name, "device", "uevent"), "DRIVER=hid-generic\nHID_ID="+id+"\nHID_NAME=x\n")
	}
	write(filepath.Join(dev, "hidraw0"), "")
	write(filepath.Join(dev, "hidraw1"), "") // hidraw2 is not passed to the container
	if got := hidPorts(sys, dev); !slices.Equal(got, []string{filepath.Join(dev, "hidraw1")}) {
		t.Errorf("ports %v", got)
	}
}
