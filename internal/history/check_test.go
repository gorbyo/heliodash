// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package history

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCheck(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "h.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO series VALUES (1, 'system', 'x');
		INSERT INTO hours (series, hour, count, avg, min, max) VALUES (1, 100, 1, 1, 1, 1), (1, 105, 1, 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	store.Close()
	span, err := Check(ctx, path)
	if err != nil || span.From.Unix() != 100*3600 || span.To.Unix() != 106*3600 {
		t.Errorf("%+v, %v", span, err)
	}
	if _, err := os.Stat(path + "-wal"); err == nil {
		t.Error("a write-ahead log is left beside the database")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string][]byte{"text": []byte("not a database, but long enough to be read as one"), "cut": data[:len(data)/2]} {
		bad := filepath.Join(t.TempDir(), "bad.db")
		if err := os.WriteFile(bad, text, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Check(ctx, bad); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	empty := filepath.Join(t.TempDir(), "empty.db")
	if span, err := Check(ctx, empty); err != nil || !span.From.IsZero() {
		t.Errorf("empty: %+v, %v", span, err)
	}
}
