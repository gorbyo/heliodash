// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/backup"
	"github.com/gorbyo/heliodash/internal/config"
)

const (
	// keptPrefix starts the names of the folders, among the configuration
	// backups, with the data that restores replaced.
	keptPrefix = "before-restore-"
	// keptRestores is how many of them stay: more than one, as a restore of
	// the wrong archive may come before that of the right one.
	keptRestores = 3
)

// swapData puts the files staged in dir in the place of the installation's,
// which it moves to a folder of their own and returns. Nothing may have the
// files open. After an error everything is where it was.
//
// The panel's login stays. So does the history when there is none in dir.
func swapData(configPath, dir string, now time.Time) (string, error) {
	home, base := filepath.Dir(configPath), filepath.Base(configPath)
	kept := filepath.Join(config.BackupDir(configPath), keptPrefix+now.UTC().Format("20060102T150405.000Z"))
	if err := os.MkdirAll(kept, 0o700); err != nil {
		return "", err
	}

	var undo []func() error
	move := func(from, to string) error {
		err := os.Rename(from, to)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err == nil {
			undo = append(undo, func() error { return os.Rename(to, from) })
		}
		return err
	}
	err := func() error {
		entries, err := os.ReadDir(home)
		if err != nil {
			return err
		}
		_, err = os.Stat(filepath.Join(dir, backup.HistoryName))
		withHistory := err == nil
		for _, entry := range entries {
			name := entry.Name()
			// The files next to the configuration that start with its name
			// hold the state of the station it describes.
			own := name == base || strings.HasPrefix(name, base+".") || name == backup.ProfileDir
			history := name == backup.HistoryName || name == backup.HistoryName+"-wal" || name == backup.HistoryName+"-shm"
			if own || history && withHistory {
				if err := move(filepath.Join(home, name), filepath.Join(kept, name)); err != nil {
					return err
				}
			}
		}
		for staged, place := range map[string]string{
			backup.CounterName: base + ".battery-counter.yaml",
			backup.HistoryName: backup.HistoryName,
			backup.ProfileDir:  backup.ProfileDir,
			backup.ConfigName:  base,
		} {
			if err := move(filepath.Join(dir, staged), filepath.Join(home, place)); err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		for i := len(undo) - 1; i >= 0; i-- {
			err = errors.Join(err, undo[i]())
		}
		// Empty again, unless something could not be put back.
		_ = os.Remove(kept)
		return "", fmt.Errorf("replace the data: %w", err)
	}
	pruneKept(filepath.Dir(kept))
	return kept, nil
}

// pruneKept removes the oldest data that restores replaced.
func pruneKept(dir string) {
	kept, err := filepath.Glob(filepath.Join(dir, keptPrefix+"*"))
	if err != nil {
		return
	}
	sort.Strings(kept) // the names sort by time
	for len(kept) > keptRestores {
		if err := os.RemoveAll(kept[0]); err != nil {
			log.Printf("restore: %v", err)
		}
		kept = kept[1:]
	}
}
