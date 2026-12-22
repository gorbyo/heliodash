// Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0, from SPDG/srne-inverter-to-mqtt).
// Distributed as part of HelioDash; see NOTICE and LICENSES/Apache-2.0.txt.

package buildinfo

type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"buildDate"`
}

var (
	Version   = "dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)
