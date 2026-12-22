// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbus

import (
	"context"
	"errors"
	"testing"
	"time"
)

func rtuFrame(body ...byte) []byte {
	frame := append(body, 0, 0)
	appendCRC(frame)
	return frame
}

func TestFrameQueueTakesOnlyTheMatchingAnswer(t *testing.T) {
	request := rtuFrame(0x00, 0x04, 0x20, 0x00, 0x00, 0x03)
	answer := rtuFrame(0x00, 0x04, 0x06, 0x15, 0x1f, 0x00, 0x00, 0x00, 0x00)

	q := newFrameQueue()
	// Answers to another client's requests come first: a longer read of
	// the same slave, another function, another slave and a bad CRC.
	q.push(rtuFrame(0x00, 0x04, 0x02, 0x03, 0xe8))
	q.push(rtuFrame(0x00, 0x03, 0x06, 1, 2, 3, 4, 5, 6))
	q.push(rtuFrame(0x01, 0x04, 0x06, 1, 2, 3, 4, 5, 6))
	bad := append([]byte(nil), answer...)
	bad[len(bad)-1] ^= 0xff
	q.push(bad)
	// The answer arrives in two notifications.
	q.push(answer[:5])
	q.push(answer[5:])

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := q.awaitResponse(ctx, request, make(chan struct{}))
	if err != nil {
		t.Fatalf("awaitResponse() error = %v", err)
	}
	if string(got) != string(answer) {
		t.Fatalf("awaitResponse() = % x, want % x", got, answer)
	}
}

func TestFrameQueueTakesAnException(t *testing.T) {
	request := rtuFrame(0x00, 0x04, 0x20, 0x00, 0x00, 0x03)
	exception := rtuFrame(0x00, 0x84, 0x02)

	q := newFrameQueue()
	q.push(exception)
	got, err := q.awaitResponse(context.Background(), request, make(chan struct{}))
	if err != nil || string(got) != string(exception) {
		t.Fatalf("awaitResponse() = % x, %v; want % x", got, err, exception)
	}
}

func TestFrameQueueTimeoutAndDisconnect(t *testing.T) {
	request := rtuFrame(0x00, 0x04, 0x20, 0x00, 0x00, 0x03)

	q := newFrameQueue()
	q.push(rtuFrame(0x00, 0x04, 0x02, 0x03, 0xe8))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := q.awaitResponse(ctx, request, make(chan struct{})); !errors.Is(err, errBLETimeout) {
		t.Fatalf("error = %v, want a timeout", err)
	}

	done := make(chan struct{})
	close(done)
	if _, err := q.awaitResponse(context.Background(), request, done); !errors.Is(err, errBLEDisconnected) {
		t.Fatalf("error = %v, want a disconnect", err)
	}
}

func TestFrameQueueResetDropsEarlierAnswers(t *testing.T) {
	request := rtuFrame(0x00, 0x04, 0x20, 0x00, 0x00, 0x01)
	q := newFrameQueue()
	q.push(rtuFrame(0x00, 0x04, 0x02, 0x03, 0xe8))
	q.reset()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := q.awaitResponse(ctx, request, make(chan struct{})); !errors.Is(err, errBLETimeout) {
		t.Fatalf("error = %v, want a timeout after reset", err)
	}
}

func TestBlueZNames(t *testing.T) {
	if got := formatMAC(0xC0D63C4C83E2); got != "C0:D6:3C:4C:83:E2" {
		t.Errorf("formatMAC() = %q", got)
	}
	if got := bluezWriteType([]string{"read", "write-without-response", "write"}); got != "command" {
		t.Errorf("write type = %q, want command", got)
	}
	if got := bluezWriteType([]string{"write"}); got != "request" {
		t.Errorf("write type = %q, want request", got)
	}
}
