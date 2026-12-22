// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/outages"
	"github.com/gorbyo/heliodash/internal/registers"
)

const (
	// outageRetry is how soon a source is read again after a failure.
	outageRetry = 2 * time.Minute
	// outageLookahead is how far after the night's end an outage raises
	// the night target to 100%.
	outageLookahead = 24 * time.Hour
	// warningAhead is how far ahead a weather warning is published.
	warningAhead = 24 * time.Hour
)

// outageEntry is the last reading of a source.
type outageEntry struct {
	Config    outages.SourceConfig `json:"config"`
	FetchedAt time.Time            `json:"fetchedAt"`
	Result    outages.Result       `json:"result"`
	// Error is why the last read failed, and next when to read again; not
	// saved.
	Error string    `json:"-"`
	next  time.Time `json:"-"`
}

// outageCache keeps each source's last reading, also on disk, so that a
// restart without the internet, as in an outage, still has them.
type outageCache struct {
	path string

	mu      sync.Mutex
	entries map[outages.SourceConfig]*outageEntry
}

func outageCachePath(configPath string) string {
	return configPath + ".outages.json"
}

func openOutageCache(path string) *outageCache {
	c := &outageCache{path: path, entries: map[outages.SourceConfig]*outageEntry{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("outages: %v", err)
		}
		return c
	}
	var saved []*outageEntry
	if err := json.Unmarshal(data, &saved); err != nil {
		log.Printf("outages: ignoring %s: %v", path, err)
		return c
	}
	for _, entry := range saved {
		c.entries[entry.Config] = entry
	}
	return c
}

// due returns the sources to read at now.
func (c *outageCache) due(sources []outages.SourceConfig, now time.Time) []outages.SourceConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []outages.SourceConfig
	for _, source := range sources {
		entry := c.entries[source]
		if entry == nil || !now.Before(entry.next) {
			out = append(out, source)
		}
	}
	return out
}

func (c *outageCache) store(source outages.SourceConfig, r outages.Result, now time.Time) {
	c.mu.Lock()
	c.entries[source] = &outageEntry{Config: source, FetchedAt: now, Result: r, next: now.Add(source.Refresh())}
	c.mu.Unlock()
}

// fail records a failed read and reports whether its error is new.
func (c *outageCache) fail(source outages.SourceConfig, err error, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := c.entries[source]
	if entry == nil {
		entry = &outageEntry{Config: source}
		c.entries[source] = entry
	}
	changed := entry.Error != err.Error()
	entry.Error, entry.next = err.Error(), now.Add(outageRetry)
	return changed
}

// save writes the readings of the sources configured, dropping the others.
func (c *outageCache) save(sources []outages.SourceConfig) {
	c.mu.Lock()
	var saved []*outageEntry
	for _, source := range sources {
		if entry := c.entries[source]; entry != nil && !entry.FetchedAt.IsZero() {
			saved = append(saved, entry)
		}
	}
	for key := range c.entries {
		if !containsSource(sources, key) {
			delete(c.entries, key)
		}
	}
	c.mu.Unlock()
	data, err := json.Marshal(saved)
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(c.path), 0o755); err == nil {
			err = os.WriteFile(c.path, data, 0o600)
		}
	}
	if err != nil {
		log.Printf("outages: save %s: %v", c.path, err)
	}
}

func containsSource(sources []outages.SourceConfig, source outages.SourceConfig) bool {
	for _, s := range sources {
		if s == source {
			return true
		}
	}
	return false
}

// overview puts the sources' last readings together. A weather source
// without the site's coordinates shows no reading, not even one of
// coordinates since removed, and waits for them.
func (c *outageCache) overview(sources []outages.SourceConfig, site outages.Site, now time.Time) outages.Overview {
	c.mu.Lock()
	defer c.mu.Unlock()
	statuses := make([]outages.SourceStatus, 0, len(sources))
	results := make([]*outages.Result, 0, len(sources))
	for _, source := range sources {
		status := outages.SourceStatus{Name: source.Label(), Type: source.Type, Group: source.Group}
		if (source.Type == outages.TypeMeteoalarm || source.Type == outages.TypeNWS) && !site.Valid() {
			status.Error = outages.ErrNoSite.Error()
			statuses = append(statuses, status)
			continue
		}
		if entry := c.entries[source]; entry != nil {
			status.Error = entry.Error
			if !entry.FetchedAt.IsZero() {
				fetched, result := entry.FetchedAt, entry.Result
				status.FetchedAt, status.UpdatedAt, status.Notice = &fetched, result.UpdatedAt, result.Notice
				results = append(results, &result)
			}
		}
		statuses = append(statuses, status)
	}
	return outages.Combine(now, time.Local, statuses, results)
}

// outageLoop reads each source when it is due.
func (a *App) outageLoop(ctx context.Context) error {
	client := &http.Client{Timeout: 20 * time.Second}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	first := time.After(5 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-first:
		case <-ticker.C:
		}
		a.refreshOutages(ctx, client, time.Now())
	}
}

// refreshOutages reads the sources that are due.
func (a *App) refreshOutages(ctx context.Context, client *http.Client, now time.Time) {
	cfg := a.GetConfig()
	sources := cfg.Outages.Sources
	due := a.outages.due(sources, now)
	if len(due) == 0 {
		return
	}
	stored := false
	for _, source := range due {
		result, err := outages.Fetch(ctx, client, source, cfg.Site.Site(), time.Local, now)
		if err != nil {
			if a.outages.fail(source, err, now) {
				log.Printf("outages: %s: %v; trying again every %s", source.Label(), err, outageRetry)
			}
			continue
		}
		a.outages.store(source, result, now)
		stored = true
	}
	if stored {
		a.outages.save(sources)
	}
}

// Outages returns every source's events together, and while the power is
// out, when it is to come back.
func (a *App) Outages() outages.Overview {
	cfg, now := a.GetConfig(), time.Now()
	o := a.outageOverview(cfg, now)
	if state, since := a.grid.status(); state == gridOff {
		if expected, ok := a.expectedEnd(cfg, since, now); ok {
			o.Expected = &expected
		}
	}
	return o
}

func (a *App) outageOverview(cfg config.Config, now time.Time) outages.Overview {
	if !cfg.Outages.Enabled() || a.outages == nil {
		return outages.Overview{Sources: []outages.SourceStatus{}, Events: []outages.Event{}, Days: []outages.Day{}}
	}
	return a.outages.overview(cfg.Outages.Sources, cfg.Site.Site(), now)
}

// outageValues are the planned outage now, the current or next one, and
// the most severe weather warning in force or within a day.
func (a *App) outageValues(cfg config.Config, now time.Time) []registers.DecodedValue {
	if !cfg.Outages.Enabled() || a.outages == nil {
		return nil
	}
	o := a.outageOverview(cfg, now)
	value := func(metric, name, v string) registers.DecodedValue {
		return registers.DecodedValue{
			ID: metric, Canonical: metric, Name: name,
			Group: registers.GroupFast, Component: "sensor", Synthetic: true,
			Value: v, Rendered: v, UpdatedAt: now,
		}
	}
	warning := "none"
	if w, ok := o.Warning(now, warningAhead); ok {
		warning = w.Title
	}
	out := []registers.DecodedValue{value(metrics.WeatherWarning, "Weather warning", warning)}
	ev, scheduled := o.Current(now)
	state := "off"
	if scheduled {
		state = "on"
	}
	out = append(out, value(metrics.OutageScheduled, "Planned outage", state))
	if !scheduled {
		var ok bool
		if ev, ok = o.Next(now); !ok {
			return out
		}
	}
	return append(out,
		value(metrics.OutageStart, "Planned outage start", ev.Start.Format(time.RFC3339)),
		value(metrics.OutageEnd, "Planned outage end", ev.End.Format(time.RFC3339)),
	)
}

// outageAhead reports whether a planned outage holds from the night's
// start to a day after its end.
func (a *App) outageAhead(cfg config.Config, night chargeWindow) bool {
	if !cfg.Outages.Enabled() || a.outages == nil {
		return false
	}
	return a.outageOverview(cfg, time.Now()).Within(night.start, night.end.Add(outageLookahead))
}
