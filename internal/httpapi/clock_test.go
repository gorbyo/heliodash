// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/inverterclock"
)

// syncedClock records which device's clock was synchronized.
type syncedClock struct {
	InverterClockController
	device string
	err    error
}

func (c *syncedClock) SyncInverterClock(device string) (inverterclock.DateTime, error) {
	c.device = device
	return inverterclock.DateTime{Year: 2026, Month: 12, Day: 30, Hour: 8, Valid: true}, c.err
}

func TestSyncInverterClock(t *testing.T) {
	store := &fakeStore{cfg: config.Config{Devices: []config.DeviceConfig{{ID: "main"}, {ID: "charger"}}}}
	for _, tc := range []struct {
		name, query string
		err         error
		status      int
		device      string
		body        string
	}{
		{"the device asked for", "?device=charger", nil, http.StatusOK, "charger", `"year":2026`},
		{"unknown device", "?device=other", nil, http.StatusNotFound, "", "not configured"},
		{"refused", "?device=main", errors.New("a different time zone"), http.StatusBadRequest, "main", "a different time zone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := &syncedClock{err: tc.err}
			h := &Handler{store: store, clock: clock}
			rec := httptest.NewRecorder()
			h.handleSyncInverterClock(rec, httptest.NewRequest(http.MethodPost, "/api/v1/inverter/clock/sync"+tc.query, nil))
			if rec.Code != tc.status || clock.device != tc.device || !strings.Contains(rec.Body.String(), tc.body) {
				t.Errorf("status %d, device %q, body %s", rec.Code, clock.device, rec.Body)
			}
		})
	}
}
