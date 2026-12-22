// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

// Package history keeps the canonical metrics of every device and of the
// system view in SQLite: minute averages for a retention period, hourly
// averages, minimums and maximums for good. Events, such as outages, are
// kept for good too, and written at once.
//
// A series is one metric of one source (a device ID or System). Its data is
// stored as one row per hour that holds the hour's 60 minute averages in a
// compact blob next to the hour's statistics; when the minutes pass the
// retention period the blob is dropped and the statistics stay. A row per
// minute would take five to ten times the space.
//
// The hours being recorded are kept in memory and written every
// flushInterval, and on shutdown: each write rewrites a page of every
// series, which on an SD card wears it out. Reads see the hours in memory
// too.
package history

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	_ "modernc.org/sqlite" // registers the pure-Go "sqlite" driver
)

// System is the source name of the system view.
const System = "system"

const minutesPerHour = 60

// flushInterval is how often the hours in memory are written. A host that
// loses power loses at most that much history.
const flushInterval = 10 * time.Minute

const schema = `
CREATE TABLE IF NOT EXISTS series (
	id     INTEGER PRIMARY KEY,
	source TEXT NOT NULL,
	metric TEXT NOT NULL,
	UNIQUE (source, metric)
);
CREATE TABLE IF NOT EXISTS hours (
	series  INTEGER NOT NULL REFERENCES series (id),
	hour    INTEGER NOT NULL, -- Unix time of the hour's start, in hours
	minutes BLOB,             -- 60 float32 minute averages, NaN where none; NULL after retention
	count   INTEGER NOT NULL, -- minutes with a value
	avg     REAL NOT NULL,
	min     REAL NOT NULL,
	max     REAL NOT NULL,
	PRIMARY KEY (series, hour)
) WITHOUT ROWID;
`

// Store is the history database.
type Store struct {
	db *sql.DB
	// onEvent, when set, hears of the events, see OnEvent.
	onEvent func(Event)

	mu     sync.Mutex
	series map[seriesKey]int64
	// pending holds the hours not yet written, by series and hour. Only the
	// recorder changes it, from one goroutine; reads take mu.
	pending map[seriesKey]map[int64]hourRow
}

type seriesKey struct{ source, metric string }

// Open opens or creates the history database at path.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open history %s: %w", path, err)
	}
	// One connection serializes the writes of the recorder and the reads
	// of the web panel; both are small.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema + eventsSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create history schema in %s: %w", path, err)
	}
	return &Store{db: db, series: map[seriesKey]int64{}, pending: map[seriesKey]map[int64]hourRow{}}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// hourRow is one stored hour of one series.
type hourRow struct {
	key     seriesKey
	hour    int64
	minutes [minutesPerHour]float32
}

func emptyMinutes() [minutesPerHour]float32 {
	var m [minutesPerHour]float32
	for i := range m {
		m[i] = float32(math.NaN())
	}
	return m
}

func encodeMinutes(m [minutesPerHour]float32) []byte {
	out := make([]byte, 4*minutesPerHour)
	for i, v := range m {
		binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(v))
	}
	return out
}

func decodeMinutes(blob []byte) ([minutesPerHour]float32, bool) {
	m := emptyMinutes()
	if len(blob) != 4*minutesPerHour {
		return m, false
	}
	for i := range m {
		m[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[4*i:]))
	}
	return m, true
}

// stats returns the count, average, minimum and maximum of the minutes that
// have a value.
func stats(m [minutesPerHour]float32) (count int, avg, lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	var sum float64
	for _, v := range m {
		if math.IsNaN(float64(v)) {
			continue
		}
		f := float64(v)
		count++
		sum += f
		lo = min(lo, f)
		hi = max(hi, f)
	}
	if count == 0 {
		return 0, 0, 0, 0
	}
	return count, sum / float64(count), lo, hi
}

// seriesID returns the ID of a series, creating it when create is set. It
// returns 0 for a series that does not exist.
func (s *Store) seriesID(ctx context.Context, tx *sql.Tx, key seriesKey, create bool) (int64, error) {
	s.mu.Lock()
	id, ok := s.series[key]
	s.mu.Unlock()
	if ok {
		return id, nil
	}
	query := func(q interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}) error {
		return q.QueryRowContext(ctx, `SELECT id FROM series WHERE source = ? AND metric = ?`, key.source, key.metric).Scan(&id)
	}
	var err error
	if tx != nil {
		err = query(tx)
	} else {
		err = query(s.db)
	}
	switch {
	case err == nil:
	case errors.Is(err, sql.ErrNoRows):
		if !create || tx == nil {
			return 0, nil
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO series (source, metric) VALUES (?, ?)`, key.source, key.metric)
		if err != nil {
			return 0, err
		}
		if id, err = result.LastInsertId(); err != nil {
			return 0, err
		}
	default:
		return 0, err
	}
	s.mu.Lock()
	s.series[key] = id
	s.mu.Unlock()
	return id, nil
}

// loadHour returns the minutes of an hour, in memory or stored, or empty
// minutes.
func (s *Store) loadHour(ctx context.Context, key seriesKey, hour int64) ([minutesPerHour]float32, error) {
	s.mu.Lock()
	row, ok := s.pending[key][hour]
	s.mu.Unlock()
	if ok {
		return row.minutes, nil
	}
	id, err := s.seriesID(ctx, nil, key, false)
	if err != nil || id == 0 {
		return emptyMinutes(), err
	}
	var blob []byte
	err = s.db.QueryRowContext(ctx, `SELECT minutes FROM hours WHERE series = ? AND hour = ?`, id, hour).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return emptyMinutes(), nil
	}
	if err != nil {
		return emptyMinutes(), err
	}
	m, _ := decodeMinutes(blob)
	return m, nil
}

// stageHours keeps hours in memory until the next flush, replacing their
// earlier state.
func (s *Store) stageHours(rows []hourRow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range rows {
		hours := s.pending[row.key]
		if hours == nil {
			hours = map[int64]hourRow{}
			s.pending[row.key] = hours
		}
		hours[row.hour] = row
	}
}

// flush writes the hours in memory. Those it wrote leave memory; on an
// error they stay, for the next flush.
func (s *Store) flush(ctx context.Context) error {
	s.mu.Lock()
	var rows []hourRow
	for _, hours := range s.pending {
		for _, row := range hours {
			rows = append(rows, row)
		}
	}
	s.mu.Unlock()
	if err := s.writeHours(ctx, rows); err != nil {
		return err
	}
	// Only the recorder's goroutine stages hours, and it is the one
	// flushing, so nothing changed them meanwhile.
	s.mu.Lock()
	for _, row := range rows {
		delete(s.pending[row.key], row.hour)
		if len(s.pending[row.key]) == 0 {
			delete(s.pending, row.key)
		}
	}
	s.mu.Unlock()
	return nil
}

// storedHour is one hour of a series as reads see it.
type storedHour struct {
	hour     int64
	minutes  [minutesPerHour]float32
	hasMin   bool // the minutes are kept
	count    int
	avg      float64
	min, max float64
}

// hoursOf returns the hours of a series from fromHour to before toHour, in
// order: the stored ones, replaced or joined by those in memory.
func (s *Store) hoursOf(ctx context.Context, key seriesKey, fromHour, toHour int64) ([]storedHour, error) {
	byHour := map[int64]storedHour{}
	id, err := s.seriesID(ctx, nil, key, false)
	if err != nil {
		return nil, err
	}
	if id != 0 {
		rows, err := s.db.QueryContext(ctx,
			`SELECT hour, minutes, count, avg, min, max FROM hours WHERE series = ? AND hour >= ? AND hour < ?`,
			id, fromHour, toHour)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var h storedHour
			var blob []byte
			if err := rows.Scan(&h.hour, &blob, &h.count, &h.avg, &h.min, &h.max); err != nil {
				rows.Close()
				return nil, err
			}
			h.minutes, h.hasMin = decodeMinutes(blob)
			byHour[h.hour] = h
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	for hour, row := range s.pending[key] {
		if hour < fromHour || hour >= toHour {
			continue
		}
		count, avg, lo, hi := stats(row.minutes)
		if count == 0 {
			continue
		}
		byHour[hour] = storedHour{hour: hour, minutes: row.minutes, hasMin: true, count: count, avg: avg, min: lo, max: hi}
	}
	s.mu.Unlock()
	out := make([]storedHour, 0, len(byHour))
	for _, h := range byHour {
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b storedHour) int { return cmp.Compare(a.hour, b.hour) })
	return out, nil
}

// writeHours stores hours in one transaction, replacing their earlier state.
func (s *Store) writeHours(ctx context.Context, rows []hourRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO hours (series, hour, minutes, count, avg, min, max) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (series, hour) DO UPDATE SET
			minutes = excluded.minutes, count = excluded.count,
			avg = excluded.avg, min = excluded.min, max = excluded.max`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, row := range rows {
		count, avg, lo, hi := stats(row.minutes)
		if count == 0 {
			continue
		}
		id, err := s.seriesID(ctx, tx, row.key, true)
		if err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx, id, row.hour, encodeMinutes(row.minutes), count, avg, lo, hi); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		// The IDs created in the failed transaction do not exist.
		s.mu.Lock()
		s.series = map[seriesKey]int64{}
		s.mu.Unlock()
		return err
	}
	return nil
}

// Prune drops the minute averages of the hours that started before cutoff;
// their hourly statistics stay.
func (s *Store) Prune(ctx context.Context, cutoff time.Time) (int64, error) {
	result, err := s.db.ExecContext(ctx,
		`UPDATE hours SET minutes = NULL WHERE hour < ? AND minutes IS NOT NULL`, cutoff.Unix()/3600)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
