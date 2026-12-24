// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
)

// maxProfileBytes is far above the largest built-in profile, 26 KB.
const maxProfileBytes = 512 << 10

// What a ProfileChange does to a profile of the user's own.
const (
	ProfileSave   = "save"
	ProfileRemove = "remove"
)

// ProfileChange is a change to a profile of the user's own.
type ProfileChange struct {
	Action string `json:"action"`
	Name   string `json:"name"`
	// Text is the YAML to save.
	Text string `json:"text,omitempty"`
	// ReplaceBuiltIn confirms that the profile takes the place of a built-in
	// one of the same name.
	ReplaceBuiltIn bool `json:"replaceBuiltIn,omitempty"`
	// Forever makes a removal final: no version is kept to restore. It also
	// deletes the version kept of a profile removed before.
	Forever bool `json:"forever,omitempty"`
}

// ProfileReport says what a change does, before it is made.
type ProfileReport struct {
	Name         string      `json:"name"`
	Manufacturer string      `json:"manufacturer,omitempty"`
	Model        string      `json:"model,omitempty"`
	Kind         driver.Kind `json:"kind,omitempty"`
	// Abstract profiles are only bases for others.
	Abstract bool `json:"abstract,omitempty"`
	// Unchanged reports that the same text is saved already.
	Unchanged bool `json:"unchanged,omitempty"`
	// ReplacesBuiltIn reports that the built-in profile of the name is in
	// use now and will not be.
	ReplacesBuiltIn bool `json:"replacesBuiltIn,omitempty"`
	// Points is how many points the profile has, FastReads and SlowReads how
	// many requests a poll of them takes.
	Points    int `json:"points"`
	FastReads int `json:"fastReads"`
	SlowReads int `json:"slowReads"`
	// Writable lists what the profile lets HelioDash write.
	Writable []modbusprofile.WritablePoint `json:"writable"`
	// WritesBefore is how many registers are written before every write.
	WritesBefore int `json:"writesBefore,omitempty"`
	// Features are what HelioDash can do with the device by itself, such as
	// set its clock.
	Features []string `json:"features"`
	// Devices names the configured devices the change reaches at once.
	Devices []string `json:"devices"`
	// Breaks lists what would stop to work.
	Breaks []ProfileBreak `json:"breaks"`
}

// ProfileBreak is a profile that does not load any more after a change.
type ProfileBreak struct {
	Name  string `json:"name"`
	Error string `json:"error"`
	// Device is the configured device that uses the profile; such a change
	// is refused.
	Device string `json:"device,omitempty"`
}

// OwnProfile is a profile in the user's folder.
type OwnProfile struct {
	Name         string `json:"name"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	Abstract     bool   `json:"abstract,omitempty"`
	// Saved is false for a removed profile that can still be restored.
	Saved       bool `json:"saved"`
	HasPrevious bool `json:"hasPrevious"`
	BuiltIn     bool `json:"builtIn"`
	// Error says why the profile does not load.
	Error   string   `json:"error,omitempty"`
	Devices []string `json:"devices"`
}

// ProfileManager changes the user's own profiles.
type ProfileManager interface {
	OwnProfiles() []OwnProfile
	ProfileText(name string) ([]byte, error)
	PreviousProfileText(name string) ([]byte, error)
	CheckProfile(change ProfileChange) (ProfileReport, error)
	ApplyProfile(change ProfileChange) (ProfileReport, error)
}

// WithProfileManager serves the user's own profiles from m.
func (h *Handler) WithProfileManager(m ProfileManager) *Handler {
	h.profileManager = m
	return h
}

// profileRoutes are the owner's: guestPaths has none of them.
func (h *Handler) profileRoutes(mux *http.ServeMux) {
	if h.profileManager == nil {
		return
	}
	mux.HandleFunc("GET /api/v1/profiles/own", h.handleOwnProfiles)
	mux.HandleFunc("GET /api/v1/profiles/text", h.handleProfileText)
	mux.HandleFunc("POST /api/v1/profiles/check", h.handleProfileChange(h.profileManager.CheckProfile))
	mux.HandleFunc("POST /api/v1/profiles/apply", h.handleProfileChange(h.profileManager.ApplyProfile))
}

func (h *Handler) handleOwnProfiles(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"profiles": h.profileManager.OwnProfiles()})
}

// handleProfileText serves the text of a profile: the user's own as it is, a
// built-in one with its bases merged in; with previous=true the user's own
// before its last change.
func (h *Handler) handleProfileText(w http.ResponseWriter, r *http.Request) {
	read := h.profileManager.ProfileText
	if r.URL.Query().Get("previous") == "true" {
		read = h.profileManager.PreviousProfileText
	}
	text, err := read(r.URL.Query().Get("name"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(text)
}

func (h *Handler) handleProfileChange(run func(ProfileChange) (ProfileReport, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var change ProfileChange
		// JSON escapes may make a text longer than it is.
		if err := json.NewDecoder(io.LimitReader(r.Body, 2*maxProfileBytes)).Decode(&change); err != nil || len(change.Text) > maxProfileBytes {
			writeError(w, http.StatusBadRequest, "The profile cannot be read, or is larger than 512 KB.")
			return
		}
		report, err := run(change)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, report)
	}
}
