// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"bytes"
	"encoding/hex"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/esphome/esphometest"
	"github.com/gorbyo/heliodash/internal/jbd"
)

// Answers from JBD's protocol document.
const (
	jbdInfoAnswer  = "DD 03 00 1F 19 DF F8 24 0D A5 0F A0 00 02 24 91 00 00 00 00 00 00 12 57 03 11 04 0B 98 0B A9 0B 96 0B 97 F8 9A 77"
	jbdCellsAnswer = "DD 04 00 1E 0F 66 0F 63 0F 63 0F 64 0F 3E 0F 63 0F 37 0F 5B 0F 65 0F 3B 0F 63 0F 63 0F 3C 0F 66 0F 3D F9 F9 77"
)

// fakeJBD is a BMS behind a TCP gateway. It sleeps through the first asleep
// requests, sends its answers in two pieces, and each one twice if echo is set.
type fakeJBD struct {
	asleep   int32
	echo     bool
	requests atomic.Int32
}

func (f *fakeJBD) start(t *testing.T) config.SerialConfig {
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
	cfg.Timeout = config.Duration{Duration: 600 * time.Millisecond}
	return cfg
}

// answer returns the answer to request, none while the BMS sleeps.
func (f *fakeJBD) answer(request []byte) []byte {
	if f.requests.Add(1) <= f.asleep {
		return nil
	}
	var text string
	switch {
	case bytes.Equal(request, jbd.Request(jbd.CommandInfo)):
		text = jbdInfoAnswer
	case bytes.Equal(request, jbd.Request(jbd.CommandCells)):
		text = jbdCellsAnswer
	}
	answer, _ := hex.DecodeString(strings.ReplaceAll(text, " ", ""))
	if f.echo {
		answer = append(answer, answer...)
	}
	return answer
}

func (f *fakeJBD) serve(conn net.Conn) {
	defer conn.Close()
	request := make([]byte, 7)
	for {
		if _, err := io.ReadFull(conn, request); err != nil {
			return
		}
		answer := f.answer(request)
		if len(answer) == 0 {
			continue
		}
		_, _ = conn.Write(answer[:9])
		time.Sleep(30 * time.Millisecond)
		_, _ = conn.Write(answer[9:])
	}
}

func probeJBD(t *testing.T, cfg config.SerialConfig) ProbeResult {
	t.Helper()
	drv, err := modbusprofile.OpenDevice("jbd/bms")
	if err != nil {
		t.Fatal(err)
	}
	b := NewBus()
	defer b.Close()
	result, err := b.Probe(t.Context(), cfg, 1, drv, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestJBDProbeReadsProfile(t *testing.T) {
	t.Parallel()
	for name, fake := range map[string]*fakeJBD{
		"awake": {}, "asleep": {asleep: 1}, "every answer twice": {echo: true},
	} {
		result := probeJBD(t, fake.start(t))
		if len(result.Failures) > 0 {
			t.Fatalf("%s: %v", name, result.Failures[0])
		}
		got := map[string]string{}
		for _, v := range result.Values {
			got[v.ID] = v.Rendered
		}
		for id, want := range map[string]string{"battery_voltage": "66.23", "battery_current": "20.12", "battery_soc": "87"} {
			if got[id] != want {
				t.Errorf("%s: %s = %q, want %q", name, id, got[id], want)
			}
		}
	}
}

// overBluetooth has a fake proxy answer as f, in 20-byte notifications.
func (f *fakeJBD) overBluetooth(t *testing.T) config.SerialConfig {
	t.Helper()
	srv := &esphometest.Server{Device: 0x112233445566, NotifyUUID: 0xff01, WriteUUID: 0xff02, OnWrite: func(request []byte) [][]byte {
		var pieces [][]byte
		for answer := f.answer(request); len(answer) > 0; {
			n := min(20, len(answer))
			pieces = append(pieces, answer[:n])
			answer = answer[n:]
		}
		return pieces
	}}
	return bleSerial(srv.Start(t), "")
}

func TestJBDOverBluetooth(t *testing.T) {
	t.Parallel()
	for name, fake := range map[string]*fakeJBD{
		"awake": {}, "asleep": {asleep: 1}, "every answer twice": {echo: true},
	} {
		result := probeJBD(t, fake.overBluetooth(t))
		if len(result.Failures) > 0 {
			t.Fatalf("%s: %v", name, result.Failures[0])
		}
		for _, v := range result.Values {
			if v.ID == "battery_current" && v.Rendered != "20.12" {
				t.Errorf("%s: current %s", name, v.Rendered)
			}
		}
	}
}

func TestJBDBluetoothKeepsNamedCharacteristics(t *testing.T) {
	cfg := jbdBluetooth(config.SerialConfig{BLENotifyUUID: "aa01"})
	if cfg.BLENotifyUUID != "aa01" || cfg.BLEWriteUUID != jbd.WriteUUID {
		t.Errorf("got %q and %q", cfg.BLENotifyUUID, cfg.BLEWriteUUID)
	}
}

// TestJBDReconnectsAfterBluetoothLoss: a request on a lost link fails, and
// the next connection works.
func TestJBDReconnectsAfterBluetoothLoss(t *testing.T) {
	t.Parallel()
	cfg := (&fakeJBD{}).overBluetooth(t)
	b := NewBus()
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.closeLocked()
	s := &Service{bus: b}
	target := link{Serial: cfg, Protocol: driver.ProtocolJBD}
	read := func() error {
		_, err := s.readRangeLocked(target, "", jbd.RegisterSOC, 1)
		return err
	}
	if err := read(); err != nil {
		t.Fatal(err)
	}
	ble := b.handler.(*registerView).line.conn.(*bleLine).link.(*bleClientHandler)
	ble.mu.Lock()
	ble.peripheral.Disconnect()
	ble.mu.Unlock()
	if err := read(); err != nil {
		t.Errorf("after the loss: %v", err)
	}
}

func TestJBDSilentBMS(t *testing.T) {
	t.Parallel()
	result := probeJBD(t, (&fakeJBD{asleep: 1000}).start(t))
	if result.Read != 0 || len(result.Failures) == 0 || result.Failures[0].Failure != NoAnswer {
		t.Fatalf("got %+v", result)
	}
}

func TestJBDRefusals(t *testing.T) {
	t.Parallel()
	fake := &fakeJBD{}
	b := NewBus()
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.closeLocked()
	client, err := b.clientLocked(fake.start(t), 1, driver.ProtocolJBD)
	if err != nil {
		t.Fatal(err)
	}
	if words, err := client.ReadHoldingRegisters(jbd.RegisterFirstCell, 15); err != nil || len(words) != 30 {
		t.Errorf("15 cells: %d bytes, error %v", len(words), err)
	}
	if _, err := client.ReadHoldingRegisters(jbd.RegisterFirstCell, 16); err == nil || readFailure(err) != NoRegister {
		t.Errorf("16 of 15 cells: error = %v", err)
	}
	before := fake.requests.Load()
	if _, err := client.WriteSingleRegister(jbd.RegisterSwitches, 0); err == nil || readFailure(err) != NoTable {
		t.Errorf("write: error = %v", err)
	}
	if _, err := client.WriteMultipleRegisters(jbd.RegisterSwitches, 1, []byte{0, 0}); err == nil {
		t.Error("a block write was taken")
	}
	if fake.requests.Load() != before {
		t.Error("a refused write reached the BMS")
	}
}

func TestJBDNeedsRawLine(t *testing.T) {
	cfg := config.DefaultSerial()
	cfg.Port, cfg.NetworkProtocol = "tcp://127.0.0.1:1", "modbus_tcp"
	if _, err := openProtocol(cfg, 1, driver.ProtocolJBD); err == nil || !strings.Contains(err.Error(), "rtu_over_tcp") {
		t.Errorf("error = %v", err)
	}
}
