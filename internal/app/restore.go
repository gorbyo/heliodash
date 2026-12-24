// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/gorbyo/heliodash/internal/ahcounter"
	"github.com/gorbyo/heliodash/internal/backup"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/httpapi"
)

// ErrRestore is what Run returns when it stopped for a restore: call
// FinishRestore, then run a new App.
var ErrRestore = errors.New("stopped to restore a backup")

// restoreDirName is the folder next to the configuration that holds a
// checked backup until it is restored.
const restoreDirName = "restore-tmp"

func (a *App) restoreDir() string {
	return filepath.Join(filepath.Dir(a.configPath), restoreDirName)
}

// clearRestore removes what an earlier upload or an interrupted backup left.
func (a *App) clearRestore() {
	for _, path := range []string{a.restoreDir(), filepath.Join(filepath.Dir(a.configPath), snapshotName)} {
		if err := os.RemoveAll(path); err != nil {
			log.Printf("restore: %v", err)
		}
	}
}

// StageRestore reads and checks a whole backup and says what a restore would
// bring. It changes nothing of the installation.
func (a *App) StageRestore(ctx context.Context, r io.Reader) (httpapi.RestorePlan, error) {
	if !a.restoreMu.TryLock() {
		return httpapi.RestorePlan{}, errors.New("another backup is being read")
	}
	defer a.restoreMu.Unlock()
	a.staged = nil
	if err := os.RemoveAll(a.restoreDir()); err != nil {
		return httpapi.RestorePlan{}, err
	}
	plan, err := a.stage(ctx, r)
	if err != nil {
		if err := os.RemoveAll(a.restoreDir()); err != nil {
			log.Printf("restore: %v", err)
		}
		return httpapi.RestorePlan{}, err
	}
	a.staged = &plan
	return plan, nil
}

func (a *App) stage(ctx context.Context, r io.Reader) (httpapi.RestorePlan, error) {
	dir := a.restoreDir()
	plan := httpapi.RestorePlan{ID: rand.Text()}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return plan, err
	}
	contents, err := backup.Read(r, filepath.Join(dir, backup.HistoryName))
	if err != nil {
		return plan, err
	}
	plan.Manifest = contents.Manifest

	cfg, err := config.Parse(contents.Config)
	if err != nil {
		return plan, err
	}
	cfg, plan.Missing = cfg.FromBackup(a.GetConfig(), contents.Manifest.Hidden)
	if _, err := openDriversWith(&cfg, modbusprofile.Files(contents.Profiles).OpenDevice); err != nil {
		return plan, fmt.Errorf("the configuration in the backup: %w", err)
	}
	if err := config.Save(filepath.Join(dir, backup.ConfigName), cfg); err != nil {
		return plan, err
	}
	plan.Devices = []string{}
	for _, dev := range cfg.Devices {
		plan.Devices = append(plan.Devices, dev.Name)
	}

	for name, text := range contents.Profiles {
		if !modbusprofile.ValidFileName(name) {
			return plan, fmt.Errorf("unexpected profile %q in the backup", name)
		}
		path := filepath.Join(dir, backup.ProfileDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return plan, err
		}
		if err := os.WriteFile(path, text, 0o644); err != nil {
			return plan, err
		}
	}
	if contents.Counter != nil {
		counter, err := ahcounter.Restored(contents.Counter)
		if err != nil {
			return plan, err
		}
		if err := os.WriteFile(filepath.Join(dir, backup.CounterName), counter, 0o600); err != nil {
			return plan, err
		}
	}
	if contents.History != "" {
		span, err := history.Check(ctx, contents.History)
		if err != nil {
			return plan, err
		}
		if !span.From.IsZero() {
			plan.HistoryFrom, plan.HistoryTo = &span.From, &span.To
		}
	}
	return plan, nil
}

// ApplyRestore has Run stop so that the backup staged as id is restored.
func (a *App) ApplyRestore(id string) error {
	if !a.restoreMu.TryLock() {
		return errors.New("another backup is being read")
	}
	defer a.restoreMu.Unlock()
	if a.staged == nil || a.staged.ID != id {
		return errors.New("choose the backup file again")
	}
	if a.stormActive() {
		return errors.New("a backup cannot be restored while storm charge is active")
	}
	select {
	case <-a.restore:
		return errors.New("the restore has already begun")
	default:
		log.Printf("restoring the backup of %s", a.staged.Manifest.Created.Format(time.RFC3339))
		close(a.restore)
		return nil
	}
}

// restoreLoop ends the run once a restore is asked for.
func (a *App) restoreLoop(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return nil
	case <-a.restore:
		return ErrRestore
	}
}

// FinishRestore puts the staged data in place after Run has returned
// ErrRestore. When it fails, the installation is as it was.
func (a *App) FinishRestore() httpapi.RestoreResult {
	result := httpapi.RestoreResult{Time: time.Now(), Created: a.staged.Manifest.Created}
	kept, err := "", error(nil)
	// A plan may have started a charge at the last moment. Its settings have
	// to be put back by the installation that changed them.
	if a.stormActive() {
		err = errors.New("storm charge has just started")
	} else {
		kept, err = swapData(a.configPath, a.restoreDir(), time.Now())
	}
	if err != nil {
		log.Printf("restore failed, the data are as before: %v", err)
		result.Error = err.Error()
		return result
	}
	log.Printf("backup restored; the data before it are in %s", kept)
	result.Missing = a.staged.Missing
	result.Kept = filepath.Base(kept)
	return result
}

// KeepRestoreResult has the panel show how the restore before this run went.
func (a *App) KeepRestoreResult(r httpapi.RestoreResult) { a.restored = &r }

// RestoreResult returns how the restore before this run went, nil without
// one.
func (a *App) RestoreResult() *httpapi.RestoreResult { return a.restored }
