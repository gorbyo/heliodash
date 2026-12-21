package history

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"sort"
	"strconv"
	"time"
)

// Point is one value of a series: the average over the step that starts at
// T, in Unix seconds. It encodes in JSON as [T, V].
type Point struct {
	T int64
	V float64
}

// MarshalJSON encodes the point as [T, V].
func (p Point) MarshalJSON() ([]byte, error) {
	out := make([]byte, 0, 32)
	out = append(out, '[')
	out = strconv.AppendInt(out, p.T, 10)
	out = append(out, ',')
	out = strconv.AppendFloat(out, round(p.V), 'f', -1, 64)
	return append(out, ']'), nil
}

// round keeps four significant decimals, enough for any metric and much
// shorter than a float32 converted to float64.
func round(v float64) float64 {
	return math.Round(v*1e4) / 1e4
}

// Points returns the averages of a source's metrics over steps of the given
// length between from and to. Steps start at multiples of step since the
// Unix epoch; a step shorter than a minute counts as a minute. Minutes that
// are past the retention period are taken from the hourly averages. A metric
// without data in the range has no entry; steps without data are left out.
func (s *Store) Points(ctx context.Context, source string, metrics []string, from, to time.Time, step time.Duration) (map[string][]Point, error) {
	stepSec := max(int64(step/time.Second), 60)
	fromSec, toSec := from.Unix(), to.Unix()
	out := make(map[string][]Point, len(metrics))
	for _, metric := range metrics {
		id, err := s.seriesID(ctx, nil, seriesKey{source, metric}, false)
		if err != nil {
			return nil, err
		}
		if id == 0 {
			continue
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT hour, minutes, count, avg FROM hours WHERE series = ? AND hour >= ? AND hour <= ? ORDER BY hour`,
			id, floorDiv(fromSec, 3600), floorDiv(toSec, 3600))
		if err != nil {
			return nil, err
		}
		type acc struct{ sum, weight float64 }
		buckets := map[int64]*acc{}
		add := func(t int64, v, weight float64) {
			if t < fromSec || t >= toSec {
				return
			}
			b := floorDiv(t, stepSec) * stepSec
			a := buckets[b]
			if a == nil {
				a = &acc{}
				buckets[b] = a
			}
			a.sum += v * weight
			a.weight += weight
		}
		for rows.Next() {
			var hour int64
			var blob []byte
			var count int
			var avg float64
			if err := rows.Scan(&hour, &blob, &count, &avg); err != nil {
				rows.Close()
				return nil, err
			}
			minutes, ok := decodeMinutes(blob)
			if !ok || stepSec >= 3600 {
				add(hour*3600, avg, float64(count))
				continue
			}
			for i, v := range minutes {
				if !math.IsNaN(float64(v)) {
					add(hour*3600+int64(i)*60, float64(v), 1)
				}
			}
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if len(buckets) == 0 {
			continue
		}
		points := make([]Point, 0, len(buckets))
		for t, a := range buckets {
			points = append(points, Point{T: t, V: a.sum / a.weight})
		}
		sort.Slice(points, func(i, j int) bool { return points[i].T < points[j].T })
		out[metric] = points
	}
	return out, nil
}

// Increase returns, for each metric, how much the counter rose on each day:
// its highest minus its lowest value in the hours that start in that day.
// days are the starts of consecutive days; the last day ends at end. A day
// without data, or whose counter fell, has a nil entry.
func (s *Store) Increase(ctx context.Context, source string, metrics []string, days []time.Time, end time.Time) (map[string][]*float64, error) {
	out := make(map[string][]*float64, len(metrics))
	if len(days) == 0 {
		return out, nil
	}
	bounds := make([]int64, len(days)+1)
	for i, day := range days {
		bounds[i] = day.Unix()
	}
	bounds[len(days)] = end.Unix()

	for _, metric := range metrics {
		id, err := s.seriesID(ctx, nil, seriesKey{source, metric}, false)
		if err != nil {
			return nil, err
		}
		if id == 0 {
			continue
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT hour, min, max FROM hours WHERE series = ? AND hour >= ? AND hour < ? ORDER BY hour`,
			id, floorDiv(bounds[0], 3600), ceilDiv(bounds[len(days)], 3600))
		if err != nil {
			return nil, err
		}
		lo := make([]float64, len(days))
		hi := make([]float64, len(days))
		for i := range days {
			lo[i], hi[i] = math.Inf(1), math.Inf(-1)
		}
		for rows.Next() {
			var hour int64
			var hourMin, hourMax float64
			if err := rows.Scan(&hour, &hourMin, &hourMax); err != nil {
				rows.Close()
				return nil, err
			}
			t := hour * 3600
			// The day whose bounds hold the hour's start.
			i := sort.Search(len(bounds), func(k int) bool { return bounds[k] > t }) - 1
			if i < 0 || i >= len(days) {
				continue
			}
			lo[i] = min(lo[i], hourMin)
			hi[i] = max(hi[i], hourMax)
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		values := make([]*float64, len(days))
		found := false
		for i := range days {
			if math.IsInf(lo[i], 0) || hi[i] < lo[i] {
				continue
			}
			v := round(hi[i] - lo[i])
			values[i] = &v
			found = true
		}
		if found {
			out[metric] = values
		}
	}
	return out, nil
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

func ceilDiv(a, b int64) int64 { return -floorDiv(-a, b) }

// counterLookback is how far before a moment CounterAt looks for an hour
// with data.
const counterLookback = 6 * time.Hour

// CounterAt returns, for each moment, the value a counter metric had then:
// the highest value of the last stored hour that ends by that moment, so a
// moment should be a whole hour; an hour that holds the moment counts too,
// for the present. A moment without data in the 6 hours before it gets nil.
func (s *Store) CounterAt(ctx context.Context, source, metric string, moments []time.Time) ([]*float64, error) {
	out := make([]*float64, len(moments))
	id, err := s.seriesID(ctx, nil, seriesKey{source, metric}, false)
	if err != nil || id == 0 {
		return out, err
	}
	for i, at := range moments {
		// The hours that start before the moment: those that end by it,
		// and the one that holds it.
		hour := ceilDiv(at.Unix(), 3600)
		var value float64
		err := s.db.QueryRowContext(ctx,
			`SELECT max FROM hours WHERE series = ? AND hour < ? AND hour >= ? AND count > 0 ORDER BY hour DESC LIMIT 1`,
			id, hour, hour-int64(counterLookback/time.Hour)).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i] = &value
	}
	return out, nil
}

// CounterFirst returns, for each span [from[i], to[i]), the lowest value a
// counter metric had in the first stored hour that starts in the span: the
// counter when data begins within it. A span without data gets nil.
func (s *Store) CounterFirst(ctx context.Context, source, metric string, from, to []time.Time) ([]*float64, error) {
	out := make([]*float64, len(from))
	id, err := s.seriesID(ctx, nil, seriesKey{source, metric}, false)
	if err != nil || id == 0 {
		return out, err
	}
	for i := range from {
		var value float64
		err := s.db.QueryRowContext(ctx,
			`SELECT min FROM hours WHERE series = ? AND hour >= ? AND hour < ? AND count > 0 ORDER BY hour LIMIT 1`,
			id, floorDiv(from[i].Unix(), 3600), ceilDiv(to[i].Unix(), 3600)).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i] = &value
	}
	return out, nil
}

// CounterLast returns, for each span [from[i], to[i]), the highest value a
// counter metric had in the last stored hour that starts in the span: the
// counter at the end of the span, or where data ends within it. A span
// without data gets nil.
func (s *Store) CounterLast(ctx context.Context, source, metric string, from, to []time.Time) ([]*float64, error) {
	out := make([]*float64, len(from))
	id, err := s.seriesID(ctx, nil, seriesKey{source, metric}, false)
	if err != nil || id == 0 {
		return out, err
	}
	for i := range from {
		var value float64
		err := s.db.QueryRowContext(ctx,
			`SELECT max FROM hours WHERE series = ? AND hour >= ? AND hour < ? AND count > 0 ORDER BY hour DESC LIMIT 1`,
			id, floorDiv(from[i].Unix(), 3600), ceilDiv(to[i].Unix(), 3600)).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i] = &value
	}
	return out, nil
}
