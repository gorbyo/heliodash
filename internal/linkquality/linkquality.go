// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package linkquality counts how well each device's requests get through, by
// the hour for the last day. A poll repeats a read that failed, so a noisy
// line may go unnoticed for long: here the first attempts count.
package linkquality

import (
	"sync"
	"time"
)

// Window is how long the counts are kept.
const Window = 24 * time.Hour

// Cause says why an attempt failed.
type Cause string

const (
	// Timeout is no answer in time.
	Timeout Cause = "timeout"
	// Garbled is an answer that is broken or belongs to another request.
	Garbled Cause = "garbled"
	// Connection is a bus that cannot be opened or closed on the request.
	Connection Cause = "connection"
	// Refused is a refusal by the device, such as of a register it does not
	// have. The link worked: the profile may not suit the device.
	Refused Cause = "refused"
)

// Counts are what happened to the requests of a time.
type Counts struct {
	// Reads are the reads of the polls, Recovered those that only a repeat
	// brought, and Lost those that the repeat did not bring either.
	Reads     int `yaml:"reads"`
	Recovered int `yaml:"recovered,omitempty"`
	Lost      int `yaml:"lost,omitempty"`
	// Why first attempts failed; Refused ones are neither recovered nor lost.
	Timeouts   int `yaml:"timeouts,omitempty"`
	Garbled    int `yaml:"garbled,omitempty"`
	Connection int `yaml:"connection,omitempty"`
	Refused    int `yaml:"refused,omitempty"`
	// Unsupported are reads of ranges that the device has never answered
	// while it answers others: some devices are silent for registers they do
	// not have. They are not in Reads.
	Unsupported int `yaml:"unsupported,omitempty"`
	// Answers were timed: AnswerTime is their sum, and Slowest the longest.
	Answers    int           `yaml:"answers,omitempty"`
	AnswerTime time.Duration `yaml:"answer_time,omitempty"`
	Slowest    time.Duration `yaml:"slowest,omitempty"`
	// Writes are the writes asked for, and Rewrites those sent twice.
	Writes   int `yaml:"writes,omitempty"`
	Rewrites int `yaml:"rewrites,omitempty"`
}

func (c *Counts) add(o Counts) {
	c.Reads += o.Reads
	c.Recovered += o.Recovered
	c.Lost += o.Lost
	c.Timeouts += o.Timeouts
	c.Garbled += o.Garbled
	c.Connection += o.Connection
	c.Refused += o.Refused
	c.Unsupported += o.Unsupported
	c.Answers += o.Answers
	c.AnswerTime += o.AnswerTime
	c.Slowest = max(c.Slowest, o.Slowest)
	c.Writes += o.Writes
	c.Rewrites += o.Rewrites
}

// Quality is the share of reads that got through at the first attempt, in
// percent, and false without reads.
func (c Counts) Quality() (float64, bool) {
	if c.Reads == 0 {
		return 0, false
	}
	return 100 * float64(c.Reads-c.Recovered-c.Lost) / float64(c.Reads), true
}

// Answer is the average time to an answer, 0 without one.
func (c Counts) Answer() time.Duration {
	if c.Answers == 0 {
		return 0
	}
	return c.AnswerTime / time.Duration(c.Answers)
}

// Hour are the counts of one hour.
type Hour struct {
	// Start is the first request of the hour.
	Start  time.Time `yaml:"start"`
	Counts `yaml:",inline"`
}

// Range names what a read asks for.
type Range struct {
	Table          string
	Address, Count uint16
}

// Read is the outcome of a poll's read with its repeat.
type Read struct {
	Range Range
	// First is why the first attempt failed, empty if it did not.
	First Cause
	// Lost reports that the repeat failed too.
	Lost bool
	// Took is the time to the answer, 0 without one.
	Took time.Duration
}

// Device counts the requests of one device. A nil Device counts nothing.
type Device struct {
	mu    sync.Mutex
	hours []Hour
	// answered are the ranges answered since the start.
	answered map[Range]bool
}

// Read counts a read that ended at now.
func (d *Device) Read(now time.Time, r Read) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	hour := d.hourLocked(now)
	if r.Lost && r.First == Timeout && len(d.answered) > 0 && !d.answered[r.Range] {
		hour.Unsupported++
		return
	}
	hour.Reads++
	switch r.First {
	case Timeout:
		hour.Timeouts++
	case Garbled:
		hour.Garbled++
	case Connection:
		hour.Connection++
	case Refused:
		hour.Refused++
		return
	}
	if r.Lost {
		hour.Lost++
		return
	}
	if r.First != "" {
		hour.Recovered++
	}
	if d.answered == nil {
		d.answered = map[Range]bool{}
	}
	d.answered[r.Range] = true
	hour.Answers++
	hour.AnswerTime += r.Took
	hour.Slowest = max(hour.Slowest, r.Took)
}

// Write counts a write asked for at now.
func (d *Device) Write(now time.Time) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.hourLocked(now).Writes++
}

// Rewrite counts a write sent a second time.
func (d *Device) Rewrite(now time.Time) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.hourLocked(now).Rewrites++
}

// Hours returns the hours of the last day with requests, oldest first.
func (d *Device) Hours(now time.Time) []Hour {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return recent(d.hours, now)
}

// Total sums hours; since is the first request in them.
func Total(hours []Hour) (total Counts, since time.Time) {
	for i, hour := range hours {
		if i == 0 {
			since = hour.Start
		}
		total.add(hour.Counts)
	}
	return total, since
}

// hourLocked returns the hour of now, dropping those out of the window. A
// clock set back goes on in the last hour.
func (d *Device) hourLocked(now time.Time) *Hour {
	n := len(d.hours)
	if n == 0 || now.Truncate(time.Hour).After(d.hours[n-1].Start.Truncate(time.Hour)) {
		d.hours = append(recent(d.hours, now), Hour{Start: now})
		n = len(d.hours)
	}
	return &d.hours[n-1]
}

// recent copies the hours of the last day: the current one and 23 before.
func recent(hours []Hour, now time.Time) []Hour {
	first := now.Truncate(time.Hour).Add(time.Hour - Window)
	var out []Hour
	for _, hour := range hours {
		if !hour.Start.Before(first) {
			out = append(out, hour)
		}
	}
	return out
}
