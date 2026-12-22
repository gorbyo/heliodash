// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package notify

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"
)

const (
	// maxAge is how long a message waits to be sent: later it is no news.
	maxAge = 12 * time.Hour
	// maxPending limits the messages waiting on one channel.
	maxPending = 50
	// firstRetry and lastRetry are the pauses between the tries, which
	// double from one to the other.
	firstRetry = 10 * time.Second
	lastRetry  = 5 * time.Minute
)

// Path returns the file of a configuration's queue.
func Path(configPath string) string { return configPath + ".notifications.json" }

// Status is how a channel does.
type Status struct {
	Channel string `json:"channel"`
	// Recipient is the chat's name or ID, for Telegram.
	Recipient string     `json:"recipient,omitempty"`
	LastSent  *time.Time `json:"lastSent,omitempty"`
	// Error is that of the last try, empty after a success.
	Error   string `json:"error,omitempty"`
	Pending int    `json:"pending"`
}

// lane is the queue of one channel.
type lane struct {
	Pending  []Message  `json:"pending,omitempty"`
	LastSent *time.Time `json:"lastSent,omitempty"`
	Error    string     `json:"error,omitempty"`

	next  time.Time
	pause time.Duration
}

// saved is what the file keeps across restarts.
type saved struct {
	Lanes map[string]*lane `json:"channels,omitempty"`
	// BatteryLow is set once a low battery was told of, until it is
	// charged again.
	BatteryLow bool `json:"batteryLow,omitempty"`
}

// Notifier keeps the messages until they are sent.
type Notifier struct {
	path   string
	config func() Config
	client *http.Client
	wake   chan struct{}

	mu    sync.Mutex
	saved saved
}

// Open returns the notifier that keeps its queue at path and sends by what
// config returns at the time.
func Open(path string, config func() Config) *Notifier {
	n := &Notifier{path: path, config: config, client: newClient(), wake: make(chan struct{}, 1)}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &n.saved)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("notifications: ignoring %s: %v", path, err)
		n.saved = saved{}
	}
	if n.saved.Lanes == nil {
		n.saved.Lanes = map[string]*lane{}
	}
	for name, l := range n.saved.Lanes {
		if l == nil {
			delete(n.saved.Lanes, name)
		}
	}
	return n
}

func (n *Notifier) saveLocked() {
	data, err := json.Marshal(n.saved)
	if err == nil {
		err = os.WriteFile(n.path, data, 0o600)
	}
	if err != nil {
		log.Printf("notifications: save %s: %v", n.path, err)
	}
}

// Send queues a message for every channel.
func (n *Notifier) Send(msg Message) {
	channels := n.config().channels()
	if len(channels) == 0 {
		return
	}
	n.mu.Lock()
	n.adoptLocked(channels)
	for _, ch := range channels {
		l := n.saved.Lanes[ch.key()]
		if l == nil {
			l = &lane{}
			n.saved.Lanes[ch.key()] = l
		}
		l.Pending = append(l.Pending, msg)
		if over := len(l.Pending) - maxPending; over > 0 {
			l.Pending = slices.Delete(l.Pending, 0, over)
		}
	}
	n.saveLocked()
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

// BatteryLow reports whether a low battery was told of.
func (n *Notifier) BatteryLow() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.saved.BatteryLow
}

// SetBatteryLow keeps whether a low battery was told of.
func (n *Notifier) SetBatteryLow(low bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.saved.BatteryLow != low {
		n.saved.BatteryLow = low
		n.saveLocked()
	}
}

// Status returns the state of each channel the configuration sets.
func (n *Notifier) Status() []Status {
	out := []Status{}
	channels := n.config().channels()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.adoptLocked(channels)
	for _, ch := range channels {
		status := Status{Channel: ch.name(), Recipient: ch.recipient()}
		if l := n.saved.Lanes[ch.key()]; l != nil {
			status.LastSent, status.Error, status.Pending = l.LastSent, l.Error, len(l.Pending)
		}
		out = append(out, status)
	}
	return out
}

// Run sends the queued messages until ctx ends.
func (n *Notifier) Run(ctx context.Context) error {
	ticker := time.NewTicker(firstRetry / 2)
	defer ticker.Stop()
	for {
		n.deliver(ctx, time.Now())
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-n.wake:
		}
	}
}

// deliver sends what is due on every channel at once, so that a slow one
// does not hold up the others.
func (n *Notifier) deliver(ctx context.Context, now time.Time) {
	var wg sync.WaitGroup
	channels := n.config().channels()
	n.dropUnset(channels)
	for _, ch := range channels {
		wg.Go(func() {
			for n.sendNext(ctx, ch, now) {
			}
		})
	}
	wg.Wait()
}

// adoptLocked gives the queue of the only chat 0.15.0 had to the first one.
func (n *Notifier) adoptLocked(channels []channel) {
	old := n.saved.Lanes[ChannelTelegram]
	if old == nil {
		return
	}
	for _, ch := range channels {
		if ch.name() == ChannelTelegram {
			delete(n.saved.Lanes, ChannelTelegram)
			n.saved.Lanes[ch.key()] = old
			n.saveLocked()
			return
		}
	}
}

// dropUnset forgets the queues of channels no longer set.
func (n *Notifier) dropUnset(channels []channel) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.adoptLocked(channels)
	for name := range n.saved.Lanes {
		if !slices.ContainsFunc(channels, func(ch channel) bool { return ch.key() == name }) {
			delete(n.saved.Lanes, name)
			n.saveLocked()
		}
	}
}

// sendNext sends the oldest message of a channel and reports whether the
// next one may follow.
func (n *Notifier) sendNext(ctx context.Context, ch channel, now time.Time) bool {
	msg, ok := n.due(ch.key(), now)
	if !ok {
		return false
	}
	err := ch.send(ctx, n.client, msg)
	if ctx.Err() != nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	l := n.saved.Lanes[ch.key()]
	previous := l.Error
	var refused refusedError
	switch {
	case err == nil:
		at := time.Now()
		l.LastSent, l.Error, l.pause, l.next = &at, "", 0, time.Time{}
		if previous != "" {
			log.Printf("notifications: %s works again", ch.name())
		}
	case errors.As(err, &refused):
		l.Error, l.pause, l.next = err.Error(), 0, time.Time{}
		log.Printf("notifications: %s refused %s: %v", ch.name(), msg.Event, err)
	default:
		l.Error = err.Error()
		l.pause = min(max(2*l.pause, firstRetry), lastRetry)
		l.next = now.Add(l.pause)
		if previous == "" {
			log.Printf("notifications: %s: %v; trying again", ch.name(), err)
		}
		return false
	}
	// Send may have dropped the oldest meanwhile.
	if len(l.Pending) > 0 && l.Pending[0] == msg {
		l.Pending = slices.Delete(l.Pending, 0, 1)
	}
	n.saveLocked()
	return true
}

// due returns the oldest message of a channel when it is time to send it,
// dropping those too old.
func (n *Notifier) due(name string, now time.Time) (Message, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	l := n.saved.Lanes[name]
	if l == nil {
		return Message{}, false
	}
	dropped := 0
	for len(l.Pending) > 0 && now.Sub(l.Pending[0].Time) > maxAge {
		l.Pending = slices.Delete(l.Pending, 0, 1)
		dropped++
	}
	if dropped > 0 {
		log.Printf("notifications: %s: %d messages not sent within %s dropped", name, dropped, maxAge)
		n.saveLocked()
	}
	if len(l.Pending) == 0 || now.Before(l.next) {
		return Message{}, false
	}
	return l.Pending[0], true
}
