// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/ahcounter"
	"github.com/gorbyo/heliodash/internal/backup"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
)

// snapshotName is the copy of the history while a backup is made.
const snapshotName = "history.db.backup-tmp"

// Backup puts the installation's data into an archive and returns a function
// that writes it, so that what fails does before the first byte. The secrets
// of the configuration are left out unless wanted.
func (a *App) Backup(ctx context.Context, secrets bool) (write func(io.Writer) error, done func(), err error) {
	a.backupMu.Lock()
	snapshot := filepath.Join(filepath.Dir(a.configPath), snapshotName)
	done = func() {
		if err := os.Remove(snapshot); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("backup: %v", err)
		}
		a.backupMu.Unlock()
	}
	contents, err := a.backupContents(ctx, secrets, snapshot)
	if err != nil {
		done()
		return nil, nil, err
	}
	with := "without the secrets"
	if secrets {
		with = "with the secrets"
	}
	log.Printf("backup made %s", with)
	return func(w io.Writer) error { return backup.Write(w, contents) }, done, nil
}

func (a *App) backupContents(ctx context.Context, secrets bool, snapshot string) (backup.Contents, error) {
	cfg := a.GetConfig()
	c := backup.Contents{Manifest: backup.Manifest{Version: a.build.Version, Created: time.Now().Truncate(time.Second)}}
	for _, dev := range cfg.Devices {
		c.Manifest.Devices = append(c.Manifest.Devices, dev.ID)
	}
	if !secrets {
		cfg, c.Manifest.Hidden = cfg.ForBackup()
	}
	var err error
	if c.Config, err = yaml.Marshal(&cfg); err != nil {
		return c, err
	}
	if c.Profiles, err = profileFiles(ProfileDir(a.configPath)); err != nil {
		return c, err
	}
	c.Counter, err = os.ReadFile(ahcounter.Path(a.configPath))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return c, err
	}
	if a.history != nil {
		if !a.flushHistory(ctx, historyFlushTimeout) {
			log.Printf("backup: the last minutes of the history are not in it")
		}
		if err := a.history.Snapshot(ctx, snapshot); err != nil {
			return c, err
		}
		c.History = snapshot
	}
	return c, nil
}

// profileFiles reads the user's profiles, vendor/model.yaml.
func profileFiles(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	// An os.Root keeps links from leading out of the folder.
	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return files, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	names, err := fs.Glob(root.FS(), "*/*.y*ml")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if !modbusprofile.ValidFileName(name) {
			continue // HelioDash does not find it by any name
		}
		data, err := fs.ReadFile(root.FS(), name)
		if err != nil {
			return nil, err
		}
		files[name] = data
	}
	return files, nil
}
