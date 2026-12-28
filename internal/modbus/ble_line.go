// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import "context"

// bleLink is a connected BLE device that takes requests on one
// characteristic and answers on another.
type bleLink interface {
	// writeBytes sends data, connecting first when the link is down.
	writeBytes(data []byte) error
	// incoming returns the notifications, and a channel that closes when the
	// device disconnects; the queue is nil while there is no connection.
	incoming() (*frameQueue, <-chan struct{})
	Close() error
}

// bleLine makes a plain line of bytes of a bleLink, for protocols other than
// Modbus. A read waits for linePiece, as on the other lines.
type bleLine struct {
	link bleLink
	rest []byte
}

func (l *bleLine) Write(p []byte) (int, error) {
	if err := l.link.writeBytes(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (l *bleLine) Read(p []byte) (int, error) {
	if len(l.rest) == 0 {
		queue, done := l.link.incoming()
		if queue == nil {
			return 0, errBLEDisconnected
		}
		ctx, cancel := context.WithTimeout(context.Background(), linePiece)
		defer cancel()
		piece, err := queue.next(ctx, done)
		if err != nil {
			return 0, err
		}
		l.rest = piece
	}
	n := copy(p, l.rest)
	l.rest = l.rest[n:]
	return n, nil
}

func (l *bleLine) Close() error { return l.link.Close() }
