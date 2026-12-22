// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbus

import (
	"context"
	"errors"
	"sync"
)

var errBLEDisconnected = errors.New("modbus: bluetooth device disconnected")

// frameQueue holds the notifications of a characteristic, each one an
// answer or a piece of one.
type frameQueue struct {
	mu     sync.Mutex
	chunks [][]byte
	signal chan struct{}
}

func newFrameQueue() *frameQueue {
	return &frameQueue{signal: make(chan struct{}, 1)}
}

func (q *frameQueue) push(data []byte) {
	q.mu.Lock()
	q.chunks = append(q.chunks, append([]byte(nil), data...))
	q.mu.Unlock()
	select {
	case q.signal <- struct{}{}:
	default:
	}
}

// reset drops what answers to earlier requests left behind.
func (q *frameQueue) reset() {
	q.mu.Lock()
	q.chunks = nil
	q.mu.Unlock()
	select {
	case <-q.signal:
	default:
	}
}

func (q *frameQueue) next(ctx context.Context, done <-chan struct{}) ([]byte, error) {
	for {
		q.mu.Lock()
		if len(q.chunks) > 0 {
			chunk := q.chunks[0]
			q.chunks = q.chunks[1:]
			q.mu.Unlock()
			return chunk, nil
		}
		q.mu.Unlock()
		select {
		case <-q.signal:
		case <-ctx.Done():
			return nil, errBLETimeout
		case <-done:
			return nil, errBLEDisconnected
		}
	}
}

// awaitResponse returns the first answer that matches request: same slave
// and function, or its exception, the length the request implies and a
// valid CRC. An answer split over several notifications is joined.
func (q *frameQueue) awaitResponse(ctx context.Context, request []byte, done <-chan struct{}) ([]byte, error) {
	slave, function := request[0], request[1]
	for {
		frame, err := q.next(ctx, done)
		if err != nil {
			return nil, err
		}
		if len(frame) < 2 || frame[0] != slave || (frame[1] != function && frame[1] != function|0x80) {
			continue
		}
		want := rtuResponseLength(request)
		if frame[1] != function {
			want = rtuExceptionFrameSize
		}
		for len(frame) < want {
			more, err := q.next(ctx, done)
			if err != nil {
				return nil, err
			}
			frame = append(frame, more...)
		}
		if len(frame) != want || frameCRC(frame) != calculateCRC(frame[:len(frame)-2]) {
			continue
		}
		return frame, nil
	}
}
