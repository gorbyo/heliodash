// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gorbyo/heliodash/internal/homeassistant"
)

// DashboardSyncer keeps HelioDash's dashboard in Home Assistant.
type DashboardSyncer interface {
	State() homeassistant.DashboardState
	Sync(ctx context.Context, title, dashboardYAML string, create bool) (homeassistant.SyncResult, error)
}

// WithHomeAssistantDashboard lets the owner put the panel's Home Assistant
// dashboard into Home Assistant, as an add-on can.
func (h *Handler) WithHomeAssistantDashboard(syncer DashboardSyncer) *Handler {
	h.haDashboard = syncer
	return h
}

func (h *Handler) haDashboardRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/homeassistant/dashboard", h.handleHADashboardState)
	mux.HandleFunc("POST /api/v1/homeassistant/dashboard", h.handleHADashboardSync)
}

func (h *Handler) handleHADashboardState(w http.ResponseWriter, _ *http.Request) {
	if h.haDashboard == nil {
		writeJSON(w, http.StatusOK, map[string]any{"available": false})
		return
	}
	state := h.haDashboard.State()
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "managed": state.Managed, "urlPath": state.URLPath})
}

// handleHADashboardSync takes the dashboard the panel made, with entities
// given as uid:<unique ID>. With create it makes the dashboard; without, it
// only updates the one HelioDash keeps.
func (h *Handler) handleHADashboardSync(w http.ResponseWriter, r *http.Request) {
	if h.haDashboard == nil {
		writeError(w, http.StatusNotFound, "home assistant dashboards need the add-on")
		return
	}
	var payload struct {
		Title  string `json:"title"`
		YAML   string `json:"yaml"`
		Create bool   `json:"create"`
	}
	defer r.Body.Close()
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if payload.Title == "" {
		payload.Title = "HelioDash"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	result, err := h.haDashboard.Sync(ctx, payload.Title, payload.YAML, payload.Create)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}
