// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/metrics"
)

// TestTariffLoopStartsWithTheCosts wants the costs as soon as the loop
// runs, for a tariff without a currency too.
func TestTariffLoopStartsWithTheCosts(t *testing.T) {
	app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
	cfg := config.Default()
	cfg.Tariff = config.TariffConfig{DayPrice: 2.64}
	if err := app.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	store, err := history.Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	app.history = store

	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- app.tariffLoop(ctx) }()
	defer func() {
		stop()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	}()

	costs := map[string]bool{}
	for deadline := time.Now().Add(3 * time.Second); len(costs) < 2 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		for _, value := range app.tariffValues(app.GetConfig(), time.Now()) {
			if value.Canonical == metrics.GridCostToday || value.Canonical == metrics.GridCostMonth {
				costs[value.Canonical] = value.Unit == ""
			}
		}
	}
	if !costs[metrics.GridCostToday] || !costs[metrics.GridCostMonth] {
		t.Fatalf("costs = %v, want today's and the month's without a unit", costs)
	}
}
