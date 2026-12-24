// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package history

import (
	"context"
	"fmt"
	"os"
)

// Snapshot writes a consistent copy of the database to path while it stays
// in use, replacing a file there. Minutes not yet written are not in it.
func (s *Store) Snapshot(ctx context.Context, path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("copy the history: %w", err)
	}
	return os.Chmod(path, 0o600)
}
