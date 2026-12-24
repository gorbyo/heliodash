// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"errors"
	"fmt"
	"strings"
)

// Draft is a change to one profile of the user that is not saved yet: a new
// text, or its removal. It opens profiles as they will be once it is saved,
// so that a change is checked before any file is touched.
type Draft struct {
	Name string
	// text is nil for a removal, which leaves the built-in profile of the
	// name, if there is one.
	text []byte
}

// NewDraft is the draft that gives the profile called name a new text.
func NewDraft(name string, text []byte) (Draft, error) {
	normalized, err := normalizeName(name)
	if err != nil {
		return Draft{}, err
	}
	if strings.TrimSpace(string(text)) == "" {
		return Draft{}, errors.New("profile is empty")
	}
	return Draft{Name: normalized, text: text}, nil
}

// NewRemoval is the draft that removes the user's profile called name.
func NewRemoval(name string) (Draft, error) {
	normalized, err := normalizeName(name)
	if err != nil {
		return Draft{}, err
	}
	return Draft{Name: normalized}, nil
}

// Removes reports whether the draft removes the profile.
func (d Draft) Removes() bool { return d.text == nil }

// load reads a profile as it will be with the draft.
func (d Draft) load(name string) ([]byte, string, error) {
	if name != d.Name {
		return readProfile(name)
	}
	if !d.Removes() {
		return d.text, "new", nil
	}
	vendor, model, _ := strings.Cut(name, "/")
	data, source, err := readBuiltin(vendor, model)
	if err != nil {
		return nil, "", fmt.Errorf("profile %q is not built in, so nothing is left of it", name)
	}
	return data, source, nil
}

// Resolve returns the profile called name, with its bases, as it will be.
func (d Draft) Resolve(name string) (*Profile, error) {
	normalized, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	data, _, err := d.load(normalized)
	if err != nil {
		return nil, err
	}
	return parse(data, vendorOf(normalized), d.load)
}

// Open opens the profile called name for a device, as it will be.
func (d Draft) Open(name string) (*Driver, error) {
	normalized, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	profile, err := d.Resolve(normalized)
	if err != nil {
		return nil, err
	}
	return newDriver(normalized, profile)
}

// Affects reports whether the profile called name is the draft's own or is
// based on it.
func (d Draft) Affects(name string) bool {
	normalized, err := normalizeName(name)
	if err != nil {
		return false
	}
	found := normalized == d.Name
	load := func(base string) ([]byte, string, error) {
		found = found || base == d.Name
		return d.load(base)
	}
	if data, _, err := d.load(normalized); err == nil && !found {
		// An error further on does not matter: found is set by then.
		_, _ = parse(data, vendorOf(normalized), load)
	}
	return found
}
