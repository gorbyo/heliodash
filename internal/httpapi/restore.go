// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gorbyo/heliodash/internal/backup"
)

// maxBackupUpload limits the archive of a restore.
const maxBackupUpload = 1 << 30

// RestorePlan is what a restore of a checked backup would bring.
type RestorePlan struct {
	// ID names the checked backup, so that no other is restored.
	ID       string          `json:"id"`
	Manifest backup.Manifest `json:"manifest"`
	// Devices are the names of its devices.
	Devices     []string   `json:"devices"`
	HistoryFrom *time.Time `json:"historyFrom,omitempty"`
	HistoryTo   *time.Time `json:"historyTo,omitempty"`
	// Missing are the settings whose secrets must be entered again.
	Missing []string `json:"missing,omitempty"`
}

// RestoreResult says how a restore went.
type RestoreResult struct {
	Time time.Time `json:"time"`
	// Created is when the backup was made.
	Created time.Time `json:"created"`
	// Error is empty after success; else nothing was changed.
	Error   string   `json:"error,omitempty"`
	Missing []string `json:"missing,omitempty"`
	// Kept is the folder, in backups, with the data from before.
	Kept string `json:"kept,omitempty"`
}

// Restorer restores a backup in two steps: a check, which changes nothing,
// and the restore, which restarts HelioDash.
type Restorer interface {
	StageRestore(ctx context.Context, r io.Reader) (RestorePlan, error)
	ApplyRestore(id string) error
	RestoreResult() *RestoreResult
}

// WithRestore serves restores by r.
func (h *Handler) WithRestore(r Restorer) *Handler {
	h.restorer = r
	return h
}

// handleCheckBackup serves POST /api/v1/backup/check with an archive as the
// body.
func (h *Handler) handleCheckBackup(w http.ResponseWriter, r *http.Request) {
	if h.restorer == nil {
		writeError(w, http.StatusNotFound, "backups cannot be restored")
		return
	}
	plan, err := h.restorer.StageRestore(r.Context(), http.MaxBytesReader(w, r.Body, maxBackupUpload))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// handleRestore serves POST /api/v1/backup/restore with the id of a checked
// backup.
func (h *Handler) handleRestore(w http.ResponseWriter, r *http.Request) {
	if h.restorer == nil {
		writeError(w, http.StatusNotFound, "backups cannot be restored")
		return
	}
	var request struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := h.restorer.ApplyRestore(request.ID); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "restarting"})
}

// handleRestoreResult serves GET /api/v1/backup/restore: how the last restore
// went, or null when there was none since HelioDash was started.
func (h *Handler) handleRestoreResult(w http.ResponseWriter, _ *http.Request) {
	if h.restorer == nil {
		writeError(w, http.StatusNotFound, "backups cannot be restored")
		return
	}
	writeJSON(w, http.StatusOK, h.restorer.RestoreResult())
}
