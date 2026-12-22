// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package outages

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// Expected is when the power is to come back in the outage that is on.
type Expected struct {
	Until time.Time `json:"until"`
	// Reason is what the notice gives as the cause, when it does.
	Reason string `json:"reason,omitempty"`
	// Entered is set when the owner entered it; else it is the schedule's.
	Entered bool `json:"entered"`
}

// noticeAhead is how far ahead a time of return may be; one further off is
// a slip of the pen.
const noticeAhead = 7 * 24 * time.Hour

const maxReason = 120

var (
	noticeUntil  = regexp.MustCompile(`(?i)відновлення[^0-9]*([0-9]{1,2}:[0-9]{2})[^0-9]+([0-9]{1,2}\.[0-9]{1,2}\.[0-9]{4})`)
	noticeReason = regexp.MustCompile(`(?im)причина\s*:[ \t]*(.+)$`)
	plainTime    = regexp.MustCompile(`^([0-9]{1,2}:[0-9]{2})(?:\s+([0-9]{1,2}\.[0-9]{1,2}\.[0-9]{4}))?$`)
)

// ParseNotice reads when the power comes back from the text an operator
// shows for an address, such as DTEK's "Орієнтовний час відновлення
// електроенергії – до 20:30 22.12.2026", or from a time alone: the next
// 20:30.
func ParseNotice(text string, now time.Time, loc *time.Location) (Expected, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\u00a0", " "))
	found := noticeUntil.FindStringSubmatch(text)
	if found == nil {
		found = plainTime.FindStringSubmatch(text)
	}
	if found == nil {
		return Expected{}, errors.New("no time of return found: paste the operator's notice, or enter a time such as 20:30")
	}
	now = now.In(loc)
	day := found[2]
	if day == "" {
		day = now.Format("2.1.2006")
	}
	until, err := time.ParseInLocation("15:04 2.1.2006", found[1]+" "+day, loc)
	if err != nil {
		return Expected{}, errors.New("the time of return is not a time")
	}
	if found[2] == "" && !until.After(now) {
		until = until.AddDate(0, 0, 1)
	}
	if !until.After(now) {
		return Expected{}, errors.New("the time of return is already past")
	}
	if until.Sub(now) > noticeAhead {
		return Expected{}, errors.New("the time of return is more than a week ahead")
	}
	out := Expected{Until: until, Entered: true}
	if reason := noticeReason.FindStringSubmatch(text); reason != nil {
		runes := []rune(strings.TrimSpace(reason[1]))
		out.Reason = string(runes[:min(len(runes), maxReason)])
	}
	return out, nil
}
