// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package esphome

import (
	"context"
	"sync"
)

// A proxy gives its Bluetooth connections to the API client that subscribed
// last, so every BLE device reached through one proxy must share one API
// connection. The pool keeps one per proxy address and key.
var pool = struct {
	sync.Mutex
	entries map[string]*poolEntry
}{entries: map[string]*poolEntry{}}

type poolEntry struct {
	mu     sync.Mutex
	client *Client
	refs   int
}

// Acquire returns the shared connection to the proxy, dialing it when there
// is none or the last one ended. Call release when done with it; the
// connection closes when the last user releases it.
func Acquire(ctx context.Context, opts Options) (*Client, func(), error) {
	key := opts.Address + "\x00" + opts.Key
	pool.Lock()
	entry := pool.entries[key]
	if entry == nil {
		entry = &poolEntry{}
		pool.entries[key] = entry
	}
	entry.refs++
	pool.Unlock()

	release := func() {
		pool.Lock()
		defer pool.Unlock()
		entry.refs--
		if entry.refs > 0 {
			return
		}
		delete(pool.entries, key)
		entry.mu.Lock()
		defer entry.mu.Unlock()
		if entry.client != nil {
			_ = entry.client.Close()
			entry.client = nil
		}
	}

	client, err := entry.connect(ctx, opts)
	if err != nil {
		release()
		return nil, nil, err
	}
	return client, release, nil
}

func (e *poolEntry) connect(ctx context.Context, opts Options) (*Client, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.client != nil {
		select {
		case <-e.client.Done():
			e.client = nil
		default:
			return e.client, nil
		}
	}
	client, err := Dial(ctx, opts)
	if err != nil {
		return nil, err
	}
	e.client = client
	return client, nil
}
