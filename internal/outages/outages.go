// Package outages reads the planned power outage schedule of a queue
// (черга) from the Ukrainian distribution operators.
package outages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The sources of a schedule.
const (
	// SourceYasno is the YASNO app's public API: Kyiv and Dnipro.
	SourceYasno = "yasno"
	// SourceOutageDataUA is the outage-data-ua project's JSON, collected
	// from the DTEK and other operators' pages.
	SourceOutageDataUA = "outage_data_ua"
)

// The states of a day's schedule.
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

// Interval is an outage.
type Interval struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	// Possible marks an outage that may happen, not one planned.
	Possible bool `json:"possible,omitempty"`
}

// Day is the schedule of one day.
type Day struct {
	Date string `json:"date"`
	// Start and End bound the day in the operator's time zone.
	Start   time.Time  `json:"start"`
	End     time.Time  `json:"end"`
	Status  string     `json:"status"`
	Outages []Interval `json:"outages"`
}

// Schedule is a queue's schedule for today and, once out, tomorrow.
type Schedule struct {
	Source string `json:"source"`
	Group  string `json:"group"`
	Days   []Day  `json:"days"`
	// UpdatedAt is when the operator last changed the schedule, if it says.
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	// Notice is the operator's notice, such as one of emergency outages.
	Notice string `json:"notice,omitempty"`
}

// Status is the schedule as the API gives it.
type Status struct {
	Configured bool      `json:"configured"`
	Schedule   *Schedule `json:"schedule,omitempty"`
	// FetchedAt is when the schedule was last read, and Error why the last
	// read failed, if it did.
	FetchedAt *time.Time `json:"fetchedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
}

// Config is where a schedule comes from.
type Config struct {
	Source string
	// Region is the YASNO region id, or the outage-data-ua region file,
	// such as kyiv or kyiv-region.
	Region string
	// DSO is the YASNO operator id.
	DSO string
	// Group is the queue, such as 3.1.
	Group string
	// URL overrides the source's address, for tests and mirrors.
	URL string
}

// The source addresses.
const (
	yasnoURL        = "https://app.yasno.ua/api/blackout-service/public/shutdowns/regions/%s/dsos/%s/planned-outages"
	outageDataUAURL = "https://raw.githubusercontent.com/uapowerguardkit/outage-data-ua/main/data/%s.json"
)

// Regions known to each source, for the panel and validation hints.
var (
	YasnoRegions = []Region{
		{ID: "25", DSO: "902", Name: "Київ (ДТЕК Київські електромережі)"},
		{ID: "3", DSO: "301", Name: "Дніпро (ДнЕМ)"},
		{ID: "3", DSO: "303", Name: "Дніпро (ЦЕК)"},
	}
	OutageDataUARegions = []Region{
		{ID: "kyiv", Name: "Київ (ДТЕК)"},
		{ID: "kyiv-region", Name: "Київщина (ДТЕК)"},
		{ID: "dnipro", Name: "Дніпропетровщина (ДТЕК)"},
		{ID: "odesa", Name: "Одещина (ДТЕК)"},
		{ID: "poltava", Name: "Полтавщина"},
	}
)

// Region is a region a source serves.
type Region struct {
	ID   string `json:"id"`
	DSO  string `json:"dso,omitempty"`
	Name string `json:"name"`
}

// Validate checks a configuration.
func (c Config) Validate() error {
	switch c.Source {
	case SourceYasno:
		if c.Region == "" || c.DSO == "" {
			return errors.New("the yasno source needs region and dso")
		}
	case SourceOutageDataUA:
		if c.Region == "" {
			return errors.New("the outage_data_ua source needs region")
		}
	default:
		return fmt.Errorf("unknown source %q, want yasno or outage_data_ua", c.Source)
	}
	if !validGroup(c.Group) {
		return fmt.Errorf("group %q must look like 3.1", c.Group)
	}
	return nil
}

func validGroup(group string) bool {
	a, b, ok := strings.Cut(group, ".")
	if !ok {
		return false
	}
	_, errA := strconv.Atoi(a)
	_, errB := strconv.Atoi(b)
	return errA == nil && errB == nil
}

// Fetch reads the schedule; loc is the operator's time zone.
func Fetch(ctx context.Context, client *http.Client, cfg Config, loc *time.Location) (Schedule, error) {
	url := cfg.URL
	if url == "" {
		switch cfg.Source {
		case SourceYasno:
			url = fmt.Sprintf(yasnoURL, cfg.Region, cfg.DSO)
		default:
			url = fmt.Sprintf(outageDataUAURL, cfg.Region)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Schedule{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Schedule{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Schedule{}, fmt.Errorf("%s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Schedule{}, err
	}
	if cfg.Source == SourceYasno {
		return ParseYasno(data, cfg.Group)
	}
	return ParseOutageDataUA(data, cfg.Group, loc)
}

// ParseYasno reads a YASNO planned-outages response.
func ParseYasno(data []byte, group string) (Schedule, error) {
	type slot struct {
		Start int    `json:"start"`
		End   int    `json:"end"`
		Type  string `json:"type"`
	}
	type day struct {
		Slots  []slot `json:"slots"`
		Date   string `json:"date"`
		Status string `json:"status"`
	}
	var groups map[string]struct {
		Today     *day   `json:"today"`
		Tomorrow  *day   `json:"tomorrow"`
		UpdatedOn string `json:"updatedOn"`
	}
	if err := json.Unmarshal(data, &groups); err != nil {
		return Schedule{}, fmt.Errorf("yasno: %w", err)
	}
	g, ok := groups[group]
	if !ok {
		return Schedule{}, fmt.Errorf("yasno: no group %s", group)
	}
	s := Schedule{Source: SourceYasno, Group: group}
	if t, err := time.Parse(time.RFC3339, g.UpdatedOn); err == nil {
		s.UpdatedAt = &t
	}
	for _, d := range []*day{g.Today, g.Tomorrow} {
		if d == nil {
			continue
		}
		date, err := time.Parse(time.RFC3339, d.Date)
		if err != nil {
			return Schedule{}, fmt.Errorf("yasno: date %q: %w", d.Date, err)
		}
		out := Day{Date: date.Format(time.DateOnly), Start: addMinutes(date, 0), End: addMinutes(date, 24*60), Status: yasnoStatus(d.Status), Outages: []Interval{}}
		for _, sl := range d.Slots {
			if sl.Type != "Definite" {
				continue
			}
			out.Outages = append(out.Outages, Interval{
				Start: addMinutes(date, sl.Start),
				End:   addMinutes(date, sl.End),
			})
		}
		out.Outages = merge(out.Outages)
		if out.Status == StatusSchedule && len(out.Outages) == 0 {
			out.Status = StatusNoOutages
		}
		s.Days = append(s.Days, out)
	}
	return s, nil
}

func yasnoStatus(status string) string {
	switch status {
	case "ScheduleApplies":
		return StatusSchedule
	case "NoOutages":
		return StatusNoOutages
	case "EmergencyShutdowns":
		return StatusEmergency
	default:
		return StatusWaiting
	}
}

// addMinutes is a minute of a local day; across a clock change it keeps
// to the wall clock.
func addMinutes(day time.Time, minutes int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, minutes, 0, 0, day.Location())
}

// ParseOutageDataUA reads an outage-data-ua region file: per day, keyed by
// the day's start as Unix seconds, and per group GPV<group>, each hour 1..24
// of the day as yes (power), no (outage), first or second (an outage in
// the first or second half of the hour), and maybe, mfirst or msecond for
// a possible one.
func ParseOutageDataUA(data []byte, group string, loc *time.Location) (Schedule, error) {
	var file struct {
		Fact *struct {
			Data   map[string]map[string]map[string]string `json:"data"`
			Update string                                  `json:"update"`
		} `json:"fact"`
		Attention *struct {
			Text string `json:"text"`
		} `json:"attention"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return Schedule{}, fmt.Errorf("outage-data-ua: %w", err)
	}
	s := Schedule{Source: SourceOutageDataUA, Group: group}
	if file.Attention != nil {
		s.Notice = strings.TrimSpace(file.Attention.Text)
	}
	if file.Fact == nil {
		return s, nil
	}
	if t, err := time.ParseInLocation("02.01.2006 15:04", file.Fact.Update, loc); err == nil {
		s.UpdatedAt = &t
	}
	keys := make([]string, 0, len(file.Fact.Data))
	for key := range file.Fact.Data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	found := false
	for _, key := range keys {
		unix, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			continue
		}
		date := time.Unix(unix, 0).In(loc)
		date = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)
		hours, ok := file.Fact.Data[key]["GPV"+group]
		if !ok {
			continue
		}
		found = true
		day := Day{Date: date.Format(time.DateOnly), Start: date, End: addMinutes(date, 24*60), Status: StatusSchedule, Outages: []Interval{}}
		for hour := 1; hour <= 24; hour++ {
			start := addMinutes(date, (hour-1)*60)
			mid, end := addMinutes(date, (hour-1)*60+30), addMinutes(date, hour*60)
			switch hours[strconv.Itoa(hour)] {
			case "no":
				day.Outages = append(day.Outages, Interval{Start: start, End: end})
			case "first":
				day.Outages = append(day.Outages, Interval{Start: start, End: mid})
			case "second":
				day.Outages = append(day.Outages, Interval{Start: mid, End: end})
			case "maybe":
				day.Outages = append(day.Outages, Interval{Start: start, End: end, Possible: true})
			case "mfirst":
				day.Outages = append(day.Outages, Interval{Start: start, End: mid, Possible: true})
			case "msecond":
				day.Outages = append(day.Outages, Interval{Start: mid, End: end, Possible: true})
			}
		}
		day.Outages = merge(day.Outages)
		if len(day.Outages) == 0 {
			day.Status = StatusNoOutages
		}
		s.Days = append(s.Days, day)
	}
	if !found && len(keys) > 0 {
		return Schedule{}, fmt.Errorf("outage-data-ua: no group GPV%s", group)
	}
	return s, nil
}

// merge joins outages that touch and are alike.
func merge(in []Interval) []Interval {
	out := []Interval{}
	for _, iv := range in {
		if n := len(out); n > 0 && !out[n-1].End.Before(iv.Start) && out[n-1].Possible == iv.Possible {
			if iv.End.After(out[n-1].End) {
				out[n-1].End = iv.End
			}
			continue
		}
		out = append(out, iv)
	}
	return out
}

// Outages returns the planned outages of every day, in order; possible
// ones only when asked.
func (s Schedule) Outages(possible bool) []Interval {
	var out []Interval
	for _, day := range s.Days {
		for _, iv := range day.Outages {
			if !iv.Possible || possible {
				out = append(out, iv)
			}
		}
	}
	return out
}

// Current returns the planned outage that holds at t.
func (s Schedule) Current(t time.Time) (Interval, bool) {
	for _, iv := range s.Outages(false) {
		if !t.Before(iv.Start) && t.Before(iv.End) {
			return joined(s.Outages(false), iv), true
		}
	}
	return Interval{}, false
}

// Next returns the next planned outage to start after t.
func (s Schedule) Next(t time.Time) (Interval, bool) {
	all := s.Outages(false)
	for _, iv := range all {
		if iv.Start.After(t) {
			return joined(all, iv), true
		}
	}
	return Interval{}, false
}

// joined extends an outage across midnight, where the next day's begins as
// this one ends.
func joined(all []Interval, iv Interval) Interval {
	for _, next := range all {
		if next.Start.Equal(iv.End) {
			iv.End = next.End
		}
	}
	return iv
}

// Within reports whether a planned outage starts or holds between from
// and to.
func (s Schedule) Within(from, to time.Time) bool {
	for _, iv := range s.Outages(false) {
		if iv.Start.Before(to) && iv.End.After(from) {
			return true
		}
	}
	return false
}
