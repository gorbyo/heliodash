// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package httpapi

import (
	"net/http"
	"slices"
	"sort"

	"github.com/gorbyo/heliodash/internal/outages"
)

// OutagesProvider is implemented by a StatusProvider that reads the
// outage sources.
type OutagesProvider interface {
	Outages() outages.Overview
}

// handleOutages serves GET /api/v1/outages with the planned outages and
// weather warnings of every source, configured false without one.
func (h *Handler) handleOutages(w http.ResponseWriter, r *http.Request) {
	provider, ok := h.status.(OutagesProvider)
	if !ok {
		writeJSON(w, http.StatusOK, outages.Overview{})
		return
	}
	overview := provider.Outages()
	if h.isGuest(r) {
		// An error may hold a calendar's URL, with its token, and is the
		// owner's to fix.
		overview.Sources = slices.Clone(overview.Sources)
		for i := range overview.Sources {
			overview.Sources[i].Error = ""
		}
	}
	writeJSON(w, http.StatusOK, overview)
}

// handleOutageOptions serves GET /api/v1/outages/options for the panel:
// the countries a source serves, the sources of each, and the regions of
// the queue schedules.
func (h *Handler) handleOutageOptions(w http.ResponseWriter, _ *http.Request) {
	countries := []string{"US"}
	for code := range outages.MeteoalarmFeeds {
		countries = append(countries, code)
	}
	sort.Strings(countries)
	sources := map[string]outages.Options{}
	for _, code := range countries {
		sources[code] = outages.OptionsFor(code)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"countries": countries,
		"sources":   sources,
		"regions": map[string][]outages.Region{
			outages.TypeYasno:        outages.YasnoRegions,
			outages.TypeOutageDataUA: outages.OutageDataUARegions,
		},
	})
}
