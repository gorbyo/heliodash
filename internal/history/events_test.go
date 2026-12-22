// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package history

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestEvents(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 22, 13, 0, 0, 0, time.UTC)
	soc, planned := 95.0, true
	ev, err := store.AddEvent(ctx, Event{Kind: EventOutage, Source: System, Start: start, EventData: EventData{StartSOC: &soc, Planned: &planned}})
	if err != nil {
		t.Fatal(err)
	}
	var sync int
	if err := store.db.QueryRow(`PRAGMA synchronous`).Scan(&sync); err != nil || sync != 1 {
		t.Fatalf("synchronous = %d after an event, want 1 (NORMAL): %v", sync, err)
	}

	// It lasts across a restart.
	store.Close()
	if store, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	open, err := store.OpenEvent(ctx, EventOutage)
	if err != nil || open == nil || open.ID != ev.ID || !open.Start.Equal(start) || *open.StartSOC != 95 || !*open.Planned {
		t.Fatalf("open event = %+v, %v", open, err)
	}

	end, endSOC := start.Add(5*time.Hour), 70.0
	open.End, open.EndSOC = &end, &endSOC
	if err := store.UpdateEvent(ctx, *open); err != nil {
		t.Fatal(err)
	}
	if again, err := store.OpenEvent(ctx, EventOutage); err != nil || again != nil {
		t.Fatalf("after the end: %+v, %v", again, err)
	}
	for _, tc := range []struct {
		from, to time.Time
		want     int
	}{
		{start.Add(time.Hour), start.Add(2 * time.Hour), 1}, // within it
		{start.Add(-time.Hour), start, 0},
		{end, end.Add(time.Hour), 0},
	} {
		events, err := store.Events(ctx, tc.from, tc.to)
		if err != nil || len(events) != tc.want {
			t.Errorf("%v to %v: %d events, want %d: %v", tc.from, tc.to, len(events), tc.want, err)
		}
	}
}

func TestImportEventsRunsOnce(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if done, err := store.EventsImported(ctx); err != nil || done {
		t.Fatalf("new database: imported %v, %v", done, err)
	}
	start := time.Unix(1766000000, 0)
	if err := store.ImportEvents(ctx, []Event{{Kind: EventOutage, Source: System, Start: start}}); err != nil {
		t.Fatal(err)
	}
	if done, err := store.EventsImported(ctx); err != nil || !done {
		t.Fatalf("after the import: imported %v, %v", done, err)
	}
	if open, err := store.OpenEvent(ctx, EventOutage); err != nil || open == nil {
		t.Fatalf("imported event = %+v, %v", open, err)
	}
}

func TestOnEventHearsOfStartsAndEnds(t *testing.T) {
	store, _ := openStore(t)
	ctx := context.Background()
	var heard []bool
	store.OnEvent(func(ev Event) { heard = append(heard, ev.End != nil) })
	ev, err := store.AddEvent(ctx, Event{Kind: EventFault, Source: "inv", Start: time.Unix(1000, 0)})
	if err != nil {
		t.Fatal(err)
	}
	ev.Detail = "another code"
	if err := store.UpdateEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	end := time.Unix(2000, 0)
	ev.End = &end
	if err := store.UpdateEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if len(heard) != 2 || heard[0] || !heard[1] {
		t.Errorf("heard %v", heard)
	}
}
