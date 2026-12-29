// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
)

// Where the panel can be opened from.
const (
	AccessLocal   = "local"   // this computer only
	AccessNetwork = "network" // every computer that reaches this one
	AccessCustom  = "custom"  // an address of the owner's own in the file
)

// PanelAccess says where the panel can be opened from.
type PanelAccess struct {
	// Managed names what decides the address in place of HelioDash,
	// "container" or "home assistant add-on"; empty when it is HelioDash.
	Managed string `json:"managed,omitempty"`
	Scope   string `json:"scope"`
	Port    int    `json:"port"`
	Listen  string `json:"listen"`
	// URL opens the panel, with the address of this computer in the network
	// where that is known.
	URL string `json:"url,omitempty"`
	// Restart reports that the saved address is not yet the one in use.
	Restart bool `json:"restart"`
}

// PanelAccessController reads and changes where the panel listens.
type PanelAccessController interface {
	PanelAccess() PanelAccess
	SetPanelAccess(scope string, port int) (PanelAccess, error)
}

// WithPanelAccess serves the panel's address from c.
func (h *Handler) WithPanelAccess(c PanelAccessController) *Handler {
	h.panelAccess = c
	return h
}

// handleGetAccess serves GET /api/v1/access, the owner's.
func (h *Handler) handleGetAccess(w http.ResponseWriter, _ *http.Request) {
	if h.panelAccess == nil {
		writeError(w, http.StatusNotFound, "the panel's address cannot be changed")
		return
	}
	writeJSON(w, http.StatusOK, h.panelAccess.PanelAccess())
}

// handleSetAccess serves PUT /api/v1/access, the owner's.
func (h *Handler) handleSetAccess(w http.ResponseWriter, r *http.Request) {
	if h.panelAccess == nil {
		writeError(w, http.StatusNotFound, "the panel's address cannot be changed")
		return
	}
	var wanted struct {
		Scope string `json:"scope"`
		Port  int    `json:"port"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&wanted); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	access, err := h.panelAccess.SetPanelAccess(wanted.Scope, wanted.Port)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, access)
}
