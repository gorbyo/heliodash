// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package history

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestChanges(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	t0 := time.Unix(1766500000, 0)
	write := Change{Time: t0, Kind: ChangeWrite, Source: "main", ChangeData: ChangeData{
		Origin: "panel", Item: "float_charge_voltage", Name: "Float", Old: "55.2", New: "54.4", Unit: "V", Result: "confirmed"}}
	setting := Change{Time: t0.Add(time.Minute), Kind: ChangeConfig, Source: System, ChangeData: ChangeData{Origin: "mqtt", Item: "a.b", New: "1"}}
	if err := store.AddChanges(ctx, []Change{write, setting}); err != nil {
		t.Fatal(err)
	}
	list := func(source string, limit int) []Change {
		t.Helper()
		got, err := store.Changes(ctx, source, t0.Add(-time.Hour), t0.Add(time.Hour), limit)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := list("", 10); len(got) != 2 || got[0].Item != "a.b" || got[1].ChangeData != write.ChangeData || !got[1].Time.Equal(t0) {
		t.Fatalf("changes = %+v", got)
	}
	if got := list("main", 10); len(got) != 1 || got[0].Source != "main" {
		t.Fatalf("of one device = %+v", got)
	}
	if got := list("", 1); len(got) != 1 {
		t.Fatalf("limited = %+v", got)
	}

	// The oldest go once there are too many.
	many := make([]Change, maxChanges)
	for i := range many {
		many[i] = Change{Time: t0, Kind: ChangeWrite, Source: "x", ChangeData: ChangeData{Item: strconv.Itoa(i)}}
	}
	if err := store.AddChanges(ctx, many); err != nil {
		t.Fatal(err)
	}
	if got := list("", maxChanges+5); len(got) != maxChanges || got[len(got)-1].Item != "0" {
		t.Fatalf("kept %d, oldest %+v", len(got), got[len(got)-1])
	}
}
