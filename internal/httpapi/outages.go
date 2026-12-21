package httpapi

import (
	"net/http"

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

// handleOutageRegions serves GET /api/v1/outages/regions with the regions
// each source serves, for the panel.
func (h *Handler) handleOutageRegions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string][]outages.Region{
		outages.TypeYasno:        outages.YasnoRegions,
		outages.TypeOutageDataUA: outages.OutageDataUARegions,
	})
}
