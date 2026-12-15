// Package history keeps the canonical metrics of every device and of the
// system view in SQLite: minute averages for a retention period, hourly
// averages, minimums and maximums for good.
//
// A series is one metric of one source (a device ID or System). Its data is
// stored as one row per hour that holds the hour's 60 minute averages in a
// compact blob next to the hour's statistics; when the minutes pass the
// retention period the blob is dropped and the statistics stay. A row per
// minute would take five to ten times the space.
package history

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	_ "modernc.org/sqlite" // registers the pure-Go "sqlite" driver
)

// System is the source name of the system view.
const System = "system"

const minutesPerHour = 60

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

	mu     sync.Mutex
	series map[seriesKey]int64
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
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create history schema in %s: %w", path, err)
	}
	return &Store{db: db, series: map[seriesKey]int64{}}, nil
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

// loadHour returns the stored minutes of an hour, or empty minutes.
func (s *Store) loadHour(ctx context.Context, key seriesKey, hour int64) ([minutesPerHour]float32, error) {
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
