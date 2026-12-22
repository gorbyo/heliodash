// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package outages

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Weather warnings, in the Common Alerting Protocol's terms.
const (
	// TypeMeteoalarm is Meteoalarm's feed of a European country.
	TypeMeteoalarm = "meteoalarm"
	// TypeNWS is the US National Weather Service's alerts for a point.
	TypeNWS = "nws"
)

const (
	meteoalarmURL = "https://feeds.meteoalarm.org/api/v1/warnings/feeds-%s"
	nwsURL        = "https://api.weather.gov/alerts/active?point=%.4f,%.4f"
)

// MeteoalarmFeeds are Meteoalarm's feeds by country code (ISO 3166-1).
var MeteoalarmFeeds = map[string]string{
	"AT": "austria", "BA": "bosnia-herzegovina", "BE": "belgium", "BG": "bulgaria",
	"CH": "switzerland", "CY": "cyprus", "CZ": "czechia", "DE": "germany",
	"DK": "denmark", "EE": "estonia", "ES": "spain", "FI": "finland",
	"FR": "france", "GB": "united-kingdom", "GR": "greece", "HR": "croatia",
	"HU": "hungary", "IE": "ireland", "IL": "israel", "IS": "iceland",
	"IT": "italy", "LT": "lithuania", "LU": "luxembourg", "LV": "latvia",
	"MD": "moldova", "ME": "montenegro", "MK": "republic-of-north-macedonia", "MT": "malta",
	"NL": "netherlands", "NO": "norway", "PL": "poland", "PT": "portugal",
	"RO": "romania", "RS": "serbia", "SE": "sweden", "SI": "slovenia",
	"SK": "slovakia", "UA": "ukraine",
}

// meteoalarmFeed is a source's feed: its own country, else the site's.
func meteoalarmFeed(c SourceConfig, site Site) string {
	if c.Country != "" {
		return c.Country
	}
	return MeteoalarmFeeds[site.Country]
}

// Options are the sources that serve a country, for the panel.
type Options struct {
	// Queue is set where a queue schedule serves: Ukraine.
	Queue bool `json:"queue"`
	// Meteoalarm and NWS are set where their warnings cover.
	Meteoalarm bool `json:"meteoalarm"`
	NWS        bool `json:"nws"`
}

// OptionsFor returns the sources that serve a country.
func OptionsFor(country string) Options {
	_, meteoalarm := MeteoalarmFeeds[country]
	return Options{Queue: country == "UA", Meteoalarm: meteoalarm, NWS: country == "US"}
}

// severityRank orders the CAP severities; 0 for an unknown one.
func severityRank(severity string) int {
	switch strings.ToLower(severity) {
	case "minor":
		return 1
	case "moderate":
		return 2
	case "severe":
		return 3
	case "extreme":
		return 4
	}
	return 0
}

// minRank is the least severity kept, severe by default.
func minRank(minSeverity string) int {
	if rank := severityRank(minSeverity); rank > 0 {
		return rank
	}
	return 3
}

// ParseMeteoalarm reads a Meteoalarm country feed and keeps the warnings
// whose area holds the site, at least as severe as asked, not yet over,
// in the language asked for when they have it.
func ParseMeteoalarm(data []byte, site Site, minSeverity, language string, now time.Time) (Result, error) {
	type area struct {
		AreaDesc string   `json:"areaDesc"`
		Polygon  []string `json:"polygon"`
	}
	type info struct {
		Language  string `json:"language"`
		Event     string `json:"event"`
		Headline  string `json:"headline"`
		Severity  string `json:"severity"`
		Onset     string `json:"onset"`
		Effective string `json:"effective"`
		Expires   string `json:"expires"`
		Area      []area `json:"area"`
	}
	var feed struct {
		Warnings []struct {
			Alert struct {
				MsgType string `json:"msgType"`
				Status  string `json:"status"`
				Info    []info `json:"info"`
			} `json:"alert"`
		} `json:"warnings"`
	}
	if err := json.Unmarshal(data, &feed); err != nil {
		return Result{}, fmt.Errorf("meteoalarm: %w", err)
	}
	r := Result{Events: []Event{}}
	seen := map[string]int{}
	least := minRank(minSeverity)
	for _, w := range feed.Warnings {
		alert := w.Alert
		if alert.Status != "Actual" || alert.MsgType == "Cancel" || len(alert.Info) == 0 {
			continue
		}
		in := alert.Info[0]
		for _, candidate := range alert.Info {
			if language != "" && strings.HasPrefix(strings.ToLower(candidate.Language), strings.ToLower(language)) {
				in = candidate
				break
			}
		}
		if severityRank(in.Severity) < least {
			continue
		}
		start, err := capTime(in.Onset, in.Effective)
		if err != nil {
			continue
		}
		end, err := capTime(in.Expires, "")
		if err != nil || !end.After(now) {
			continue
		}
		covered := false
		for _, a := range in.Area {
			for _, polygon := range a.Polygon {
				if inPolygon(site, polygon) {
					covered = true
				}
			}
		}
		if !covered {
			continue
		}
		title := in.Event
		if title == "" {
			title = in.Headline
		}
		// Updates of a warning come as more alerts with the same end and
		// a start seconds apart: they are one, from the earliest start.
		key := title + "|" + end.String()
		if i, ok := seen[key]; ok {
			if start.Before(r.Events[i].Start) {
				r.Events[i].Start = start
			}
			continue
		}
		seen[key] = len(r.Events)
		r.Events = append(r.Events, Event{Start: start, End: end, Kind: KindWeather, Title: title, Severity: strings.ToLower(in.Severity)})
	}
	return r, nil
}

// ParseNWS reads the National Weather Service's alerts for a point.
func ParseNWS(data []byte, minSeverity string, now time.Time) (Result, error) {
	var feed struct {
		Features []struct {
			Properties struct {
				Event       string `json:"event"`
				Severity    string `json:"severity"`
				Status      string `json:"status"`
				MessageType string `json:"messageType"`
				Onset       string `json:"onset"`
				Effective   string `json:"effective"`
				Ends        string `json:"ends"`
				Expires     string `json:"expires"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(data, &feed); err != nil {
		return Result{}, fmt.Errorf("nws: %w", err)
	}
	r := Result{Events: []Event{}}
	least := minRank(minSeverity)
	for _, f := range feed.Features {
		p := f.Properties
		if p.Status != "Actual" || p.MessageType == "Cancel" || severityRank(p.Severity) < least {
			continue
		}
		start, err := capTime(p.Onset, p.Effective)
		if err != nil {
			continue
		}
		end, err := capTime(p.Ends, p.Expires)
		if err != nil || !end.After(now) {
			continue
		}
		r.Events = append(r.Events, Event{Start: start, End: end, Kind: KindWeather, Title: p.Event, Severity: strings.ToLower(p.Severity)})
	}
	return r, nil
}

// capTime reads a CAP time, or the fallback when it is empty.
func capTime(value, fallback string) (time.Time, error) {
	if value == "" {
		value = fallback
	}
	return time.Parse(time.RFC3339, value)
}

// inPolygon reports whether the site lies in a CAP polygon, "lat,lon
// lat,lon ...", by ray casting.
func inPolygon(site Site, polygon string) bool {
	var lat, lon []float64
	for _, pair := range strings.Fields(polygon) {
		a, b, ok := strings.Cut(pair, ",")
		if !ok {
			return false
		}
		y, errY := strconv.ParseFloat(a, 64)
		x, errX := strconv.ParseFloat(b, 64)
		if errY != nil || errX != nil {
			return false
		}
		lat, lon = append(lat, y), append(lon, x)
	}
	inside := false
	for i, j := 0, len(lat)-1; i < len(lat); j, i = i, i+1 {
		if (lat[i] > site.Latitude) != (lat[j] > site.Latitude) &&
			site.Longitude < (lon[j]-lon[i])*(site.Latitude-lat[i])/(lat[j]-lat[i])+lon[i] {
			inside = !inside
		}
	}
	return inside
}
