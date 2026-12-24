// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package outages gathers events that may cut the grid off: planned outages
// from a utility's schedule or calendar, and weather warnings, from as many
// sources as are configured.
package outages

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// The kinds of an event.
const (
	// KindPlanned is an outage the utility plans.
	KindPlanned = "planned"
	// KindPossible is an outage that may happen.
	KindPossible = "possible"
	// KindWeather is a weather warning, such as of a storm.
	KindWeather = "weather"
)

// The states of a day in a queue schedule.
const (
	// StatusSchedule: the day's outages are those of the schedule.
	StatusSchedule = "schedule"
	// StatusNoOutages: no outages are planned for the day.
	StatusNoOutages = "no_outages"
	// StatusWaiting: the day's schedule is not out yet.
	StatusWaiting = "waiting"
	// StatusEmergency: emergency outages apply instead of the schedule.
	StatusEmergency = "emergency"
)

// Event is a span of time the grid may be off.
type Event struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Kind  string    `json:"kind"`
	// Title names the event, such as a weather warning's.
	Title string `json:"title,omitempty"`
	// Severity is a weather warning's: minor, moderate, severe or extreme.
	Severity string `json:"severity,omitempty"`
	// Source is the name of the source that gave it.
	Source string `json:"source,omitempty"`
}

// DayStatus is what a queue schedule says of a day.
type DayStatus struct {
	Date   string `json:"date"`
	Status string `json:"status"`
}

// Result is what a source read.
type Result struct {
	Events []Event     `json:"events"`
	Days   []DayStatus `json:"days,omitempty"`
	Notice string      `json:"notice,omitempty"`
	// UpdatedAt is when the source last changed it, if it says.
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// Site is where the installation is, for weather warnings.
type Site struct {
	// Country is the country code (ISO 3166-1 alpha-2), such as UA.
	Country             string
	Latitude, Longitude float64
}

// ErrNoSite is the error of a weather source while the site's coordinates
// are not set. The source is kept, so that a configuration saves without
// them, and is read once they are.
var ErrNoSite = errors.New("needs the station's latitude and longitude")

// Valid reports whether the site's coordinates are set.
func (s Site) Valid() bool {
	return (s.Latitude != 0 || s.Longitude != 0) && s.Latitude >= -90 && s.Latitude <= 90 && s.Longitude >= -180 && s.Longitude <= 180
}

// SourceConfig is a source of events.
type SourceConfig struct {
	// Type is yasno, outage_data_ua, ical, meteoalarm or nws.
	Type string `yaml:"type" json:"type"`
	// Name is shown with the source's events; the type when empty.
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
	// Region is the YASNO region id or the outage-data-ua region file.
	Region string `yaml:"region,omitempty" json:"region,omitempty"`
	// DSO is the YASNO operator id.
	DSO string `yaml:"dso,omitempty" json:"dso,omitempty"`
	// Group is the queue of a Ukrainian schedule, such as 3.1.
	Group string `yaml:"group,omitempty" json:"group,omitempty"`
	// URL is a calendar's address, or overrides another source's.
	URL string `yaml:"url,omitempty" json:"url,omitempty"`
	// Kind is the kind of a calendar's events: planned or possible.
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"`
	// Country is the Meteoalarm feed, such as ukraine or germany; the
	// site's country's when empty.
	Country string `yaml:"country,omitempty" json:"country,omitempty"`
	// MinSeverity is the least severe warning kept: minor, moderate,
	// severe (the default) or extreme.
	MinSeverity string `yaml:"min_severity,omitempty" json:"minSeverity,omitempty"`
	// Language is the warnings' preferred language, such as uk or en.
	Language string `yaml:"language,omitempty" json:"language,omitempty"`
}

// typeNames are the sources' names as shown.
var typeNames = map[string]string{
	TypeYasno: "YASNO", TypeOutageDataUA: "outage-data-ua", TypeICal: "iCal",
	TypeMeteoalarm: "Meteoalarm", TypeNWS: "NWS",
}

// Label names the source.
func (c SourceConfig) Label() string {
	if c.Name != "" {
		return c.Name
	}
	name := typeNames[c.Type]
	if name == "" {
		name = c.Type
	}
	if c.Group != "" {
		return name + " " + c.Group
	}
	return name
}

// Validate checks a source; site is the installation's.
func (c SourceConfig) Validate(site Site) error {
	switch c.Type {
	case TypeYasno:
		if c.Region == "" || c.DSO == "" {
			return errors.New("yasno needs region and dso")
		}
		if !validGroup(c.Group) {
			return fmt.Errorf("group %q must look like 3.1", c.Group)
		}
	case TypeOutageDataUA:
		if c.Region == "" {
			return errors.New("outage_data_ua needs region")
		}
		if !validGroup(c.Group) {
			return fmt.Errorf("group %q must look like 3.1", c.Group)
		}
	case TypeICal:
		if !strings.HasPrefix(c.URL, "http://") && !strings.HasPrefix(c.URL, "https://") {
			return errors.New("ical needs an http or https url")
		}
		if c.Kind != "" && c.Kind != KindPlanned && c.Kind != KindPossible {
			return fmt.Errorf("kind %q must be planned or possible", c.Kind)
		}
	case TypeMeteoalarm, TypeNWS:
		if c.Type == TypeMeteoalarm && meteoalarmFeed(c, site) == "" {
			return errors.New("meteoalarm needs the site's country (site.country) to be one it covers, or its own country, such as ukraine")
		}
		if c.MinSeverity != "" && severityRank(c.MinSeverity) == 0 {
			return fmt.Errorf("min_severity %q must be minor, moderate, severe or extreme", c.MinSeverity)
		}
	default:
		return fmt.Errorf("unknown source type %q", c.Type)
	}
	return nil
}

// Refresh is how often a source is read.
func (c SourceConfig) Refresh() time.Duration {
	return 15 * time.Minute
}

// Fetch reads a source; loc is the local time zone.
func Fetch(ctx context.Context, client *http.Client, c SourceConfig, site Site, loc *time.Location, now time.Time) (Result, error) {
	if (c.Type == TypeMeteoalarm || c.Type == TypeNWS) && !site.Valid() {
		return Result{}, ErrNoSite
	}
	var url string
	switch c.Type {
	case TypeYasno:
		url = fmt.Sprintf(yasnoURL, c.Region, c.DSO)
	case TypeOutageDataUA:
		url = fmt.Sprintf(outageDataUAURL, c.Region)
	case TypeICal:
		url = c.URL
	case TypeMeteoalarm:
		url = fmt.Sprintf(meteoalarmURL, meteoalarmFeed(c, site))
	case TypeNWS:
		url = fmt.Sprintf(nwsURL, site.Latitude, site.Longitude)
	}
	if c.URL != "" {
		url = c.URL
	}
	data, err := get(ctx, client, url)
	if err != nil {
		return Result{}, err
	}
	var r Result
	switch c.Type {
	case TypeYasno:
		r, err = ParseYasno(data, c.Group)
	case TypeOutageDataUA:
		r, err = ParseOutageDataUA(data, c.Group, loc)
	case TypeICal:
		r, err = ParseICal(data, c.Kind, loc)
	case TypeMeteoalarm:
		r, err = ParseMeteoalarm(data, site, c.MinSeverity, c.Language, now)
	case TypeNWS:
		r, err = ParseNWS(data, c.MinSeverity, now)
	default:
		err = fmt.Errorf("unknown source type %q", c.Type)
	}
	for i := range r.Events {
		r.Events[i].Source = c.Label()
	}
	return r, err
}

func get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// api.weather.gov refuses requests without a User-Agent.
	req.Header.Set("User-Agent", "HelioDash")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

// SourceStatus is how a source fares.
type SourceStatus struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Group is a queue schedule's queue.
	Group     string     `json:"group,omitempty"`
	FetchedAt *time.Time `json:"fetchedAt,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
	Notice    string     `json:"notice,omitempty"`
}

// Day is today or tomorrow with its outages.
type Day struct {
	Date string `json:"date"`
	// Start and End bound the day in local time.
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	// Status is the queue schedules' say of the day, empty without one.
	Status  string  `json:"status,omitempty"`
	Outages []Event `json:"outages"`
}

// Overview is every source's events together, as the API gives it.
type Overview struct {
	Configured bool           `json:"configured"`
	Sources    []SourceStatus `json:"sources"`
	// Events are the outages and warnings not yet over, in order.
	Events []Event `json:"events"`
	// Days are today and tomorrow, with the outages of each.
	Days []Day `json:"days"`
	// Expected is when the power is to come back while it is out, nil when
	// not known.
	Expected *Expected `json:"expected,omitempty"`
}

// statusRank orders the day states, the strongest last.
var statusRank = map[string]int{StatusWaiting: 1, StatusNoOutages: 2, StatusSchedule: 3, StatusEmergency: 4}

// queueRead reports whether a queue schedule was read: a day it leaves out is
// then one whose schedule is not out yet, not one without outages.
func queueRead(sources []SourceStatus) bool {
	for _, s := range sources {
		if (s.Type == TypeYasno || s.Type == TypeOutageDataUA) && s.FetchedAt != nil {
			return true
		}
	}
	return false
}

// Combine puts the sources' results together at now.
func Combine(now time.Time, loc *time.Location, sources []SourceStatus, results []*Result) Overview {
	o := Overview{Configured: len(sources) > 0, Sources: sources, Events: []Event{}}
	status := map[string]string{}
	for _, r := range results {
		if r == nil {
			continue
		}
		for _, ev := range r.Events {
			if ev.End.After(now) {
				o.Events = append(o.Events, ev)
			}
		}
		for _, d := range r.Days {
			if statusRank[d.Status] > statusRank[status[d.Date]] {
				status[d.Date] = d.Status
			}
		}
	}
	sort.SliceStable(o.Events, func(i, j int) bool { return o.Events[i].Start.Before(o.Events[j].Start) })
	local := now.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	for i := 0; i < 2; i++ {
		start := today.AddDate(0, 0, i)
		end := start.AddDate(0, 0, 1)
		day := Day{Date: start.Format(time.DateOnly), Start: start, End: end, Status: status[start.Format(time.DateOnly)], Outages: []Event{}}
		if day.Status == "" && queueRead(sources) {
			day.Status = StatusWaiting
		}
		for _, r := range results {
			if r == nil {
				continue
			}
			for _, ev := range r.Events {
				if ev.Kind == KindWeather || !ev.Start.Before(end) || !ev.End.After(start) {
					continue
				}
				if ev.Start.Before(start) {
					ev.Start = start
				}
				if ev.End.After(end) {
					ev.End = end
				}
				day.Outages = append(day.Outages, ev)
			}
		}
		sort.SliceStable(day.Outages, func(i, j int) bool { return day.Outages[i].Start.Before(day.Outages[j].Start) })
		o.Days = append(o.Days, day)
	}
	return o
}

// planned returns the planned outages, overlapping ones joined.
func (o Overview) planned() []Event {
	var out []Event
	for _, ev := range o.Events {
		if ev.Kind != KindPlanned {
			continue
		}
		if n := len(out); n > 0 && !out[n-1].End.Before(ev.Start) {
			if ev.End.After(out[n-1].End) {
				out[n-1].End = ev.End
			}
			continue
		}
		out = append(out, ev)
	}
	return out
}

// Current returns the planned outage that holds at t.
func (o Overview) Current(t time.Time) (Event, bool) {
	for _, ev := range o.planned() {
		if !t.Before(ev.Start) && t.Before(ev.End) {
			return ev, true
		}
	}
	return Event{}, false
}

// Next returns the next planned outage to start after t.
func (o Overview) Next(t time.Time) (Event, bool) {
	for _, ev := range o.planned() {
		if ev.Start.After(t) {
			return ev, true
		}
	}
	return Event{}, false
}

// Within reports whether a planned outage holds between from and to.
func (o Overview) Within(from, to time.Time) bool {
	for _, ev := range o.planned() {
		if ev.Start.Before(to) && ev.End.After(from) {
			return true
		}
	}
	return false
}

// Warning returns the most severe weather warning in force at t or
// starting within ahead of it.
func (o Overview) Warning(t time.Time, ahead time.Duration) (Event, bool) {
	var best Event
	found := false
	for _, ev := range o.Events {
		if ev.Kind != KindWeather || !ev.Start.Before(t.Add(ahead)) || !ev.End.After(t) {
			continue
		}
		if !found || severityRank(ev.Severity) > severityRank(best.Severity) {
			best, found = ev, true
		}
	}
	return best, found
}
