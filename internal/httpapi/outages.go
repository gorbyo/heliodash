package httpapi

import (
	"net/http"

	"github.com/gorbyo/heliodash/internal/outages"
)

// OutagesProvider is implemented by a StatusProvider that reads the
// planned outage schedule.
type OutagesProvider interface {
	Outages() outages.Status
}

// handleOutages serves GET /api/v1/outages with the planned outage
// schedule of the configured queue, configured false without one.
func (h *Handler) handleOutages(w http.ResponseWriter, _ *http.Request) {
	provider, ok := h.status.(OutagesProvider)
	if !ok {
		writeJSON(w, http.StatusOK, outages.Status{})
		return
	}
	writeJSON(w, http.StatusOK, provider.Outages())
}

// handleOutageRegions serves GET /api/v1/outages/regions with the regions
// each source serves, for the panel.
func (h *Handler) handleOutageRegions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string][]outages.Region{
		outages.SourceYasno:        outages.YasnoRegions,
		outages.SourceOutageDataUA: outages.OutageDataUARegions,
	})
}
