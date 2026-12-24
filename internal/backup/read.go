// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// What an archive may hold at most, so that a wrong file cannot fill the
// memory or the disk.
const (
	maxText     = 1 << 20
	maxProfiles = 500
	maxHistory  = 2 << 30
)

// ErrNotBackup is returned for a file that is no archive of HelioDash.
var ErrNotBackup = errors.New("this is not a HelioDash backup")

// Read reads a whole archive. The history goes into a new file at
// historyPath, which the caller removes, also after an error. Files it does
// not know are refused. What the files say is not checked, except for the
// manifest.
func Read(r io.Reader, historyPath string) (Contents, error) {
	zipped, err := gzip.NewReader(r)
	if err != nil {
		return Contents{}, ErrNotBackup
	}
	c := Contents{Profiles: map[string][]byte{}}
	seen := map[string]bool{}
	archive := tar.NewReader(zipped)
	for {
		head, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if len(seen) == 0 {
				return c, ErrNotBackup
			}
			return c, damaged(err)
		}
		if len(seen) == 0 && head.Name != ManifestName {
			return c, ErrNotBackup
		}
		if head.Typeflag != tar.TypeReg || seen[head.Name] {
			return c, fmt.Errorf("unexpected entry %q in the backup", head.Name)
		}
		seen[head.Name] = true
		if err := c.take(head, archive, historyPath); err != nil {
			return c, err
		}
	}
	// The checksum is at the end of the gzip stream, past the tar's.
	if _, err := io.Copy(io.Discard, io.LimitReader(zipped, maxText)); err != nil {
		return c, damaged(err)
	}
	if !seen[ManifestName] {
		return c, ErrNotBackup
	}
	if !seen[ConfigName] || len(c.Profiles) != c.Manifest.Profiles || (c.History != "") != c.Manifest.History {
		return c, errors.New("the backup is not complete")
	}
	return c, nil
}

func damaged(err error) error { return fmt.Errorf("the backup is damaged or cut short: %w", err) }

// take reads one file of the archive.
func (c *Contents) take(head *tar.Header, r io.Reader, historyPath string) error {
	if head.Name == HistoryName {
		if head.Size > maxHistory {
			return errors.New("the history in the backup is too large")
		}
		if err := saveNew(historyPath, r); err != nil {
			return err
		}
		c.History = historyPath
		return nil
	}
	if head.Size > maxText {
		return fmt.Errorf("%s in the backup is too large", head.Name)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return damaged(err)
	}
	profile, isProfile := strings.CutPrefix(head.Name, ProfileDir+"/")
	switch {
	case head.Name == ManifestName:
		if err := yaml.Unmarshal(data, &c.Manifest); err != nil || c.Manifest.Format < 1 {
			return ErrNotBackup
		}
		if c.Manifest.Format > Format {
			return fmt.Errorf("the backup is from a newer HelioDash (%s): update this one first", c.Manifest.Version)
		}
	case head.Name == ConfigName:
		c.Config = data
	case head.Name == CounterName:
		c.Counter = data
	case isProfile:
		if len(c.Profiles) == maxProfiles {
			return errors.New("too many profiles in the backup")
		}
		c.Profiles[profile] = data
	default:
		return fmt.Errorf("unexpected entry %q in the backup", head.Name)
	}
	return nil
}

func saveNew(path string, r io.Reader) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, r)
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, gzip.ErrChecksum) {
		err = damaged(err)
	}
	return errors.Join(err, file.Sync(), file.Close())
}
