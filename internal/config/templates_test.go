// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package config

import "testing"

// Every configuration a new installation can start from must be in the
// information mode: without a mode line it would be in the full one.
func TestShippedConfigsStartInInformationMode(t *testing.T) {
	for _, path := range []string{
		"../../configs/config.example.yaml",
		"../../deploy/docker/config.yaml",
	} {
		cfg, err := Load(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if cfg.Mode != ModeInformation {
			t.Errorf("%s: mode is %q, want %q", path, cfg.Mode, ModeInformation)
		}
	}
}
