// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/rfn"
)

// jkState is a battery's state with a voltage in mV, charging at 4 A, at 54 %.
func jkState(battery byte, mv uint32) []byte {
	frame := make([]byte, 300)
	copy(frame, []byte{0x55, 0xAA, 0xEB, 0x90, 2, 1})
	data := frame[6:]
	for cell := range 16 {
		binary.LittleEndian.PutUint16(data[2*cell:], uint16(mv/16))
	}
	binary.LittleEndian.PutUint32(data[0x90:], mv)
	binary.LittleEndian.PutUint32(data[0x98:], 4000)
	data[0xA7], data[0xB8] = 54, 100
	for _, b := range frame[:299] {
		frame[299] += b
	}
	ack := []byte{battery, 0x10, 0x16, 0x20, 0x00, 0x01, 0, 0}
	appendCRC(ack)
	return append(frame, ack...)
}

// jkLine is a TCP gateway to a line on which batteries speak by themselves.
type jkLine struct {
	received, connections atomic.Int32
}

func (l *jkLine) start(t *testing.T, rounds int, round []byte) config.SerialConfig {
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
			l.connections.Add(1)
			go func() {
				n, _ := io.Copy(io.Discard, conn)
				l.received.Add(int32(n))
			}()
			go func() {
				defer conn.Close()
				for i := 0; i != rounds; i++ {
					if _, err := conn.Write(round); err != nil {
						return
					}
					time.Sleep(30 * time.Millisecond)
				}
			}()
		}
	}()
	cfg := config.DefaultSerial()
	cfg.Port = "tcp://" + listener.Addr().String()
	cfg.NetworkProtocol = "rtu_over_tcp"
	cfg.Timeout = config.Duration{Duration: time.Second}
	return cfg
}

func TestJKBatteriesAreHeard(t *testing.T) {
	drv, err := modbusprofile.OpenDevice("jk/pb_listen")
	if err != nil {
		t.Fatal(err)
	}
	line := &jkLine{}
	cfg := line.start(t, -1, append(jkState(0, 53120), jkState(1, 52960)...))
	b := NewBus()
	for battery, want := range map[uint8]string{0: "53.12", 1: "52.96"} {
		result, err := b.Probe(t.Context(), cfg, battery, drv, nil)
		if err != nil || len(result.Failures) > 0 {
			t.Fatalf("battery %d: %v, %v", battery, err, result.Failures)
		}
		got := map[string]string{}
		for _, v := range result.Values {
			got[v.ID] = v.Rendered
		}
		if got["battery_voltage"] != want || got["battery_current"] != "-4.00" {
			t.Errorf("battery %d: %v", battery, got)
		}
	}

	// Every point of the profile has its place in a state.
	b.mu.Lock()
	s := &Service{bus: b}
	target := link{Serial: cfg, SlaveID: 1, Protocol: driver.ProtocolJKListen}
	got := map[string]string{}
	for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
		for _, r := range driver.ReadPlan(drv, group) {
			words, err := s.readRangeLocked(target, r.Table, r.Start, r.Count)
			if err != nil {
				t.Errorf("0x%04X: %v", r.Start, err)
			}
			for _, v := range decodeRange(r, words) {
				got[v.ID] = v.Rendered
			}
		}
	}
	if got["battery_soc"] != "54" || got["battery_soh"] != "100" || got["cell_16_voltage"] != "3.310" {
		t.Errorf("values = %v", got)
	}
	b.closeLocked()
	b.mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	if n := line.received.Load(); n != 0 {
		t.Errorf("%d bytes were sent to a line that is only listened to", n)
	}
}

// seplosRound is a round of two Seplos POLO L packs that charged at 4.5 and
// 4.7 A.
var seplosRound, _ = hex.DecodeString("02041000001274f4020424151601c3497351400dc4038803d200dc0d2d0b420d2f0d2c0b460b3c00000050005003e8973302041100001a74ce0204340d2e0d2f0d2e0d2c0d2e0d2e0d2e0d2e0d2d0d2e0d2e0d2e0d2e0d2e0d2c0d2d0b410b450b3c0b460aab0aab0aab0aab0b500b485404020112000090392d020112000000000000000002000000000000430000e84d010424151701b847e851400d02037503d300d00d2e0b420d2f0d2c0b480b3d00000050005003e8d02c0104340d2f0d2f0d2e0d2f0d2f0d2f0d2e0d2e0d2c0d2e0d2e0d2e0d2e0d2f0d2e0d2e0b3d0b480b3e0b450aab0aab0aab0aab0b540b4a48b0010112000000000000000002000000000000430000db7e")

// TestSeplosPacksAreHeard: both packs are read without a word to them.
func TestSeplosPacksAreHeard(t *testing.T) {
	drv, err := modbusprofile.OpenDevice("seplos/bms_v3_listen")
	if err != nil {
		t.Fatal(err)
	}
	line := &jkLine{}
	cfg := line.start(t, -1, seplosRound)
	b := NewBus()
	b.mu.Lock()
	s := &Service{bus: b}
	for battery, want := range map[uint8]map[string]string{
		1: {"battery_voltage": "53.99", "battery_current": "-4.40", "battery_soc": "88.5", "cell_16_voltage": "3.374"},
		2: {"battery_voltage": "53.98", "battery_current": "-4.51", "battery_soc": "90.4", "cell_16_voltage": "3.373"},
	} {
		target := link{Serial: cfg, SlaveID: battery, Protocol: driver.ProtocolSeplosListen}
		got := map[string]string{}
		for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
			for _, r := range driver.ReadPlan(drv, group) {
				words, err := s.readRangeLocked(target, r.Table, r.Start, r.Count)
				if err != nil {
					t.Errorf("0x%04X: %v", r.Start, err)
				}
				for _, v := range decodeRange(r, words) {
					got[v.ID] = v.Rendered
				}
			}
		}
		for id, value := range want {
			if got[id] != value {
				t.Errorf("battery %d: %s = %s, want %s", battery, id, got[id], value)
			}
		}
	}
	b.closeLocked()
	b.mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	if n := line.received.Load(); n != 0 {
		t.Errorf("%d bytes were sent to a line that is only listened to", n)
	}
}

// rfnValues is what battery 1 of a pair of GSL batteries answered when it
// charged at 5.9 A.
var rfnValues, _ = hex.DecodeString("374511014600f04db000c55c0101024e0000d1a120e40524b8271002d6595e0001100d170d150d160d140d180d120d160d140d150d110d130d160d130d150d140d1b040b450b460b470b46010b44010b50a2934780f10a0d")

// TestRFNBatteryIsHeard: the second battery is read without a word to it.
func TestRFNBatteryIsHeard(t *testing.T) {
	drv, err := modbusprofile.OpenDevice("rfn/bms_pack")
	if err != nil {
		t.Fatal(err)
	}
	line := &jkLine{}
	cfg := line.start(t, -1, rfnValues)
	b := NewBus()
	b.mu.Lock()
	s := &Service{bus: b}
	target := link{Serial: cfg, SlaveID: 1, Protocol: driver.ProtocolRFNLink}
	got := map[string]string{}
	for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
		for _, r := range driver.ReadPlan(drv, group) {
			words, err := s.readRangeLocked(target, r.Table, r.Start, r.Count)
			if err != nil {
				t.Errorf("register %d: %v", r.Start, err)
			}
			for _, v := range decodeRange(r, words) {
				got[v.ID] = v.Rendered
			}
		}
	}
	for id, want := range map[string]string{
		"battery_current": "-5.90", "battery_voltage": "53.67", "battery_soc": "89", "cell_16_voltage": "3.355", "environment_temperature": "16.5",
	} {
		if got[id] != want {
			t.Errorf("%s = %s, want %s", id, got[id], want)
		}
	}
	b.closeLocked()
	b.mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	if n := line.received.Load(); n != 0 {
		t.Errorf("%d bytes were sent to a line that is only listened to", n)
	}
}

// rfnLine is a gateway to the line of a pair: the first battery asks the
// second and then is silent for a while. It answers a request for itself.
type rfnLine struct {
	silence  time.Duration
	deaf     bool
	requests atomic.Int32
	// outOfPlace counts bytes that came while a battery spoke or that were no
	// request for the first battery's values.
	outOfPlace atomic.Int32
}

func (l *rfnLine) start(t *testing.T) config.SerialConfig {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	// The first battery's answer is the second's with its address, 0, and with
	// a checksum that is larger by 1.
	first := bytes.Clone(rfnValues)
	first[3] = 0
	first[len(first)-2]++
	status, _ := hex.DecodeString("3745110146b10000fef70d")
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		heard := make(chan []byte, 10)
		go func() {
			buf := make([]byte, 64)
			for {
				n, err := conn.Read(buf)
				if err != nil {
					return
				}
				heard <- bytes.Clone(buf[:n])
			}
		}()
		for {
			for _, frame := range [][]byte{rfnValues, status} {
				if _, err := conn.Write(frame); err != nil {
					return
				}
				time.Sleep(20 * time.Millisecond)
				select {
				case got := <-heard:
					l.outOfPlace.Add(int32(len(got)))
				default:
				}
			}
			pause := time.After(l.silence)
		waiting:
			for {
				select {
				case got := <-heard:
					if !bytes.Equal(got, rfn.ValuesRequest(0)) {
						l.outOfPlace.Add(int32(len(got)))
						continue
					}
					l.requests.Add(1)
					if !l.deaf {
						_, _ = conn.Write(first)
					}
				case <-pause:
					break waiting
				}
			}
		}
	}()
	cfg := config.DefaultSerial()
	cfg.Port, cfg.NetworkProtocol = "tcp://"+listener.Addr().String(), "rtu_over_tcp"
	return cfg
}

func (l *rfnLine) open(t *testing.T, round time.Duration) *listenerHandler {
	t.Helper()
	handler, err := newListenerHandler(l.start(t), 0, linkProtocols[driver.ProtocolRFNLink])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = handler.Close() })
	handler.listener.round = round
	return handler
}

// TestRFNFirstBatteryIsAskedOnce: all values come from one request, in a pause
// that was measured before.
func TestRFNFirstBatteryIsAskedOnce(t *testing.T) {
	line := &rfnLine{silence: 400 * time.Millisecond}
	handler := line.open(t, 2*time.Second)
	for range 3 {
		registers, err := handler.listener.registersAt(0)
		if err != nil {
			t.Fatal(err)
		}
		if registers[2] == 0 {
			t.Errorf("registers = %v", registers)
		}
	}
	time.Sleep(time.Second) // two more pauses
	if asked, wrong := line.requests.Load(), line.outOfPlace.Load(); asked != 1 || wrong != 0 {
		t.Errorf("%d requests, %d bytes out of place; want one request", asked, wrong)
	}
}

// TestRFNNothingIsSentWithoutAPause: on a line too busy for a request the
// first battery is not read.
func TestRFNNothingIsSentWithoutAPause(t *testing.T) {
	line := &rfnLine{silence: 200 * time.Millisecond}
	handler := line.open(t, 500*time.Millisecond)
	if _, err := handler.listener.registersAt(0); !errors.Is(err, errNotHeard) {
		t.Errorf("error = %v", err)
	}
	if asked, wrong := line.requests.Load(), line.outOfPlace.Load(); asked != 0 || wrong != 0 {
		t.Errorf("%d requests and %d other bytes were sent", asked, wrong)
	}
}

// TestRFNDeafFirstBatteryGetsARest: after two tries it is left alone for a
// while, and the second battery goes on.
func TestRFNDeafFirstBatteryGetsARest(t *testing.T) {
	line := &rfnLine{silence: 400 * time.Millisecond, deaf: true}
	handler := line.open(t, 800*time.Millisecond)
	for range 3 {
		if _, err := handler.listener.registersAt(0); !errors.Is(err, errNotHeard) {
			t.Errorf("error = %v", err)
		}
	}
	if asked := line.requests.Load(); asked != 2 {
		t.Errorf("asked %d times, want 2", asked)
	}
	handler.listener.setBattery(1)
	if _, err := handler.listener.registersAt(0); err != nil {
		t.Errorf("the second battery: %v", err)
	}
}

// TestJKSilentBattery: a battery that is not there must not cost the others
// their connection, nor be waited for at every read.
func TestJKSilentBattery(t *testing.T) {
	line := &jkLine{}
	cfg := line.start(t, -1, jkState(0, 53120))
	b := NewBus()
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.closeLocked()
	if _, err := b.clientLocked(cfg, 5, driver.ProtocolJKListen); err != nil {
		t.Fatal(err)
	}
	b.handler.(*listenerHandler).listener.round = 200 * time.Millisecond
	s := &Service{bus: b}
	target := link{Serial: cfg, SlaveID: 5, Protocol: driver.ProtocolJKListen}
	started := time.Now()
	for range 5 {
		_, err := s.readRangeLocked(target, registers.TableHolding, 0x1290, 2)
		var failure *ReadError
		if !errors.Is(err, errNotHeard) || !errors.As(err, &failure) || failure.Failure != NoAnswer {
			t.Fatalf("error = %v", err)
		}
	}
	if took := time.Since(started); took > time.Second {
		t.Errorf("five reads took %s", took)
	}
	target.SlaveID = 0
	if _, err := s.readRangeLocked(target, registers.TableHolding, 0x1290, 2); err != nil {
		t.Errorf("battery 0: %v", err)
	}
	if n := line.connections.Load(); n != 1 {
		t.Errorf("%d connections", n)
	}
}

func TestJKReconnectsAfterALostLine(t *testing.T) {
	line := &jkLine{}
	cfg := line.start(t, 1, nil) // closes each connection at once
	b := NewBus()
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.closeLocked()
	s := &Service{bus: b}
	started := time.Now()
	_, err := s.readRangeLocked(link{Serial: cfg, SlaveID: 0, Protocol: driver.ProtocolJKListen}, registers.TableHolding, 0x1290, 2)
	if err == nil || errors.Is(err, errNotHeard) || time.Since(started) > 2*time.Second {
		t.Errorf("error = %v after %s", err, time.Since(started))
	}
	if n := line.connections.Load(); n != 2 {
		t.Errorf("%d connections, want a second try", n)
	}
}

// TestListenerLeavesADeadConnection: a gateway that was restarted leaves a
// connection that is open and brings nothing.
func TestListenerLeavesADeadConnection(t *testing.T) {
	const protocol = driver.ProtocolRFNLink
	usual := linkProtocols[protocol]
	t.Cleanup(func() { linkProtocols[protocol] = usual })
	quick := usual
	quick.silence = 300 * time.Millisecond
	linkProtocols[protocol] = quick

	gateway, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	var connections atomic.Int32
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			conn, err := gateway.Accept()
			if err != nil {
				return
			}
			first := connections.Add(1) == 1
			go func() {
				defer conn.Close()
				for {
					if _, err := conn.Write(rfnValues); err != nil {
						return
					}
					if first {
						<-done
						return
					}
					time.Sleep(100 * time.Millisecond)
				}
			}()
		}
	}()
	cfg := config.DefaultSerial()
	cfg.Port = "tcp://" + gateway.Addr().String()
	cfg.NetworkProtocol = "rtu_over_tcp"
	cfg.Timeout = config.Duration{Duration: time.Second}

	b := NewBus()
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.closeLocked()
	s := &Service{bus: b}
	target := link{Serial: cfg, SlaveID: 1, Protocol: protocol}
	for read, want := range []int32{1, 2, 2} {
		if _, err := s.readRangeLocked(target, registers.TableHolding, 0, 3); err != nil {
			t.Errorf("read %d: %v", read+1, err)
		}
		if n := connections.Load(); n != want {
			t.Errorf("read %d: %d connections, want %d", read+1, n, want)
		}
		time.Sleep(600 * time.Millisecond)
	}
}
