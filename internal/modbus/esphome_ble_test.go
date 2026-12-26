// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/esphome/esphometest"
)

// fakeSeplos answers Modbus RTU reads of input registers: register r holds
// r+slave, so each answer tells which slave and registers were read. The
// answer is split into 20-byte notifications, as a BLE link with the
// default MTU sends it.
func fakeSeplos(t *testing.T, silent byte) func([]byte) [][]byte {
	return func(req []byte) [][]byte {
		if len(req) != 8 || calculateCRC(req[:6]) != frameCRC(req) {
			t.Errorf("bad request % X", req)
			return nil
		}
		slave, fc := req[0], req[1]
		if slave == silent {
			return nil
		}
		start := binary.BigEndian.Uint16(req[2:])
		count := binary.BigEndian.Uint16(req[4:])
		var resp []byte
		if fc != 0x04 {
			resp = []byte{slave, fc | 0x80, 0x01, 0, 0}
		} else {
			resp = []byte{slave, fc, byte(count * 2)}
			for i := range count {
				resp = binary.BigEndian.AppendUint16(resp, start+i+uint16(slave))
			}
			resp = append(resp, 0, 0)
		}
		appendCRC(resp)
		var chunks [][]byte
		for len(resp) > 20 {
			chunks = append(chunks, resp[:20])
			resp = resp[20:]
		}
		return append(chunks, resp)
	}
}

func bleSerial(addr, key string) config.SerialConfig {
	serial := config.DefaultSerial()
	serial.Port = "esphome://" + addr
	serial.NetworkProtocol = "esphome_ble"
	serial.APIKey = key
	serial.BLEAddress = "11:22:33:44:55:66"
	serial.Timeout = config.Duration{Duration: 500 * time.Millisecond}
	return serial
}

func TestESPHomeBLEReadsRegisters(t *testing.T) {
	srv := &esphometest.Server{Device: 0x112233445566, OnWrite: fakeSeplos(t, 9)}
	srv.Key = esphometest.GenerateKey(t)
	addr := srv.Start(t)

	serial := bleSerial(addr, srv.Key)
	if err := serial.Validate(); err != nil {
		t.Fatal(err)
	}
	bus := NewBus()
	defer bus.Close()

	read := func(slave uint8, start, count uint16) ([]byte, error) {
		bus.mu.Lock()
		defer bus.mu.Unlock()
		client, err := bus.clientLocked(serial, slave, driver.ProtocolModbus)
		if err != nil {
			return nil, err
		}
		return client.ReadInputRegisters(start, count)
	}

	// The system data of a Seplos BMS V3 is at address 0: 26 registers,
	// an answer of 57 bytes in three notifications.
	data, err := read(0, 0x2000, 0x1A)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 52 || binary.BigEndian.Uint16(data) != 0x2000 || binary.BigEndian.Uint16(data[50:]) != 0x2019 {
		t.Fatalf("slave 0 data = % X", data)
	}
	data, err = read(2, 0x1000, 3)
	if err != nil {
		t.Fatal(err)
	}
	if binary.BigEndian.Uint16(data) != 0x1002 {
		t.Fatalf("slave 2 data = % X", data)
	}

	// A device that does not answer times out without dropping the link.
	if _, err := read(9, 0x1000, 1); err == nil {
		t.Fatal("expected a timeout")
	}
	if _, err := read(1, 0x1000, 1); err != nil {
		t.Fatalf("read after a timeout: %v", err)
	}
	if got := srv.Connects(); got != 1 {
		t.Fatalf("BLE connects = %d, want 1", got)
	}
	if !srv.NotificationsEnabled() {
		t.Fatal("notifications not enabled")
	}
}

// TestESPHomeBLESkipsOtherClientsAnswers follows a Seplos BMS V3 that sends
// every answer to each connected client: the answer to another client's
// longer read arrives first and must not be taken for this one.
func TestESPHomeBLESkipsOtherClientsAnswers(t *testing.T) {
	seplos := fakeSeplos(t, 9)
	other := []byte{0x00, 0x04, 0x20, 0x00, 0x00, 0x13, 0, 0}
	appendCRC(other)
	srv := &esphometest.Server{Device: 0x112233445566, OnWrite: func(req []byte) [][]byte {
		return append(seplos(other), seplos(req)...)
	}}
	srv.Key = esphometest.GenerateKey(t)
	addr := srv.Start(t)

	bus := NewBus()
	defer bus.Close()
	bus.mu.Lock()
	defer bus.mu.Unlock()
	client, err := bus.clientLocked(bleSerial(addr, srv.Key), 0, driver.ProtocolModbus)
	if err != nil {
		t.Fatal(err)
	}
	data, err := client.ReadInputRegisters(0x2000, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 4 || binary.BigEndian.Uint16(data) != 0x2000 || binary.BigEndian.Uint16(data[2:]) != 0x2001 {
		t.Fatalf("data = % X, want 20 00 20 01", data)
	}
}

func TestESPHomeBLEReconnectsAfterProxyLoss(t *testing.T) {
	srv := &esphometest.Server{Device: 0x112233445566, OnWrite: fakeSeplos(t, 0xFF)}
	addr := srv.Start(t)
	serial := bleSerial(addr, "")

	handler, err := newBLEClientHandler(serial, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer handler.Close()
	request := []byte{1, 0x04, 0x10, 0x00, 0x00, 0x01, 0, 0}
	appendCRC(request)
	if _, err := handler.Send(request); err != nil {
		t.Fatal(err)
	}
	// Simulate the proxy dropping the BLE link.
	handler.mu.Lock()
	handler.peripheral.Disconnect()
	handler.mu.Unlock()
	if _, err := handler.Send(request); err != nil {
		t.Fatalf("send after disconnect: %v", err)
	}
	if got := srv.Connects(); got != 2 {
		t.Fatalf("BLE connects = %d, want 2", got)
	}
}
