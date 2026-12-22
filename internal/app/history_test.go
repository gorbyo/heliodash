// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/history"
)

func TestFlushHistory(t *testing.T) {
	a := watchdogApp("error", time.Time{})
	a.historyFlush = make(chan chan struct{})
	ctx := context.Background()

	// A loop that does not take the request holds the exit only so long.
	if a.flushHistory(ctx, 20*time.Millisecond) {
		t.Fatal("flushed without a history loop")
	}

	store, err := history.Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	loopCtx, stop := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() { ended <- a.historyLoop(loopCtx, store) }()
	for range 2 {
		if !a.flushHistory(ctx, historyFlushTimeout) {
			t.Fatal("the history loop did not flush")
		}
	}
	stop()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
}
