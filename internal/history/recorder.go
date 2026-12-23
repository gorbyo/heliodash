// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package history

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// Source is the latest telemetry of one source: a device or System.
type Source struct {
	Name   string
	Values []registers.DecodedValue
}

// Recorder averages the canonical metrics of the sources it is given over
// each minute and stores the minutes. It is not safe for concurrent use.
type Recorder struct {
	store *Store
	// staleAfter is how old a value may be and still count: a device that
	// stopped answering keeps its last values, which must not be recorded
	// as if they were current.
	staleAfter time.Duration

	minute int64 // the Unix minute being averaged, 0 before the first sample
	// flushed is the Unix minute of the last write to the database.
	flushed int64
	samples map[seriesKey]*sampleSum
	// hours holds the current hour of every series recorded in it.
	hours map[seriesKey]*hourRow
}

type sampleSum struct {
	sum   float64
	count int
}

// NewRecorder returns a recorder that writes to store and ignores values
// older than staleAfter.
func NewRecorder(store *Store, staleAfter time.Duration) *Recorder {
	return &Recorder{
		store:      store,
		staleAfter: staleAfter,
		samples:    map[seriesKey]*sampleSum{},
		hours:      map[seriesKey]*hourRow{},
	}
}

// Record adds the values of the sources as seen at now. When now is in a
// later minute than the previous call, the previous minute is stored first.
func (r *Recorder) Record(ctx context.Context, now time.Time, sources []Source) error {
	minute := floorDiv(now.Unix(), 60)
	var err error
	if r.minute != 0 && minute != r.minute {
		err = r.closeMinute(ctx)
	}
	r.minute = minute
	for _, source := range sources {
		for _, value := range source.Values {
			number, ok := recordable(value)
			if !ok || now.Sub(value.UpdatedAt) > r.staleAfter {
				continue
			}
			key := seriesKey{source.Name, value.Canonical}
			s := r.samples[key]
			if s == nil {
				s = &sampleSum{}
				r.samples[key] = s
			}
			s.sum += number
			s.count++
		}
	}
	return err
}

// Flush stores the minute being averaged and writes every hour in memory,
// as on shutdown.
func (r *Recorder) Flush(ctx context.Context) error {
	if r.minute == 0 {
		return nil
	}
	err := r.closeMinute(ctx)
	if flushErr := r.store.flush(ctx); flushErr != nil {
		return flushErr
	}
	return err
}

// closeMinute moves the averages of the current minute into the hours and
// stores the hours that changed.
func (r *Recorder) closeMinute(ctx context.Context) error {
	hour := floorDiv(r.minute, minutesPerHour)
	index := r.minute - hour*minutesPerHour
	changed := make([]hourRow, 0, len(r.samples))
	var loadErr error
	for key, s := range r.samples {
		row := r.hours[key]
		if row == nil || row.hour != hour {
			// After a restart the hour may already hold minutes.
			minutes, err := r.store.loadHour(ctx, key, hour)
			if err != nil {
				loadErr = err
			}
			row = &hourRow{key: key, hour: hour, minutes: minutes}
			r.hours[key] = row
		}
		row.minutes[index] = float32(s.sum / float64(s.count))
		changed = append(changed, *row)
	}
	clear(r.samples)
	// A series that was not seen this hour needs no buffer.
	for key, row := range r.hours {
		if row.hour != hour {
			delete(r.hours, key)
		}
	}
	r.store.stageHours(changed)
	if r.flushed == 0 {
		r.flushed = r.minute
	}
	if r.minute-r.flushed >= int64(flushInterval/time.Minute) {
		if err := r.store.flush(ctx); err != nil {
			return err
		}
		r.flushed = r.minute
	}
	return loadErr
}

// recordable returns the number of a canonical metric's value. A total
// energy counter that reads 0 is left out: that is a failed read, not a
// counter that went back to zero, and would ruin the day's increase. The
// energies of the month are left out too, being counted from the history.
func recordable(value registers.DecodedValue) (float64, bool) {
	if value.Canonical == "" {
		return 0, false
	}
	spec, ok := metrics.Lookup(value.Canonical)
	if !ok {
		return 0, false
	}
	if spec.Unit == "kWh" && strings.HasSuffix(spec.ID, "_month") {
		return 0, false
	}
	number, ok := value.Float()
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	if number == 0 && spec.Unit == "kWh" && strings.HasSuffix(spec.ID, "_total") {
		return 0, false
	}
	return number, true
}
