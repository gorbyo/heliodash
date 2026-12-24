// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package history

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const (
	// ChangeWrite is the kind of a write to a device, ChangeConfig that of a
	// changed setting of HelioDash itself.
	ChangeWrite  = "write"
	ChangeConfig = "config"
)

// maxChanges is how many changes are kept, the latest ones: an automation
// that writes every few minutes must not fill the disk.
const maxChanges = 10000

const changesSchema = `
CREATE TABLE IF NOT EXISTS changes (
	id     INTEGER PRIMARY KEY,
	time   INTEGER NOT NULL, -- Unix time
	kind   TEXT NOT NULL,
	source TEXT NOT NULL,    -- device ID, or system for HelioDash's settings
	data   TEXT NOT NULL     -- ChangeData as JSON
);
CREATE INDEX IF NOT EXISTS changes_time ON changes (time);
`

// Change is an entry of the audit log.
type Change struct {
	ID     int64
	Time   time.Time
	Kind   string
	Source string
	ChangeData
}

// ChangeData is what changed, by whom and how it went.
type ChangeData struct {
	// Origin is what asked for the change, such as the panel.
	Origin string `json:"origin"`
	// Device is the device's name then.
	Device string `json:"device,omitempty"`
	// Item is the point's ID or the setting's path, and Name the point's
	// name.
	Item string `json:"item"`
	Name string `json:"name,omitempty"`
	// Old and New are the values as shown, empty when not known.
	Old  string `json:"old,omitempty"`
	New  string `json:"new,omitempty"`
	Unit string `json:"unit,omitempty"`
	// Result is how a write to a device went, and Detail its error.
	Result string `json:"result,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// AddChanges stores changes, all or none, and drops the oldest past
// maxChanges.
func (s *Store) AddChanges(ctx context.Context, changes []Change) error {
	if len(changes) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range changes {
		data, err := json.Marshal(c.ChangeData)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO changes (time, kind, source, data) VALUES (?, ?, ?, ?)`,
			c.Time.Unix(), c.Kind, c.Source, string(data)); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM changes WHERE id <= (SELECT MAX(id) FROM changes) - ?`, maxChanges); err != nil {
		return err
	}
	return tx.Commit()
}

// Changes returns at most limit changes from from until to, the latest
// first; source, if not empty, picks those of one device.
func (s *Store) Changes(ctx context.Context, source string, from, to time.Time, limit int) ([]Change, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, time, kind, source, data FROM changes
		WHERE time >= ? AND time <= ? AND (? = '' OR source = ?) ORDER BY time DESC, id DESC LIMIT ?`,
		from.Unix(), to.Unix(), source, source, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Change{}
	for rows.Next() {
		var c Change
		var at int64
		var data string
		if err := rows.Scan(&c.ID, &at, &c.Kind, &c.Source, &data); err != nil {
			return nil, err
		}
		c.Time = time.Unix(at, 0)
		if err := json.Unmarshal([]byte(data), &c.ChangeData); err != nil {
			return nil, fmt.Errorf("change %d: %w", c.ID, err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
