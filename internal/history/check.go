// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package history

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Span is the time a history covers; zero without a value.
type Span struct{ From, To time.Time }

// Check opens the database at path, which must not be in use, brings it to
// the current layout, checks it whole and returns the time it covers.
func Check(ctx context.Context, path string) (Span, error) {
	store, err := Open(path)
	if err != nil {
		return Span{}, err
	}
	defer store.Close()
	var result string
	if err := store.db.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&result); err != nil {
		return Span{}, fmt.Errorf("check the history: %w", err)
	}
	if result != "ok" {
		return Span{}, fmt.Errorf("the history is damaged: %s", result)
	}
	var from, to sql.NullInt64
	if err := store.db.QueryRowContext(ctx, `SELECT min(hour), max(hour) FROM hours`).Scan(&from, &to); err != nil {
		return Span{}, fmt.Errorf("check the history: %w", err)
	}
	if !from.Valid || !to.Valid {
		return Span{}, nil
	}
	return Span{From: time.Unix(from.Int64*3600, 0), To: time.Unix((to.Int64+1)*3600, 0)}, nil
}
