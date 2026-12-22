// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbus

import (
	"fmt"
	"strings"
	"time"
)

// Poll outcomes, as the service status reports them.
const (
	pollConnected = "connected"
	pollDegraded  = "degraded"
	pollError     = "error"
)

// pollHealth follows the outcome of one poll group of a device and says what
// to log when it changes: the first outcome, a device that stops answering,
// answers in part, or answers again. An unchanged outcome logs nothing, so a
// device that stays down is reported once, not every cycle.
type pollHealth struct {
	outcome string
	since   time.Time
}

// observe records the outcome of a poll cycle at now and returns the message
// to log, or "" if nothing changed. errs are the cycle's errors; quiet keeps
// a first successful outcome out of the log.
func (h *pollHealth) observe(now time.Time, outcome string, errs []string, quiet bool) string {
	previous, since := h.outcome, h.since
	if outcome == previous {
		return ""
	}
	h.outcome, h.since = outcome, now

	detail := summarizeErrors(errs)
	switch previous {
	case "":
		switch outcome {
		case pollConnected:
			if quiet {
				return ""
			}
			return "answering"
		case pollDegraded:
			return "answering in part: " + detail
		default:
			return "not answering: " + detail
		}
	case pollError:
		down := now.Sub(since).Round(time.Second)
		if outcome == pollDegraded {
			return fmt.Sprintf("answering in part again after %s: %s", down, detail)
		}
		return fmt.Sprintf("answering again after %s", down)
	default:
		switch outcome {
		case pollConnected:
			return "answering in full again"
		case pollDegraded:
			return "answering in part: " + detail
		default:
			return "stopped answering: " + detail
		}
	}
}

// summarizeErrors keeps a log line short when every read of a cycle failed:
// the first error and how many others there were.
func summarizeErrors(errs []string) string {
	switch len(errs) {
	case 0:
		return "no error reported"
	case 1:
		return errs[0]
	default:
		return fmt.Sprintf("%s (and %d more)", errs[0], len(errs)-1)
	}
}

// describeLink names the bus and port of a device for log lines.
func describeLink(busID, port string) string {
	port = strings.TrimSpace(port)
	if port == "" {
		return "bus " + busID
	}
	return fmt.Sprintf("bus %s (%s)", busID, port)
}
