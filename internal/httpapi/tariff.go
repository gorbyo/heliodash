// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gorbyo/heliodash/internal/tariff"
)

// TariffProvider is implemented by a StatusProvider that prices the grid
// energy by the configured tariff.
type TariffProvider interface {
	GridCost(ctx context.Context, days int) (tariff.Report, error)
}

const (
	defaultCostDays = 31
	maxCostDays     = 62
)

// handleTariffCost serves GET /api/v1/tariff/cost?days= with the grid
// import and its cost per day, today and this month, by HelioDash's local
// time, in which the tariff zones are set.
func (h *Handler) handleTariffCost(w http.ResponseWriter, r *http.Request) {
	provider, ok := h.status.(TariffProvider)
	if !ok {
		writeError(w, http.StatusNotFound, tariff.ErrNotConfigured.Error())
		return
	}
	days := defaultCostDays
	if value := r.URL.Query().Get("days"); value != "" {
		var err error
		days, err = strconv.Atoi(value)
		if err != nil || days < 1 || days > maxCostDays {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("days must be between 1 and %d", maxCostDays))
			return
		}
	}
	report, err := provider.GridCost(r.Context(), days)
	switch {
	case errors.Is(err, tariff.ErrNotConfigured):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		writeHistoryError(w, err)
	default:
		writeJSON(w, http.StatusOK, report)
	}
}
