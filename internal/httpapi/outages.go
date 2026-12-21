package httpapi

import (
	"net/http"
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
func (h *Handler) handleOutages(w http.ResponseWriter, _ *http.Request) {
	provider, ok := h.status.(OutagesProvider)
	if !ok {
		writeJSON(w, http.StatusOK, outages.Overview{})
		return
	}
	writeJSON(w, http.StatusOK, provider.Outages())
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
