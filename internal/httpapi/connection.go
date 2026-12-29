// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gorbyo/heliodash/internal/config"
)

// How a connection test ended.
const (
	// ConnectionOK is a device that answered every request, or a bus that
	// was opened.
	ConnectionOK = "ok"
	// ConnectionPartial is a device that answered some of the requests.
	ConnectionPartial = "partial"
	// ConnectionMismatch is a device that answers, but refuses all requests
	// of the profile.
	ConnectionMismatch = "mismatch"
	ConnectionSilent   = "no_answer"
	ConnectionFailed   = "not_connected"
)

// ConnectionTest is a bus and, unless only the bus is tested, a device on it
// as they stand in the settings form, saved or not.
type ConnectionTest struct {
	Bus    config.BusConfig `json:"bus"`
	Device *struct {
		SlaveID uint8  `json:"slaveId"`
		Profile string `json:"profile"`
	} `json:"device,omitempty"`
}

// ConnectionReport says how a test ended.
type ConnectionReport struct {
	Result string `json:"result"`
	// Text says it in plain words and Hint what to check.
	Text string `json:"text"`
	Hint string `json:"hint,omitempty"`
	// Detail is the exact error.
	Detail string `json:"detail,omitempty"`
	// Values are a few of the values read, to compare with the device's own
	// screen.
	Values []ConnectionValue `json:"values"`
}

// ConnectionValue is a value read in a test.
type ConnectionValue struct {
	Name     string `json:"name"`
	Rendered string `json:"rendered"`
	Unit     string `json:"unit,omitempty"`
}

// ConnectionTester tries a connection without saving it, until ctx is done.
type ConnectionTester interface {
	TestConnection(ctx context.Context, test ConnectionTest) (ConnectionReport, error)
}

// WithConnectionTester serves connection tests from c.
func (h *Handler) WithConnectionTester(c ConnectionTester) *Handler {
	h.connectionTester = c
	return h
}

// handleTestConnection serves POST /api/v1/connection/test, the owner's. A
// test only reads, so the information mode has it too.
func (h *Handler) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	if h.connectionTester == nil {
		writeError(w, http.StatusNotFound, "connections cannot be tested")
		return
	}
	var test ConnectionTest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&test); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	report, err := h.connectionTester.TestConnection(r.Context(), test)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}
