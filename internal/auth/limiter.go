// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package auth

import (
	"sync"
	"time"
)

const (
	// freeAttempts is how many wrong passwords in a row a client may send
	// before it has to wait.
	freeAttempts = 5
	firstLockout = time.Minute
	maxLockout   = 15 * time.Minute
	// forgetAfter drops a client that has not failed for this long.
	forgetAfter = time.Hour
)

// Limiter slows down password guessing. After freeAttempts wrong passwords
// in a row a client is locked out for a minute, and each further wrong
// password doubles the wait, up to 15 minutes. A right password clears the
// count.
type Limiter struct {
	mu      sync.Mutex
	clients map[string]*attempts
}

type attempts struct {
	failures int
	until    time.Time
	last     time.Time
}

func NewLimiter() *Limiter {
	return &Limiter{clients: map[string]*attempts{}}
}

// Wait returns how long client must wait before it may try again; zero
// when it may try now.
func (l *Limiter) Wait(client string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.clients[client]
	if a == nil || !now.Before(a.until) {
		return 0
	}
	return a.until.Sub(now)
}

// Fail records a wrong password from client.
func (l *Limiter) Fail(client string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.forget(now)
	a := l.clients[client]
	if a == nil {
		a = &attempts{}
		l.clients[client] = a
	}
	a.failures++
	a.last = now
	if over := a.failures - freeAttempts; over >= 0 {
		lockout := maxLockout
		if over < 10 {
			lockout = min(firstLockout<<over, maxLockout)
		}
		a.until = now.Add(lockout)
	}
}

// Succeed clears the count of client.
func (l *Limiter) Succeed(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.clients, client)
}

func (l *Limiter) forget(now time.Time) {
	for client, a := range l.clients {
		if now.Sub(a.last) > forgetAfter && !now.Before(a.until) {
			delete(l.clients, client)
		}
	}
}
