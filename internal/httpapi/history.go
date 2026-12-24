// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // day boundaries in the browser's time zone, whatever the host has

	"github.com/gorbyo/heliodash/internal/history"
)

// HistorySeries is the history of one metric.
type HistorySeries struct {
	Unit   string          `json:"unit"`
	Points []history.Point `json:"points"`
}

// HistoryProvider answers the history queries. Its methods return an error
// wrapping ErrHistoryDisabled when the history is turned off.
type HistoryProvider interface {
	HistoryPoints(ctx context.Context, source string, metrics []string, from, to time.Time, step time.Duration) (map[string]HistorySeries, error)
	HistoryEnergy(ctx context.Context, source string, days []time.Time, end time.Time) ([]map[string]float64, error)
	HistorySources() []string
	HistoryEvents(ctx context.Context, from, to time.Time) ([]history.Event, error)
	AuditLog(ctx context.Context, source string, from, to time.Time, limit int) ([]history.Change, error)
}

// ErrHistoryDisabled marks a query made while the history is off.
var ErrHistoryDisabled = errors.New("history is disabled")

const (
	defaultHistoryPoints = 720
	maxHistoryPoints     = 5000
	maxHistoryMetrics    = 24
	maxHistorySpan       = 400 * 24 * time.Hour
	defaultEnergyDays    = 14
	maxEnergyDays        = 400
	defaultChanges       = 200
	maxChanges           = 2000
)

// historySteps are the step lengths a chart may use, so that a step starts
// on a round time.
var historySteps = []time.Duration{
	time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

// historyStep returns the shortest round step that keeps a span within the
// given number of points.
func historyStep(span time.Duration, points int) time.Duration {
	for _, step := range historySteps {
		if span/step <= time.Duration(points) {
			return step
		}
	}
	return historySteps[len(historySteps)-1]
}

// parseHistoryTime reads Unix seconds or an RFC 3339 time.
func parseHistoryTime(value string, fallback time.Time) (time.Time, error) {
	if value == "" {
		return fallback, nil
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		return time.Unix(seconds, 0).UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is neither Unix seconds nor an RFC 3339 time", value)
	}
	return t, nil
}

// historyRange reads from and to, by default the last span until now.
func historyRange(w http.ResponseWriter, r *http.Request, span time.Duration) (from, to time.Time, ok bool) {
	query := r.URL.Query()
	to, err := parseHistoryTime(query.Get("to"), time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusBadRequest, "to: "+err.Error())
		return from, to, false
	}
	from, err = parseHistoryTime(query.Get("from"), to.Add(-span))
	if err != nil {
		writeError(w, http.StatusBadRequest, "from: "+err.Error())
		return from, to, false
	}
	if !from.Before(to) || to.Sub(from) > maxHistorySpan {
		writeError(w, http.StatusBadRequest, "from must be before to, at most 400 days apart")
		return from, to, false
	}
	return from, to, true
}

// handleEvents serves GET /api/v1/events?from=&to= with the events, outages and
// storm charges, between the times, by default of the last 30 days.
func (h *Handler) handleEvents(w http.ResponseWriter, r *http.Request) {
	if h.history == nil {
		writeError(w, http.StatusNotFound, ErrHistoryDisabled.Error())
		return
	}
	from, to, ok := historyRange(w, r, 30*24*time.Hour)
	if !ok {
		return
	}
	events, err := h.history.HistoryEvents(r.Context(), from, to)
	if err != nil {
		writeHistoryError(w, err)
		return
	}
	type event struct {
		ID     int64  `json:"id"`
		Kind   string `json:"kind"`
		Source string `json:"source"`
		Start  int64  `json:"start"`
		End    *int64 `json:"end"`
		history.EventData
	}
	out := make([]event, 0, len(events))
	guest := h.isGuest(r)
	for _, ev := range events {
		if guest {
			// The devices' troubles are the owner's.
			if ev.Kind != history.EventOutage && ev.Kind != history.EventCharge {
				continue
			}
			ev.Detail = ""
		}
		item := event{ID: ev.ID, Kind: ev.Kind, Source: ev.Source, Start: ev.Start.Unix(), EventData: ev.EventData}
		if ev.End != nil {
			end := ev.End.Unix()
			item.End = &end
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": from.Unix(), "to": to.Unix(), "events": out})
}

// handleChanges serves GET /api/v1/changes?source=&from=&to=&limit= with the
// audit log, the latest first, by default of the last 30 days. It is the
// owner's: guestPaths does not have it.
func (h *Handler) handleChanges(w http.ResponseWriter, r *http.Request) {
	if h.history == nil {
		writeError(w, http.StatusNotFound, ErrHistoryDisabled.Error())
		return
	}
	from, to, ok := historyRange(w, r, 30*24*time.Hour)
	if !ok {
		return
	}
	limit := defaultChanges
	if value := r.URL.Query().Get("limit"); value != "" {
		var err error
		if limit, err = strconv.Atoi(value); err != nil || limit < 1 || limit > maxChanges {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("limit must be between 1 and %d", maxChanges))
			return
		}
	}
	changes, err := h.history.AuditLog(r.Context(), r.URL.Query().Get("source"), from, to, limit)
	if err != nil {
		writeHistoryError(w, err)
		return
	}
	type change struct {
		ID     int64  `json:"id"`
		Time   int64  `json:"time"`
		Kind   string `json:"kind"`
		Source string `json:"source"`
		history.ChangeData
	}
	out := make([]change, 0, len(changes))
	for _, c := range changes {
		out = append(out, change{ID: c.ID, Time: c.Time.Unix(), Kind: c.Kind, Source: c.Source, ChangeData: c.ChangeData})
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": from.Unix(), "to": to.Unix(), "changes": out})
}

func (h *Handler) historySource(w http.ResponseWriter, r *http.Request) (string, bool) {
	if h.history == nil {
		writeError(w, http.StatusNotFound, ErrHistoryDisabled.Error())
		return "", false
	}
	source := r.URL.Query().Get("source")
	if source == "" {
		source = history.System
	}
	if !slices.Contains(h.history.HistorySources(), source) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown source %q: use %q or a device ID", source, history.System))
		return "", false
	}
	return source, true
}

func writeHistoryError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrHistoryDisabled) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

// handleHistory serves GET /api/v1/history?source=&metrics=a,b&from=&to=&points=
// with the averages of the metrics over round steps; from and to default to
// the last 24 hours.
func (h *Handler) handleHistory(w http.ResponseWriter, r *http.Request) {
	source, ok := h.historySource(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()

	var ids []string
	for id := range strings.SplitSeq(query.Get("metrics"), ",") {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > maxHistoryMetrics {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("metrics must list 1 to %d canonical metric IDs, comma-separated", maxHistoryMetrics))
		return
	}

	from, to, ok := historyRange(w, r, 24*time.Hour)
	if !ok {
		return
	}

	points := defaultHistoryPoints
	var err error
	if value := query.Get("points"); value != "" {
		points, err = strconv.Atoi(value)
		if err != nil || points < 10 || points > maxHistoryPoints {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("points must be between 10 and %d", maxHistoryPoints))
			return
		}
	}
	step := historyStep(to.Sub(from), points)

	series, err := h.history.HistoryPoints(r.Context(), source, ids, from, to, step)
	if err != nil {
		writeHistoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source": source,
		"from":   from.Unix(),
		"to":     to.Unix(),
		"step":   int64(step / time.Second),
		"series": series,
	})
}

// handleHistoryEnergy serves GET /api/v1/history/energy?source=&days=&tz=
// with the energy of each of the last days, today included, in kWh. Days
// start at midnight in tz, an IANA time zone name, by default the server's.
func (h *Handler) handleHistoryEnergy(w http.ResponseWriter, r *http.Request) {
	source, ok := h.historySource(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()

	count := defaultEnergyDays
	if value := query.Get("days"); value != "" {
		var err error
		count, err = strconv.Atoi(value)
		if err != nil || count < 1 || count > maxEnergyDays {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("days must be between 1 and %d", maxEnergyDays))
			return
		}
	}
	loc := time.Local
	if name := query.Get("tz"); name != "" {
		var err error
		if loc, err = time.LoadLocation(name); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown time zone %q", name))
			return
		}
	}

	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	// count is at most maxEnergyDays; the days are appended so the
	// allocation does not depend on the request.
	var days []time.Time
	for i := count - 1; i >= 0; i-- {
		days = append(days, today.AddDate(0, 0, -i))
	}
	energy, err := h.history.HistoryEnergy(r.Context(), source, days, today.AddDate(0, 0, 1))
	if err != nil {
		writeHistoryError(w, err)
		return
	}

	type day struct {
		Date   string             `json:"date"`
		Energy map[string]float64 `json:"energy"`
	}
	out := make([]day, len(days))
	for i, start := range days {
		out[i] = day{Date: start.Format(time.DateOnly), Energy: energy[i]}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source":   source,
		"timeZone": loc.String(),
		"unit":     "kWh",
		"days":     out,
	})
}
