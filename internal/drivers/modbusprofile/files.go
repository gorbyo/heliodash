// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"fmt"
	"strings"

	"github.com/gorbyo/heliodash/internal/driver"
)

// Files are the user's profiles by file name in the profile folder, such as
// acme/one.yaml, before they are there.
type Files map[string][]byte

// ValidFileName reports whether the user's profile folder can hold a profile
// under this file name.
func ValidFileName(file string) bool {
	name, isYAML := strings.CutSuffix(file, fileExt)
	if !isYAML {
		if name, isYAML = strings.CutSuffix(file, ".yml"); !isYAML {
			return false
		}
	}
	vendor, model, ok := strings.Cut(name, "/")
	return ok && validPart(vendor) && validPart(model)
}

// load reads a profile as with the files in place of the user's folder.
func (f Files) load(name string) ([]byte, string, error) {
	for _, ext := range []string{fileExt, ".yml"} {
		if data, ok := f[name+ext]; ok {
			return data, "backup", nil
		}
	}
	vendor, model, _ := strings.Cut(name, "/")
	data, source, err := readBuiltin(vendor, model)
	if err != nil {
		return nil, "", fmt.Errorf("profile %q is neither built in nor among the files", name)
	}
	return data, source, nil
}

// OpenDevice is the package's OpenDevice with the files in place of the
// user's folder.
func (f Files) OpenDevice(name string) (driver.Driver, error) {
	normalized, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	data, _, err := f.load(normalized)
	if err != nil {
		return nil, err
	}
	profile, err := parse(data, vendorOf(normalized), f.load)
	if err != nil {
		return nil, fmt.Errorf("profile %s: %w", normalized, err)
	}
	opened, err := newDriver(normalized, profile)
	if err != nil {
		return nil, err
	}
	return opened.Device(), nil
}
