// Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0, from SPDG/srne-inverter-to-mqtt).
// Distributed as part of HelioDash; see NOTICE and LICENSES/Apache-2.0.txt.

package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

func Assets() (fs.FS, error) {
	return fs.Sub(embedded, "dist")
}
