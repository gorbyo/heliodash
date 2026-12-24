// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package backup puts an installation's data into one archive: a gzipped tar
// with a manifest, the configuration, the user's profiles, the battery
// counter and a snapshot of the history.
//
// Two files are left out on purpose. The panel's login belongs to one
// machine. The state of a running storm charge holds inverter settings to be
// put back: restored later, it would write old ones.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"time"

	"gopkg.in/yaml.v3"
)

// Format is the version of the archive's layout.
const Format = 1

// The files of an archive.
const (
	ManifestName = "manifest.yaml"
	ConfigName   = "config.yaml"
	CounterName  = "battery-counter.yaml"
	HistoryName  = "history.db"
	ProfileDir   = "profiles"
)

// Manifest says what an archive holds. It is its first file.
type Manifest struct {
	Format  int       `yaml:"format" json:"format"`
	Version string    `yaml:"version" json:"version"`
	Created time.Time `yaml:"created" json:"created"`
	Devices []string  `yaml:"devices" json:"devices"`
	// Hidden are the settings whose secrets were left out.
	Hidden   []string `yaml:"hidden,omitempty" json:"hidden,omitempty"`
	Profiles int      `yaml:"profiles" json:"profiles"`
	History  bool     `yaml:"history" json:"history"`
}

// Contents are what goes into an archive.
type Contents struct {
	Manifest Manifest
	Config   []byte
	// Profiles are the texts of the user's profiles by file name under the
	// profiles folder, such as acme/one.yaml.
	Profiles map[string][]byte
	// Counter is the battery counter's file, nil without one.
	Counter []byte
	// History is the path of a snapshot of the history, empty without one.
	History string
}

// Write writes the archive to w.
func Write(w io.Writer, c Contents) error {
	c.Manifest.Format = Format
	c.Manifest.Profiles = len(c.Profiles)
	c.Manifest.History = c.History != ""
	manifest, err := yaml.Marshal(c.Manifest)
	if err != nil {
		return err
	}
	zipped := gzip.NewWriter(w)
	archive := tar.NewWriter(zipped)
	add := func(name string, data []byte) error {
		if err := archive.WriteHeader(header(name, int64(len(data)), c.Manifest.Created)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		_, err := archive.Write(data)
		return err
	}
	if err := add(ManifestName, manifest); err != nil {
		return err
	}
	if err := add(ConfigName, c.Config); err != nil {
		return err
	}
	names := make([]string, 0, len(c.Profiles))
	for name := range c.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := add(path.Join(ProfileDir, name), c.Profiles[name]); err != nil {
			return err
		}
	}
	if c.Counter != nil {
		if err := add(CounterName, c.Counter); err != nil {
			return err
		}
	}
	if c.History != "" {
		if err := addFile(archive, HistoryName, c.History, c.Manifest.Created); err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	return zipped.Close()
}

func addFile(archive *tar.Writer, name, source string, at time.Time) error {
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if err := archive.WriteHeader(header(name, info.Size(), at)); err != nil {
		return err
	}
	_, err = io.Copy(archive, file)
	return err
}

// header describes a file that only its owner may read.
func header(name string, size int64, at time.Time) *tar.Header {
	return &tar.Header{Typeflag: tar.TypeReg, Name: name, Size: size, Mode: 0o600, ModTime: at}
}
