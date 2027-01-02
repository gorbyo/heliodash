// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/linkquality"
)

// fullGateway says what a four-port gateway with no room said, and keeps the
// connection or closes it.
func fullGateway(t *testing.T, protocol string, closes bool) config.SerialConfig {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = conn.Write([]byte("Sorry,Limited number of connections\r\n\x00"))
				if !closes {
					_, _ = io.Copy(io.Discard, conn)
				}
			}()
		}
	}()
	cfg := config.DefaultSerial()
	cfg.Port = "tcp://" + listener.Addr().String()
	cfg.NetworkProtocol = protocol
	cfg.Timeout = config.Duration{Duration: time.Second}
	return cfg
}

func TestFullGatewayIsNamed(t *testing.T) {
	for _, test := range []struct{ protocol, profile string }{
		{"modbus_tcp", ""}, {"rtu_over_tcp", ""},
		{"modbus_tcp", "srne/asp"}, {"rtu_over_tcp", "srne/asp"},
		{"rtu_over_tcp", "pace/ascii"}, {"rtu_over_tcp", "jbd/bms"}, {"rtu_over_tcp", "rfn/bms_pack"}, {"rtu_over_tcp", "rfn/bms_battery"},
	} {
		t.Run(test.protocol+" "+test.profile, func(t *testing.T) {
			t.Parallel()
			var drv driver.Driver
			if test.profile != "" {
				var err error
				if drv, err = modbusprofile.OpenDevice(test.profile); err != nil {
					t.Fatal(err)
				}
			}
			started := time.Now()
			_, err := NewBus().Probe(t.Context(), fullGateway(t, test.protocol, false), 1, drv, nil)
			var failure *ReadError
			if !errors.Is(err, ErrGatewayFull) || !errors.As(err, &failure) || failure.Failure != NotConnected {
				t.Errorf("error = %v", err)
			}
			if took := time.Since(started); took > 2*time.Second {
				t.Errorf("took %s", took)
			}
		})
	}
	if cause := linkCause(ErrGatewayFull); cause != linkquality.Connection {
		t.Errorf("counted as %v", cause)
	}
}

// TestFullGatewayThatHangsUp: the text may be lost with the connection, but a
// test of the bus alone, which sends nothing, always gets it.
func TestFullGatewayThatHangsUp(t *testing.T) {
	_, err := NewBus().Probe(t.Context(), fullGateway(t, "modbus_tcp", true), 1, nil, nil)
	if !errors.Is(err, ErrGatewayFull) {
		t.Errorf("error = %v", err)
	}
}
