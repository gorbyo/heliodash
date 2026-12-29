// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package history

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	// EventOutage is the kind of a time without grid power.
	EventOutage = "outage"
	// EventCharge is the kind of a storm charge session.
	EventCharge = "charge"
	// EventFault is the kind of a fault a device reports.
	EventFault = "fault"
	// EventOffline is the kind of a time a device does not answer.
	EventOffline = "offline"
)

// eventsVersion is the database's user_version once the events before the
// table existed were worked out from the minute averages.
const eventsVersion = 1

const eventsSchema = `
CREATE TABLE IF NOT EXISTS events (
	id     INTEGER PRIMARY KEY,
	kind   TEXT NOT NULL,
	source TEXT NOT NULL,
	start  INTEGER NOT NULL, -- Unix time
	end    INTEGER,          -- Unix time, NULL while it lasts
	data   TEXT NOT NULL     -- EventData as JSON
);
CREATE INDEX IF NOT EXISTS events_start ON events (start);
`

// Event is something that lasted for a time, such as an outage. End is nil
// while it lasts.
type Event struct {
	ID     int64
	Kind   string
	Source string
	Start  time.Time
	End    *time.Time
	EventData
}

// EventData is what is known of an event besides its time; a nil field is
// not known.
type EventData struct {
	// StartSOC and EndSOC are the system battery's state of charge.
	StartSOC *float64 `json:"startSoc,omitempty"`
	EndSOC   *float64 `json:"endSoc,omitempty"`
	// Planned says whether a schedule had the outage.
	Planned *bool `json:"planned,omitempty"`
	// Trigger, TargetSOC and Result are a storm charge's: what started it,
	// what it charged to and how it ended.
	Trigger   string `json:"trigger,omitempty"`
	TargetSOC int    `json:"targetSoc,omitempty"`
	Result    string `json:"result,omitempty"`
	// Name is the device's name when its fault or silence began.
	Name string `json:"name,omitempty"`
	// Detail is for the owner only, such as a fault code.
	Detail string `json:"detail,omitempty"`
	// StartApprox and EndApprox mark a time that was not seen as it came,
	// as while HelioDash was off.
	StartApprox bool `json:"startApprox,omitempty"`
	EndApprox   bool `json:"endApprox,omitempty"`
}

// durably runs write so that it is on the disk when it returns. The rest of
// the history may lose its last minutes with the power; an outage is just
// when that happens, so its start must not.
func (s *Store) durably(ctx context.Context, write func(*sql.Conn) error) (err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA synchronous = FULL`); err != nil {
		return err
	}
	defer func() {
		_, resetErr := conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA synchronous = NORMAL`)
		err = errors.Join(err, resetErr)
	}()
	return write(conn)
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func insertEvent(ctx context.Context, to execer, ev Event) (int64, error) {
	data, err := json.Marshal(ev.EventData)
	if err != nil {
		return 0, err
	}
	result, err := to.ExecContext(ctx, `INSERT INTO events (kind, source, start, end, data) VALUES (?, ?, ?, ?, ?)`,
		ev.Kind, ev.Source, ev.Start.Unix(), unixOrNil(ev.End), string(data))
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func unixOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

// AddEvent stores an event and returns it with its ID.
func (s *Store) AddEvent(ctx context.Context, ev Event) (Event, error) {
	err := s.durably(ctx, func(conn *sql.Conn) error {
		id, err := insertEvent(ctx, conn, ev)
		ev.ID = id
		return err
	})
	if err == nil && s.onEvent != nil {
		s.onEvent(ev)
	}
	return ev, err
}

// UpdateEvent stores the end, if any, and the data of an event.
func (s *Store) UpdateEvent(ctx context.Context, ev Event) error {
	data, err := json.Marshal(ev.EventData)
	if err != nil {
		return err
	}
	err = s.durably(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `UPDATE events SET end = ?, data = ? WHERE id = ?`, unixOrNil(ev.End), string(data), ev.ID)
		return err
	})
	if err == nil && ev.End != nil && s.onEvent != nil {
		s.onEvent(ev)
	}
	return err
}

// OnEvent makes fn hear of every event that AddEvent stores and that
// UpdateEvent ends. Set it before the store is used.
func (s *Store) OnEvent(fn func(Event)) { s.onEvent = fn }

// DeleteEvent removes an event that turned out not to have happened.
func (s *Store) DeleteEvent(ctx context.Context, id int64) error {
	return s.durably(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `DELETE FROM events WHERE id = ?`, id)
		return err
	})
}

// OpenEvent returns the latest event of a kind that still lasts, or nil.
func (s *Store) OpenEvent(ctx context.Context, kind string) (*Event, error) {
	return s.oneEvent(ctx, `kind = ? AND end IS NULL ORDER BY start DESC LIMIT 1`, kind)
}

// OpenEvents returns the events of a kind that still last.
func (s *Store) OpenEvents(ctx context.Context, kind string) ([]Event, error) {
	return s.queryEvents(ctx, `kind = ? AND end IS NULL ORDER BY start`, kind)
}

// LastEvent returns the latest event of a kind, or nil.
func (s *Store) LastEvent(ctx context.Context, kind string) (*Event, error) {
	return s.oneEvent(ctx, `kind = ? ORDER BY start DESC, id DESC LIMIT 1`, kind)
}

func (s *Store) oneEvent(ctx context.Context, where string, args ...any) (*Event, error) {
	events, err := s.queryEvents(ctx, where, args...)
	if err != nil || len(events) == 0 {
		return nil, err
	}
	return &events[0], nil
}

// Events returns the events that lasted at some time between from and to,
// the latest first.
func (s *Store) Events(ctx context.Context, from, to time.Time) ([]Event, error) {
	return s.queryEvents(ctx, `start < ? AND (end IS NULL OR end > ?) ORDER BY start DESC, id DESC`, to.Unix(), from.Unix())
}

func (s *Store) queryEvents(ctx context.Context, where string, args ...any) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, source, start, end, data FROM events WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var ev Event
		var start int64
		var end sql.NullInt64
		var data string
		if err := rows.Scan(&ev.ID, &ev.Kind, &ev.Source, &start, &end, &data); err != nil {
			return nil, err
		}
		ev.Start = time.Unix(start, 0)
		if end.Valid {
			t := time.Unix(end.Int64, 0)
			ev.End = &t
		}
		if err := json.Unmarshal([]byte(data), &ev.EventData); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.ID, err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// EventsImported reports whether ImportEvents ran on this database.
func (s *Store) EventsImported(ctx context.Context) (bool, error) {
	var version int
	err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version)
	return version >= eventsVersion, err
}

// ImportEvents stores the events worked out from the history, once: all of
// them or none.
func (s *Store) ImportEvents(ctx context.Context, events []Event) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, ev := range events {
		if _, err := insertEvent(ctx, tx, ev); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, eventsVersion)); err != nil {
		return err
	}
	return tx.Commit()
}
