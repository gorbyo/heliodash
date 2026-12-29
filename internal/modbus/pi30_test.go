// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"bufio"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/pi30"
)

// fakePI30 is an inverter behind a TCP gateway, answering in two pieces. It
// misses the first missed inquiries.
type fakePI30 struct {
	missed   int32
	answers  map[pi30.Command]string
	requests atomic.Int32
}

// axpertAnswers are made up after the formats in Voltronic's documents.
func axpertAnswers() map[pi30.Command]string {
	return map[pi30.Command]string{
		pi30.CommandStatus:   "230.4 49.9 229.8 50.0 0345 0298 006 410 52.60 012 078 0041 03.5 145.2 52.55 00000 00010110 00 00 00184 010",
		pi30.CommandRating:   "230.0 21.7 230.0 50.0 21.7 5000 4000 48.0 46.0 42.0 56.4 54.0 2 30 060 0 2 1 9 01 0 0 54.0 0 1 000 0",
		pi30.CommandStatus2:  "03.1 327.3 01026",
		pi30.CommandMode:     "L",
		pi30.CommandPVEnergy: "12345678", pi30.CommandLoadEnergy: "00067890",
		pi30.CommandWarnings: "0000010000000000000000000000000000",
	}
}

// pi30Frame gives an answer its checksum: a request differs only by the
// bracket.
func pi30Frame(text string) []byte { return pi30.Request(pi30.Command("(" + text)) }

func (f *fakePI30) start(t *testing.T) config.SerialConfig {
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
			go f.serve(conn)
		}
	}()
	cfg := config.DefaultSerial()
	cfg.Port = "tcp://" + listener.Addr().String()
	cfg.NetworkProtocol = "rtu_over_tcp"
	cfg.Timeout = config.Duration{Duration: time.Second}
	return cfg
}

func (f *fakePI30) serve(conn net.Conn) {
	defer conn.Close()
	lines := bufio.NewReader(conn)
	for {
		request, err := lines.ReadString('\r')
		if err != nil {
			return
		}
		if f.requests.Add(1) <= f.missed {
			continue
		}
		answer := pi30Frame("NAK")
		for command, text := range f.answers {
			if request == string(pi30.Request(command)) {
				answer = pi30Frame(text)
			}
		}
		_, _ = conn.Write(answer[:3])
		time.Sleep(30 * time.Millisecond)
		_, _ = conn.Write(answer[3:])
	}
}

func probePI30(t *testing.T, fake *fakePI30, profile string) ProbeResult {
	t.Helper()
	drv, err := modbusprofile.OpenDevice(profile)
	if err != nil {
		t.Fatal(err)
	}
	b := NewBus()
	defer b.Close()
	result, err := b.Probe(t.Context(), fake.start(t), 1, drv, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPI30ProbeReadsProfile(t *testing.T) {
	t.Parallel()
	for name, fake := range map[string]*fakePI30{
		"awake": {answers: axpertAnswers()}, "misses one": {answers: axpertAnswers(), missed: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			result := probePI30(t, fake, "voltronic/pi30")
			if len(result.Failures) > 0 {
				t.Fatal(result.Failures[0])
			}
			got := map[string]string{}
			for _, v := range result.Values {
				got[v.ID] = v.Rendered
			}
			for id, want := range map[string]string{
				"machine_state": "Grid mode", "grid_voltage": "230.4", "load_power": "298", "battery_voltage": "52.60",
				"battery_current": "-12", "battery_soc": "78", "pv_power": "184", "inverter_temperature": "41",
			} {
				if got[id] != want {
					t.Errorf("%s = %q, want %q", id, got[id], want)
				}
			}
		})
	}
}

func TestPI30MAXAddsTheSecondInput(t *testing.T) {
	t.Parallel()
	result := probePI30(t, &fakePI30{answers: axpertAnswers()}, "voltronic/pi30_max")
	if len(result.Failures) > 0 {
		t.Fatal(result.Failures[0])
	}
	got := map[string]string{}
	for _, v := range result.Values {
		got[v.ID] = v.Rendered
	}
	for id, want := range map[string]string{"pv1_power": "184", "pv2_power": "1026", "pv2_voltage": "327.3", "solar_feed_power": "0"} {
		if got[id] != want {
			t.Errorf("%s = %q, want %q", id, got[id], want)
		}
	}
}

func TestPI30ProbeOfOneInputIsNoFailure(t *testing.T) {
	t.Parallel()
	answers := axpertAnswers()
	delete(answers, pi30.CommandStatus2)
	if result := probePI30(t, &fakePI30{answers: answers}, "voltronic/pi30_max"); len(result.Failures) > 0 || result.Read != 2 {
		t.Errorf("read %d, failures %v", result.Read, result.Failures)
	}
}

func TestPI30RefusedInquiryLeavesTheRest(t *testing.T) {
	t.Parallel()
	answers := axpertAnswers()
	delete(answers, pi30.CommandWarnings)
	conn, err := openProtocol((&fakePI30{answers: answers}).start(t), 1, driver.ProtocolPI30)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.handler.Close()
	_, err = conn.client.ReadHoldingRegisters(pi30.RegisterWarningsLow, 2)
	var refused *gomodbus.ModbusError
	if !errors.As(err, &refused) {
		t.Errorf("a refused inquiry: error = %v", err)
	}
	words, err := conn.client.ReadHoldingRegisters(pi30.RegisterBulkVoltage, 1)
	if err != nil || binary.BigEndian.Uint16(words) != 564 {
		t.Errorf("the next inquiry: % X, %v", words, err)
	}
}

func TestPI30NeedsASerialLine(t *testing.T) {
	cfg := config.DefaultSerial()
	cfg.Port, cfg.NetworkProtocol = "tcp://127.0.0.1:502", "modbus_tcp"
	if _, err := openProtocol(cfg, 1, driver.ProtocolPI30); err == nil || !strings.Contains(err.Error(), "rtu_over_tcp") {
		t.Errorf("error = %v", err)
	}
}
