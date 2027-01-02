// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
)

// What the first battery of two GSL051100A answered for itself on 2027-01-02.
const (
	rfnAskedValues = "374511004600f04db000c55c0100ff780000cfa1243c0524b827100272625e0200100cf00cf20cf20cf00cf10cf40cf50cf50cf70cf40cf40cf50cf50cf40cf20cf6040b4d0b560b560b55010b31010b40b992fcdde1d20d"
	rfnAskedStatus = "3745110046003049b100c55c0100100000000000000000000000000000000004000000000100010000000000000000dafbffffc100000000000000000000000000000000000000070100c803e8db9653b0f4840d"
	rfnSearchFrame = "3745110746e0c004e002c55cfbfb0d"
)

// fakeRFN is the CAN/RS485 port of two batteries behind a TCP gateway. talk is
// put on the line over and over, as on the one that links the batteries.
type fakeRFN struct {
	talk     []byte
	requests atomic.Int32
}

func (f *fakeRFN) start(t *testing.T) config.SerialConfig {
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

func (f *fakeRFN) serve(conn net.Conn) {
	defer conn.Close()
	if f.talk != nil {
		go func() {
			for {
				if _, err := conn.Write(f.talk); err != nil {
					return
				}
				time.Sleep(300 * time.Millisecond)
			}
		}()
	}
	request := make([]byte, 64)
	for {
		n, err := conn.Read(request)
		if err != nil {
			return
		}
		f.requests.Add(1)
		if n != 11 || request[3] > 1 {
			continue
		}
		text := rfnAskedValues
		if request[5] == 0xB1 {
			text = rfnAskedStatus
		}
		answer, _ := hex.DecodeString(text)
		if request[3] == 1 {
			answer = ofSecondBattery(answer)
		}
		_, _ = conn.Write(answer[:20])
		time.Sleep(30 * time.Millisecond)
		_, _ = conn.Write(answer[20:])
	}
}

// ofSecondBattery makes the first battery's answer one of address 1.
func ofSecondBattery(answer []byte) []byte {
	answer[3] = 1
	check := answer[len(answer)-3:]
	binary.BigEndian.PutUint16(check, binary.BigEndian.Uint16(check)-1)
	return answer
}

func TestRFNBatteriesAreAskedOneByOne(t *testing.T) {
	t.Parallel()
	fake := &fakeRFN{}
	bus := NewBus()
	t.Cleanup(bus.Close)
	drv, err := modbusprofile.OpenDevice("rfn/bms_battery")
	if err != nil {
		t.Fatal(err)
	}
	cfg := fake.start(t)
	for slave, answers := range map[uint8]bool{0: true, 1: true, 2: false} {
		result, err := bus.Probe(t.Context(), cfg, slave, drv, nil)
		if err != nil && answers {
			t.Fatalf("battery %d: %v", slave, err)
		}
		if (result.Read > 0) != answers || (answers && len(result.Failures) > 0) {
			t.Errorf("battery %d: %+v", slave, result)
		}
	}
}

func TestRFNSendsNothingOnTheBatteriesOwnLine(t *testing.T) {
	t.Parallel()
	search, _ := hex.DecodeString(rfnSearchFrame)
	fake := &fakeRFN{talk: search}
	conn, err := openProtocol(fake.start(t), 0, driver.ProtocolRFN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.handler.Close()
	if _, err := conn.client.ReadHoldingRegisters(0, 1); !errors.Is(err, errRFNLink) {
		t.Errorf("error = %v", err)
	}
	if n := fake.requests.Load(); n != 0 {
		t.Errorf("%d requests were sent", n)
	}
}

func TestRFNNeedsATransparentLine(t *testing.T) {
	t.Parallel()
	cfg := config.DefaultSerial()
	cfg.Port, cfg.NetworkProtocol = "tcp://127.0.0.1:1", "modbus_tcp"
	if _, err := openProtocol(cfg, 0, driver.ProtocolRFN); err == nil || !strings.Contains(err.Error(), "rtu_over_tcp") {
		t.Errorf("error = %v", err)
	}
}
