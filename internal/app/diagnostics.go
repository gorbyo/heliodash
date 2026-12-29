// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"log"
	"os"
	"slices"
	"time"

	"github.com/gorbyo/heliodash/internal/diagnostics"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/supervisor"
)

const (
	diagnosticsEventsFor = 7 * 24 * time.Hour
	diagnosticsMaxEvents = 50
)

// KeepLog makes the diagnostics report show the lines kept in l. Call it
// before Run.
func (a *App) KeepLog(l *diagnostics.Log) { a.log = l }

// Diagnostics returns a report on the installation without secrets and
// addresses, for a bug report.
func (a *App) Diagnostics(ctx context.Context) ([]byte, error) {
	cfg, now := a.GetConfig(), time.Now()
	in := diagnostics.Input{
		Now: now, StartedAt: a.startedAt, Build: a.build, Install: installKind(),
		Config: cfg, Services: a.GetStateSnapshot().Services, Log: a.log.Lines(),
	}
	for _, dev := range cfg.Devices {
		drv := a.DeviceDriver(dev.ID)
		if drv == nil {
			continue
		}
		snapshot, _ := a.DeviceSnapshot(dev.ID)
		in.Devices = append(in.Devices, diagnostics.Device{
			Config: dev, Kind: string(driver.KindOf(drv)), Features: driver.FeatureNames(drv),
			Catalog: drv.Catalog(), Snapshot: snapshot, ProfileYAML: modbusprofile.UserSource(drv.Profile()),
			Link: a.quality.Device(dev.ID).Hours(now),
		})
	}
	if a.history != nil {
		events, err := a.history.Events(ctx, now.Add(-diagnosticsEventsFor), now)
		if err != nil {
			// The rest of the report is still of use, maybe because of this.
			log.Printf("history: read the events for diagnostics: %v", err)
		}
		events = slices.DeleteFunc(events, func(ev history.Event) bool {
			return ev.Kind != history.EventFault && ev.Kind != history.EventOffline
		})
		in.Events = events[:min(len(events), diagnosticsMaxEvents)]
	}
	return diagnostics.Report(in)
}

// installOther is the installKind of HelioDash that runs as a program of its
// own, not in a container.
const installOther = "other"

// installKind names how HelioDash runs.
func installKind() string {
	if supervisor.FromEnv() != nil {
		return "home assistant add-on"
	}
	for _, path := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(path); err == nil {
			return "container"
		}
	}
	return installOther
}
