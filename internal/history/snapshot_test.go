// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package history

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestSnapshotIsAWorkingDatabase(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	if _, err := store.AddEvent(ctx, Event{Kind: EventOffline, Source: "bms", Start: at}); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "it's a copy.db")
	for range 2 { // the second replaces the first
		if err := store.Snapshot(ctx, copied); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.AddEvent(ctx, Event{Kind: EventOffline, Source: "later", Start: at}); err != nil {
		t.Fatalf("the store after a snapshot: %v", err)
	}
	restored, err := Open(copied)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	events, err := restored.Events(ctx, at.Add(-time.Minute), time.Now())
	if err != nil || len(events) != 1 || events[0].Source != "bms" {
		t.Errorf("events %+v, %v", events, err)
	}
}
