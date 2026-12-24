// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
)

// deviceLinks follows which devices answer, for their MQTT availability. The
// zero value is ready for use.
type deviceLinks struct {
	mu   sync.Mutex
	seen map[string]deviceLink
}

// deviceLink is when a device was first asked for and when it last answered.
type deviceLink struct{ first, answered time.Time }

// resume takes up the last answers from before a watchdog restart, so that
// the silence that caused it goes on.
func (l *deviceLinks) resume(answers map[string]time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[string]deviceLink{}
	}
	for id, at := range answers {
		l.seen[id] = deviceLink{first: at}
	}
}

// online reports whether a device that last answered at answered, zero for
// not yet, is there. known is false until its first answer or a silence long
// enough. An answer is remembered when a changed configuration starts the
// device's state anew.
func (l *deviceLinks) online(id string, answered time.Time, silence time.Duration, now time.Time) (online, known bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[string]deviceLink{}
	}
	link, ok := l.seen[id]
	if !ok {
		link.first = now
	}
	if answered.After(link.answered) {
		link.answered = answered
	}
	l.seen[id] = link
	if link.answered.IsZero() {
		return false, now.Sub(link.first) > silence
	}
	return now.Sub(link.answered) <= silence, true
}

// silenceLimit is how long a device must not answer to count as gone, in the
// events and in MQTT alike.
func silenceLimit(cfg config.Config) time.Duration {
	return max(deviceSilence, modbusWatchdogThreshold(cfg))
}

// DeviceOnline reports whether a device answers, and whether that is known.
func (a *App) DeviceOnline(id string) (online, known bool) {
	snapshot, ok := a.DeviceSnapshot(id)
	if !ok {
		return false, false
	}
	return a.links.online(id, snapshot.Services["modbus"].LastSuccess, silenceLimit(a.GetConfig()), time.Now())
}
