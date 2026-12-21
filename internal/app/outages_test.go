package app

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/outages"
)

func TestOutageCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml.outages.json")
	now := time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)
	queue := outages.SourceConfig{Type: outages.TypeYasno, Region: "25", DSO: "902", Group: "3.1"}
	cal := outages.SourceConfig{Type: outages.TypeICal, URL: "https://example.com/a.ics"}
	sources := []outages.SourceConfig{queue, cal}

	c := openOutageCache(path)
	if due := c.due(sources, now); len(due) != 2 {
		t.Fatalf("due %v", due)
	}
	c.store(queue, outages.Result{Events: []outages.Event{{Start: now.Add(time.Hour), End: now.Add(3 * time.Hour), Kind: outages.KindPlanned}}}, now)
	if !c.fail(cal, errors.New("offline"), now) || c.fail(cal, errors.New("offline"), now) {
		t.Error("a repeated error reported as new")
	}
	c.save(sources)
	if due := c.due(sources, now.Add(time.Minute)); len(due) != 0 {
		t.Errorf("due a minute later %v", due)
	}
	if due := c.due(sources, now.Add(3*time.Minute)); len(due) != 1 || due[0] != cal {
		t.Errorf("due after the retry %v", due)
	}

	// A restart has the reading, and a source taken out is dropped.
	reopened := openOutageCache(path)
	o := reopened.overview(sources, now)
	if len(o.Sources) != 2 || o.Sources[0].FetchedAt == nil || o.Sources[1].FetchedAt != nil {
		t.Fatalf("sources %+v", o.Sources)
	}
	if ev, ok := o.Next(now); !ok || !ev.Start.Equal(now.Add(time.Hour)) {
		t.Errorf("next %+v %v", ev, ok)
	}
	reopened.save([]outages.SourceConfig{cal})
	if o := openOutageCache(path).overview([]outages.SourceConfig{queue}, now); o.Sources[0].FetchedAt != nil {
		t.Error("a source taken out was kept")
	}
}
