// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"context"
	"log"
	"net/http"
)

// DiagnosticsProvider makes a report on the installation that may be posted
// in public.
type DiagnosticsProvider interface {
	Diagnostics(ctx context.Context) ([]byte, error)
}

// WithDiagnostics serves the diagnostics report from p.
func (h *Handler) WithDiagnostics(p DiagnosticsProvider) *Handler {
	h.diagnostics = p
	return h
}

// handleDiagnostics serves GET /api/v1/diagnostics, the owner's: guestPaths
// does not have it.
func (h *Handler) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	if h.diagnostics == nil {
		writeError(w, http.StatusNotFound, "diagnostics are not available")
		return
	}
	report, err := h.diagnostics.Diagnostics(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(report); err != nil {
		log.Printf("diagnostics: %v", err)
	}
}
