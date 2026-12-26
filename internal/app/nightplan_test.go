// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/outages"
)

// TestNightPlan: before a planned outage the night charges to 100% from its
// start; else it keeps its target and starts late.
func TestNightPlan(t *testing.T) {
	queue := outages.SourceConfig{Type: outages.TypeYasno, Region: "25", DSO: "902", Group: "3.1"}
	now := time.Now()
	night := chargeWindow{start: now, end: now.Add(8 * time.Hour)}
	for _, tc := range []struct {
		name    string
		full    bool
		outage  time.Duration // from now
		early   bool
		percent int
	}{
		{"an outage in the night", true, 7 * time.Hour, true, 100},
		{"an outage the next day", true, 14 * time.Hour, true, 100},
		{"an outage two days on", true, 50 * time.Hour, false, 95},
		{"not asked for", false, 7 * time.Hour, false, 95},
	} {
		cfg := config.Default()
		cfg.Outages.Sources = []outages.SourceConfig{queue}
		cfg.StormCharge.Night.TargetSOC = 95
		cfg.StormCharge.Night.FullBeforeOutage = tc.full
		a := &App{outages: openOutageCache(filepath.Join(t.TempDir(), "outages.json"))}
		start := now.Add(tc.outage)
		a.outages.store(queue, outages.Result{Events: []outages.Event{{Start: start, End: start.Add(2 * time.Hour), Kind: outages.KindPlanned}}}, now)
		plan, target, _ := a.nightPlan(cfg, night)
		if plan.early != tc.early || target != tc.percent {
			t.Errorf("%s: early %v, target %d", tc.name, plan.early, target)
		}
	}
}
