// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// previousExt marks the version of a user's profile before the last change.
// Profiles are looked up by .yaml and .yml, so it is not one itself.
const previousExt = ".previous"

// ErrNoPrevious reports that there is no earlier version to go back to.
var ErrNoPrevious = errors.New("there is no previous version of this profile")

// Own describes a profile in the user directory.
type Own struct {
	Name string
	// Saved is false for a removed profile that can still be restored.
	Saved       bool
	HasPrevious bool
	// BuiltIn reports that HelioDash has a profile of this name, which the
	// user's own replaces.
	BuiltIn bool
	// Version tells one text of the profile from another.
	Version string
}

// OwnProfiles lists the user's profiles, abstract and removed ones too, by
// name.
func OwnProfiles() []Own {
	userDir := Dir()
	if userDir == "" {
		return nil
	}
	names := userNames(userDir)
	previous, _ := filepath.Glob(filepath.Join(userDir, "*", "*"+previousExt))
	for _, file := range previous {
		model := strings.TrimSuffix(filepath.Base(file), previousExt)
		if name, err := normalizeName(filepath.Base(filepath.Dir(file)) + "/" + model); err == nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var list []Own
	for _, name := range slices.Compact(names) {
		list = append(list, OwnProfile(name))
	}
	return list
}

// OwnProfile describes the user's profile of a normalized name, saved or
// not.
func OwnProfile(name string) Own {
	vendor, model, _ := strings.Cut(name, "/")
	own := Own{Name: name}
	if data, path, err := readUser(vendor, model); err == nil && path != "" {
		own.Saved, own.Version = true, version(data)
	}
	previous, err := Previous(name)
	own.HasPrevious = err == nil && version(previous) != own.Version
	_, _, err = readBuiltin(vendor, model)
	own.BuiltIn = err == nil
	return own
}

func version(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:4])
}

// Version tells the draft's text from another; it is empty for a removal.
func (d Draft) Version() string {
	if d.Removes() {
		return ""
	}
	return version(d.text)
}

// userFile is the path of the user's profile within the user directory: the
// file there is, or was before its removal, else a new .yaml.
func userFile(root *os.Root, name string) string {
	path := filepath.FromSlash(name)
	for _, suffix := range []string{"", previousExt} {
		for _, ext := range []string{fileExt, ".yml"} {
			if _, err := root.Stat(path + ext + suffix); err == nil {
				return path + ext
			}
		}
	}
	return path + fileExt
}

// Previous returns the text of the user's profile before its last change.
func Previous(name string) ([]byte, error) {
	normalized, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(Dir())
	if err != nil {
		return nil, ErrNoPrevious
	}
	defer root.Close()
	data, err := root.ReadFile(userFile(root, normalized) + previousExt)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoPrevious
	}
	return data, err
}

// Save writes the draft to the user directory. The version it replaces, if
// it is another, is kept as the previous one.
func (d Draft) Save() error {
	if Dir() == "" {
		return errors.New("there is no folder for profiles")
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return fmt.Errorf("create the profile folder: %w", err)
	}
	// Within the root no name, and no link in the folder, leads outside.
	root, err := os.OpenRoot(Dir())
	if err != nil {
		return err
	}
	defer root.Close()

	path := userFile(root, d.Name)
	old, err := root.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	exists := err == nil
	if d.Removes() {
		if !exists {
			return fmt.Errorf("there is no profile %s of your own", d.Name)
		}
		return root.Rename(path, path+previousExt)
	}
	if exists && string(old) == string(d.text) {
		return nil
	}
	if err := root.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if exists {
		if err := replaceFile(root, path+previousExt, old); err != nil {
			return fmt.Errorf("keep the previous version: %w", err)
		}
	}
	return replaceFile(root, path, d.text)
}

// Forget deletes the version kept of a profile that was removed, which can
// then no longer be restored.
func Forget(name string) error {
	normalized, err := normalizeName(name)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(Dir())
	if err != nil {
		return ErrNoPrevious
	}
	defer root.Close()
	path := userFile(root, normalized)
	if _, err := root.Stat(path); err == nil {
		return fmt.Errorf("profile %s is still in use", normalized)
	}
	if err := root.Remove(path + previousExt); errors.Is(err, fs.ErrNotExist) {
		return ErrNoPrevious
	} else if err != nil {
		return err
	}
	// The manufacturer's folder goes with its last file; one that holds
	// others is not removed.
	_ = root.Remove(filepath.Dir(path))
	return nil
}

// replaceFile writes a file whole or not at all.
func replaceFile(root *os.Root, path string, data []byte) error {
	temporary := path + ".new"
	if err := root.WriteFile(temporary, data, 0o644); err != nil {
		return err
	}
	return root.Rename(temporary, path)
}

// Export returns the profile called name with its bases merged in, as a
// starting point for one of the user's own.
func Export(name string) ([]byte, error) {
	profile, err := Resolve(name)
	if err != nil {
		return nil, err
	}
	// An exported profile is meant for a device, not as a base.
	profile.Abstract = false
	data, skipped, err := Marshal(*profile)
	if err != nil {
		return nil, err
	}
	var header strings.Builder
	fmt.Fprintf(&header, "# Exported from the HelioDash profile %s, with its bases merged in.\n", name)
	header.WriteString("# Save it as profiles/<vendor>/<model>.yaml under a name of your own.\n")
	if len(skipped) > 0 {
		fmt.Fprintf(&header, "# Left out, because HelioDash derives them: %s.\n", strings.Join(skipped, ", "))
	}
	return append([]byte(header.String()), data...), nil
}
