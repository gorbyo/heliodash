// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"context"
	"io"
	"log"
	"net/http"
	"time"
)

// BackupProvider makes an archive of the installation's data. write writes
// it; done frees what it took, and must be called.
type BackupProvider interface {
	Backup(ctx context.Context, secrets bool) (write func(io.Writer) error, done func(), err error)
}

// WithBackup serves backups made by p.
func (h *Handler) WithBackup(p BackupProvider) *Handler {
	h.backup = p
	return h
}

// handleBackup serves GET /api/v1/backup, the owner's: guestPaths does not
// have it. With ?secrets=1 the archive holds the passwords and tokens.
func (h *Handler) handleBackup(w http.ResponseWriter, r *http.Request) {
	if h.backup == nil {
		writeError(w, http.StatusNotFound, "backups are not available")
		return
	}
	write, done, err := h.backup.Backup(r.Context(), r.URL.Query().Get("secrets") == "1")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer done()
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="heliodash-backup-`+time.Now().Format("2006-01-02-1504")+`.tar.gz"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := write(w); err != nil {
		log.Printf("backup: %v", err)
		// The browser must not take a part of the archive for a whole one.
		panic(http.ErrAbortHandler)
	}
}
