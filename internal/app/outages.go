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
	// outageRefresh is how often the schedule is read, and outageRetry how
	// soon after a failure.
	outageRefresh = 15 * time.Minute
	outageRetry   = 2 * time.Minute
	// outageLookahead is how far after the night's end an outage raises
	// the night target to 100%.
	outageLookahead = 24 * time.Hour
)

// outageCache keeps the last schedule, also on disk, so that a restart
// without the internet, as in an outage, still has it.
type outageCache struct {
	path string

	mu       sync.Mutex
	key      outages.Config
	schedule *outages.Schedule
	fetched  time.Time
	err      string
}

type outageFile struct {
	Config    outages.Config   `json:"config"`
	FetchedAt time.Time        `json:"fetchedAt"`
	Schedule  outages.Schedule `json:"schedule"`
}

func outageCachePath(configPath string) string {
	return configPath + ".outages.json"
}

func openOutageCache(path string) *outageCache {
	c := &outageCache{path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("outages: %v", err)
		}
		return c
	}
	var file outageFile
	if err := json.Unmarshal(data, &file); err != nil {
		log.Printf("outages: ignoring %s: %v", path, err)
		return c
	}
	c.key, c.schedule, c.fetched = file.Config, &file.Schedule, file.FetchedAt
	return c
}

// current returns the schedule for the configuration, if one was read.
func (c *outageCache) current(cfg outages.Config) (*outages.Schedule, time.Time, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.schedule == nil || c.key != cfg {
		return nil, time.Time{}, c.err
	}
	return c.schedule, c.fetched, c.err
}

func (c *outageCache) store(cfg outages.Config, s outages.Schedule, now time.Time) {
	c.mu.Lock()
	c.key, c.schedule, c.fetched, c.err = cfg, &s, now, ""
	c.mu.Unlock()
	data, err := json.Marshal(outageFile{Config: cfg, FetchedAt: now, Schedule: s})
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(c.path), 0o755); err == nil {
			err = os.WriteFile(c.path, data, 0o600)
		}
	}
	if err != nil {
		log.Printf("outages: save %s: %v", c.path, err)
	}
}

func (c *outageCache) fail(err error) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	changed := c.err != err.Error()
	c.err = err.Error()
	return changed
}

// outageLoop reads the schedule.
func (a *App) outageLoop(ctx context.Context) error {
	client := &http.Client{Timeout: 20 * time.Second}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		timer.Reset(a.refreshOutages(ctx, client))
	}
}

// refreshOutages reads the schedule once and returns when to again.
func (a *App) refreshOutages(ctx context.Context, client *http.Client) time.Duration {
	cfg := a.GetConfig().Outages
	if !cfg.Enabled() {
		return time.Minute
	}
	source := cfg.Outages()
	schedule, err := outages.Fetch(ctx, client, source, time.Local)
	if err != nil {
		if a.outages.fail(err) {
			log.Printf("outages: %v; trying again every %s", err, outageRetry)
		}
		return outageRetry
	}
	a.outages.store(source, schedule, time.Now())
	return outageRefresh
}

// Outages returns the schedule for the API.
func (a *App) Outages() outages.Status {
	cfg := a.GetConfig().Outages
	if !cfg.Enabled() || a.outages == nil {
		return outages.Status{}
	}
	schedule, fetched, errText := a.outages.current(cfg.Outages())
	status := outages.Status{Configured: true, Schedule: schedule, Error: errText}
	if !fetched.IsZero() {
		status.FetchedAt = &fetched
	}
	return status
}

// schedule returns the schedule, if one is configured and was read.
func (a *App) schedule(cfg config.Config) *outages.Schedule {
	if !cfg.Outages.Enabled() || a.outages == nil {
		return nil
	}
	schedule, _, _ := a.outages.current(cfg.Outages.Outages())
	return schedule
}

// outageValues are the planned outage now and the current or next one.
func (a *App) outageValues(cfg config.Config, now time.Time) []registers.DecodedValue {
	schedule := a.schedule(cfg)
	if schedule == nil {
		return nil
	}
	value := func(metric, name, v string) registers.DecodedValue {
		return registers.DecodedValue{
			ID: metric, Canonical: metric, Name: name,
			Group: registers.GroupFast, Component: "sensor", Synthetic: true,
			Value: v, Rendered: v, UpdatedAt: now,
		}
	}
	iv, scheduled := schedule.Current(now)
	state := "off"
	if scheduled {
		state = "on"
	} else {
		var ok bool
		if iv, ok = schedule.Next(now); !ok {
			return []registers.DecodedValue{value(metrics.OutageScheduled, "Planned outage", state)}
		}
	}
	return []registers.DecodedValue{
		value(metrics.OutageScheduled, "Planned outage", state),
		value(metrics.OutageStart, "Planned outage start", iv.Start.Format(time.RFC3339)),
		value(metrics.OutageEnd, "Planned outage end", iv.End.Format(time.RFC3339)),
	}
}

// outageAhead reports whether the schedule shows an outage from the
// night's start to a day after its end.
func (a *App) outageAhead(cfg config.Config, night nightWindow) bool {
	schedule := a.schedule(cfg)
	return schedule != nil && schedule.Within(night.start, night.end.Add(outageLookahead))
}
