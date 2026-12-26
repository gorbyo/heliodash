// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
)

func TestWithTimeoutLockedSetsAndRestores(t *testing.T) {
	var got []time.Duration
	b := &Bus{timeout: 3 * time.Second, setTimeout: func(d time.Duration) { got = append(got, d) }}

	ran := false
	b.withTimeoutLocked(500*time.Millisecond, func() { ran = true })
	if !ran {
		t.Fatal("fn did not run")
	}
	if len(got) != 2 || got[0] != 500*time.Millisecond || got[1] != 3*time.Second {
		t.Fatalf("timeouts set = %v, want [500ms 3s]", got)
	}

	for _, d := range []time.Duration{0, 3 * time.Second, 5 * time.Second} {
		got = nil
		b.withTimeoutLocked(d, func() {})
		if len(got) != 0 {
			t.Errorf("d=%v: timeouts set = %v, want none", d, got)
		}
	}

	b.setTimeout = nil
	ran = false
	b.withTimeoutLocked(time.Millisecond, func() { ran = true })
	if !ran {
		t.Fatal("fn did not run without a setter")
	}
}

// TestShortTimeoutOverModbusTCP follows a gateway that never returns the
// answer to a write of one register, as some do for the SRNE unlock: with a
// short timeout the write after it goes out at once and gets its answer.
func TestShortTimeoutOverModbusTCP(t *testing.T) {
	t.Parallel()

	const silentAddress = 0xE203
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	defer listener.Close()

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			header := make([]byte, 7)
			if _, err := io.ReadFull(conn, header); err != nil {
				return
			}
			pdu := make([]byte, int(binary.BigEndian.Uint16(header[4:6]))-1)
			if _, err := io.ReadFull(conn, pdu); err != nil {
				return
			}
			if pdu[0] == 6 && binary.BigEndian.Uint16(pdu[1:3]) == silentAddress {
				continue
			}
			_, _ = conn.Write(append(header, pdu...)) // a write's answer echoes it
		}
	}()

	serial := config.DefaultSerial()
	serial.Port = "tcp://" + listener.Addr().String()
	serial.NetworkProtocol = "modbus_tcp"
	serial.Timeout = config.Duration{Duration: 3 * time.Second}

	b := NewBus()
	b.mu.Lock()
	defer b.mu.Unlock()
	client, err := b.clientLocked(serial, 1, driver.ProtocolModbus)
	if err != nil {
		t.Fatalf("clientLocked() error = %v", err)
	}

	start := time.Now()
	var unlockErr error
	b.withTimeoutLocked(200*time.Millisecond, func() {
		_, unlockErr = client.WriteSingleRegister(silentAddress, 0)
	})
	if unlockErr == nil {
		t.Fatal("unlock got an answer the gateway never sent")
	}
	if _, err := client.WriteSingleRegister(0xE004, 6); err != nil {
		t.Fatalf("write after the unlock: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("unlock and write took %v, want well under the 3 s bus timeout", elapsed)
	}
}
