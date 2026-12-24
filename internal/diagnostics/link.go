// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package diagnostics

import (
	"fmt"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/linkquality"
)

// linkLines show how the requests got through in the last day, in all and by
// the hour, as "21:00 98.3% reads=240 recovered=3 lost=1 timeout=4
// answer=45ms slowest=320ms".
func linkLines(hours []linkquality.Hour) []string {
	if len(hours) == 0 {
		return nil
	}
	total, since := linkquality.Total(hours)
	lines := []string{"since " + stamp(since) + " " + linkLine(total)}
	for _, hour := range hours {
		lines = append(lines, hour.Start.Local().Format("15:04")+" "+linkLine(hour.Counts))
	}
	return lines
}

func linkLine(c linkquality.Counts) string {
	var parts []string
	if quality, ok := c.Quality(); ok {
		parts = append(parts, fmt.Sprintf("%.1f%%", quality))
	}
	for _, n := range []struct {
		name  string
		count int
	}{
		{"reads", c.Reads}, {"recovered", c.Recovered}, {"lost", c.Lost},
		{"timeout", c.Timeouts}, {"garbled", c.Garbled}, {"connection", c.Connection},
		{"refused", c.Refused}, {"unsupported", c.Unsupported},
		{"writes", c.Writes}, {"rewrites", c.Rewrites},
	} {
		if n.count > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", n.name, n.count))
		}
	}
	if c.Answers > 0 {
		parts = append(parts, "answer="+c.Answer().Round(time.Millisecond).String(), "slowest="+c.Slowest.Round(time.Millisecond).String())
	}
	return strings.Join(parts, " ")
}
