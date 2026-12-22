// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbus

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/state"
)

// lossyServer is a Modbus TCP device that holds registers and, for the
// first write to an address in drop, sends no answer: taking the write when
// take says so, or losing it whole.
type lossyServer struct {
	mu   sync.Mutex
	regs map[uint16]uint16
	drop map[uint16]bool
	take bool
	// always loses every write to drop, not only the first.
	always bool
	writes map[uint16]int
	// linked maps a register to those that take its value on a write.
	linked map[uint16][]uint16
}

func (d *lossyServer) serve(t *testing.T) string {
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
			go d.handle(conn)
		}
	}()
	return "tcp://" + listener.Addr().String()
}

func (d *lossyServer) handle(conn net.Conn) {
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
		answer, ok := d.apply(pdu)
		if !ok {
			continue
		}
		binary.BigEndian.PutUint16(header[4:6], uint16(len(answer)+1))
		_, _ = conn.Write(append(header, answer...))
	}
}

func (d *lossyServer) apply(pdu []byte) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	address := binary.BigEndian.Uint16(pdu[1:3])
	switch pdu[0] {
	case 3:
		count := binary.BigEndian.Uint16(pdu[3:5])
		answer := []byte{3, byte(count * 2)}
		for i := range count {
			answer = binary.BigEndian.AppendUint16(answer, d.regs[address+i])
		}
		return answer, true
	case 6, 16:
		d.writes[address]++
		lost := d.drop[address] && (d.always || d.writes[address] == 1)
		if !lost || d.take {
			if pdu[0] == 6 {
				d.regs[address] = binary.BigEndian.Uint16(pdu[3:5])
				for _, other := range d.linked[address] {
					d.regs[other] = d.regs[address]
				}
			} else {
				count := binary.BigEndian.Uint16(pdu[3:5])
				for i := range count {
					d.regs[address+i] = binary.BigEndian.Uint16(pdu[6+2*i:])
				}
			}
		}
		if lost {
			return nil, false
		}
		if pdu[0] == 6 {
			return pdu, true
		}
		return pdu[:5], true
	}
	return nil, false
}

type retryProvider struct {
	cfg config.Config
	drv driver.Driver
}

func (p retryProvider) GetConfig() config.Config          { return p.cfg }
func (p retryProvider) DeviceDriver(string) driver.Driver { return p.drv }

func retryService(t *testing.T, port string) *Service {
	t.Helper()
	drv, err := modbusprofile.OpenDevice("srne/asp")
	if err != nil {
		t.Fatal(err)
	}
	serial := config.DefaultSerial()
	serial.Port = port
	serial.NetworkProtocol = "modbus_tcp"
	serial.Timeout = config.Duration{Duration: 300 * time.Millisecond}
	cfg := config.Config{
		Buses:   []config.BusConfig{{ID: "b", SerialConfig: serial}},
		Devices: []config.DeviceConfig{{ID: "d", Bus: "b", SlaveID: 1, Profile: "srne/asp"}},
	}
	return NewService("d", retryProvider{cfg: cfg, drv: drv}, NewBus(), state.New())
}

// TestWriteRetriesALostWrite follows a gateway that loses a write whole, as
// a Solarman logger now and then does: the write is sent once more and
// confirmed, for one register and for a block.
func TestWriteRetriesALostWrite(t *testing.T) {
	t.Parallel()
	const current, slot = 0xE205, 0xE026
	device := &lossyServer{
		regs:   map[uint16]uint16{current: 1000},
		drop:   map[uint16]bool{current: true, slot: true},
		writes: map[uint16]int{},
	}
	service := retryService(t, device.serve(t))

	if err := service.WriteRegister("mains_charge_current_limit", 80.0); err != nil {
		t.Fatalf("WriteRegister: %v", err)
	}
	if err := service.WriteHoldingWords(slot, []uint16{1, 0x173B}); err != nil {
		t.Fatalf("WriteHoldingWords: %v", err)
	}
	device.mu.Lock()
	defer device.mu.Unlock()
	if device.regs[current] != 800 || device.writes[current] != 2 {
		t.Errorf("current register %d after %d writes, want 800 after 2", device.regs[current], device.writes[current])
	}
	if device.regs[slot] != 1 || device.regs[slot+1] != 0x173B || device.writes[slot] != 2 {
		t.Errorf("schedule [%d %d] after %d writes, want [1 5947] after 2", device.regs[slot], device.regs[slot+1], device.writes[slot])
	}
}

// TestWriteNotResentWhenTaken follows a gateway that takes a write and loses
// only its answer: the readback shows the value, so nothing is sent again.
func TestWriteNotResentWhenTaken(t *testing.T) {
	t.Parallel()
	const current, slot = 0xE205, 0xE026
	device := &lossyServer{
		regs:   map[uint16]uint16{current: 1000},
		drop:   map[uint16]bool{current: true, slot: true},
		take:   true,
		writes: map[uint16]int{},
	}
	service := retryService(t, device.serve(t))

	if err := service.WriteRegister("mains_charge_current_limit", 80.0); err != nil {
		t.Fatalf("WriteRegister: %v", err)
	}
	if err := service.WriteHoldingWords(slot, []uint16{1, 0x173B}); err != nil {
		t.Fatalf("WriteHoldingWords: %v", err)
	}
	device.mu.Lock()
	defer device.mu.Unlock()
	if device.writes[current] != 1 || device.writes[slot] != 1 {
		t.Errorf("writes: current %d, schedule %d; want 1 each", device.writes[current], device.writes[slot])
	}
}

// TestWriteFailsAfterTwoLosses gives up after the second send, for one
// register and for a block.
func TestWriteFailsAfterTwoLosses(t *testing.T) {
	t.Parallel()
	const current, slot = 0xE205, 0xE026
	device := &lossyServer{
		regs:   map[uint16]uint16{current: 1000},
		drop:   map[uint16]bool{current: true, slot: true},
		always: true,
		writes: map[uint16]int{},
	}
	service := retryService(t, device.serve(t))

	for name, err := range map[string]error{
		"WriteRegister":     service.WriteRegister("mains_charge_current_limit", 80.0),
		"WriteHoldingWords": service.WriteHoldingWords(slot, []uint16{1}),
	} {
		if err == nil || !strings.Contains(err.Error(), "sent twice") {
			t.Errorf("%s error = %v, want one that says it was sent twice", name, err)
		}
	}
	device.mu.Lock()
	defer device.mu.Unlock()
	if device.writes[current] != 2 || device.writes[slot] != 2 {
		t.Errorf("writes: current %d, schedule %d; want 2 each", device.writes[current], device.writes[slot])
	}
}

// TestWriteReadsAlsoChangedPoints follows the ASP firmware, which copies a new
// boost voltage to float and equalizing: both are in the state right after
// the write, without a poll.
func TestWriteReadsAlsoChangedPoints(t *testing.T) {
	t.Parallel()
	const equalizing, boost, float = 0xE007, 0xE008, 0xE009
	device := &lossyServer{
		regs:   map[uint16]uint16{0xE005: 143, equalizing: 136, boost: 136, float: 136, 0xE00A: 135},
		writes: map[uint16]int{},
		linked: map[uint16][]uint16{boost: {equalizing, float}},
	}
	service := retryService(t, device.serve(t))

	if err := service.WriteRegister("boost_charge_voltage", 54.8); err != nil {
		t.Fatalf("WriteRegister: %v", err)
	}
	for _, id := range []string{"boost_charge_voltage", "float_charge_voltage", "equalizing_charge_voltage"} {
		if raw, ok := rawFromSnapshot(service.state.Snapshot(), id); !ok || raw != 137 {
			t.Errorf("%s raw = %d (known %t), want 137", id, raw, ok)
		}
	}
}
