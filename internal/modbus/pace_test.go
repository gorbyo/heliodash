// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/pace"
	"github.com/gorbyo/heliodash/internal/registers"
)

// fakePACE is PACE BMSes behind a TCP gateway. voltages has the voltage in mV
// of each battery by the route it answers over.
type fakePACE struct {
	voltages map[pace.Route]int
	status   byte
	echo     bool
	// instead is sent in place of every answer.
	instead string

	mu       sync.Mutex
	requests []string
}

func (f *fakePACE) start(t *testing.T) config.SerialConfig {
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

func (f *fakePACE) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func (f *fakePACE) serve(conn net.Conn) {
	defer conn.Close()
	lines := bufio.NewReader(conn)
	for {
		request, err := lines.ReadString('\r')
		if err != nil {
			return
		}
		f.mu.Lock()
		f.requests = append(f.requests, request)
		f.mu.Unlock()
		answer := f.answer(request)
		if f.echo {
			answer = request + answer
		}
		half := len(answer) / 2
		_, _ = conn.Write([]byte(answer[:half]))
		time.Sleep(30 * time.Millisecond)
		_, _ = conn.Write([]byte(answer[half:]))
	}
}

// answer returns the answer to request, none for a battery that is not there.
func (f *fakePACE) answer(request string) string {
	for route, voltage := range f.voltages {
		for _, command := range []pace.Command{pace.CommandAnalog, pace.CommandState} {
			if request != string(pace.Request(command, route)) {
				continue
			}
			if f.instead != "" {
				return f.instead
			}
			if f.status != 0 {
				return paceFrame(route.Address, f.status, "")
			}
			info := fmt.Sprintf("00%02X", route.Battery)
			if command == pace.CommandAnalog {
				// 2 cells, 6 probes, charging at 25 A, 87 of 100 Ah.
				info += "020CF80CFA" + "060BAA0BAC0BA60BA70BA90BB2" + fmt.Sprintf("%04X%04X%04X", 2500, voltage, 8700) + fmt.Sprintf("03%04X%04X%04X", 10000, 42, 10000)
			} else {
				info += "020000" + "06000000000000" + "000000" + "0000" + "06" + "00" + "10" + "0000" + "0080"
			}
			return paceFrame(route.Address, 0, info)
		}
	}
	return ""
}

// paceFrame builds an answer from the frame format of PACE's documents.
func paceFrame(address, status byte, info string) string {
	n := len(info)
	digits := n>>8 + n>>4&15 + n&15
	body := fmt.Sprintf("25%02X46%02X%X%03X%s", address, status, -digits&15, n, info)
	sum := 0
	for _, c := range body {
		sum += int(c)
	}
	return fmt.Sprintf("~%s%04X\r", body, -sum&0xFFFF)
}

func probePACE(t *testing.T, cfg config.SerialConfig, battery uint8) ProbeResult {
	t.Helper()
	drv, err := modbusprofile.OpenDevice("pace/ascii")
	if err != nil {
		t.Fatal(err)
	}
	b := NewBus()
	defer b.Close()
	result, err := b.Probe(t.Context(), cfg, battery, drv, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// readProfile reads every point of pace/ascii as the polls do.
func readProfile(t *testing.T, cfg config.SerialConfig, battery uint8) map[string]string {
	t.Helper()
	drv, err := modbusprofile.OpenDevice("pace/ascii")
	if err != nil {
		t.Fatal(err)
	}
	b := NewBus()
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.closeLocked()
	s := &Service{bus: b}
	target := link{Serial: cfg, SlaveID: battery, Protocol: driver.ProtocolOf(drv)}
	got := map[string]string{}
	for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
		for _, read := range driver.ReadPlan(drv, group) {
			words, err := s.readRangeLocked(target, read.Table, read.Start, read.Count)
			if err != nil {
				t.Fatal(err)
			}
			for _, reg := range read.Registers {
				at := reg.Address - read.Start
				value, err := reg.Decode(words[at:at+reg.Count], time.Now())
				if err != nil {
					t.Fatal(err)
				}
				got[reg.ID] = value.Rendered
			}
		}
	}
	return got
}

func TestPACEReadsProfile(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		route   pace.Route
		battery uint8
		echo    bool
	}{
		"RS485":                   {pace.Route{Address: 3, Battery: 3}, 3, false},
		"RS485 with echo":         {pace.Route{Address: 3, Battery: 3}, 3, true},
		"RS232 through a master":  {pace.Route{Address: 1, Battery: 3}, 3, false},
		"alone":                   {pace.Route{Address: 0, Battery: 0}, 1, false},
		"alone, asked as the 1st": {pace.Route{Address: 0, Battery: 1}, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fake := &fakePACE{voltages: map[pace.Route]int{test.route: 53120}, echo: test.echo}
			got := readProfile(t, fake.start(t), test.battery)
			for id, want := range map[string]string{
				"battery_voltage": "53.12", "battery_current": "-25.00", "battery_soc": "87", "battery_cycles": "42",
				"battery_temperature": "25.8", "cell_voltage_min": "3.320", "bms_faults": "Cell fault", "bms_warnings": "SOC low",
				"bms_status": "Charge MOSFET on, Discharge MOSFET on",
			} {
				if got[id] != want {
					t.Errorf("%s = %q, want %q", id, got[id], want)
				}
			}
		})
	}
}

// TestPACEBatteriesShareALine: each device reads its own battery, and once
// its route is known the others are not tried again.
func TestPACEBatteriesShareALine(t *testing.T) {
	t.Parallel()
	fake := &fakePACE{voltages: map[pace.Route]int{{Address: 1, Battery: 1}: 53100, {Address: 1, Battery: 2}: 53200}}
	b := NewBus()
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.closeLocked()
	s := &Service{bus: b}
	cfg := fake.start(t)
	for round := range 2 {
		for battery, want := range map[uint8]uint16{1: 53100, 2: 53200} {
			words, err := s.readRangeLocked(link{Serial: cfg, SlaveID: battery, Protocol: driver.ProtocolPACE}, "", pace.RegisterVoltage, 1)
			if err != nil || words[0] != want {
				t.Errorf("round %d, battery %d: %v, error %v, want %d", round, battery, words, err, want)
			}
		}
	}
	if direct := string(pace.Request(pace.CommandAnalog, pace.Route{Address: 2, Battery: 2})); strings.Count(strings.Join(fake.sent(), ""), direct) != 1 {
		t.Errorf("sent %q", fake.sent())
	}
}

func TestPACEFailures(t *testing.T) {
	t.Parallel()
	route := pace.Route{Address: 2, Battery: 2}
	for name, test := range map[string]struct {
		fake *fakePACE
		want ReadFailure
		text string
	}{
		"silent":        {&fakePACE{}, NoAnswer, "timeout"},
		"other version": {&fakePACE{voltages: map[pace.Route]int{route: 1}, instead: "~200246000000FDB0\r"}, NoAnswer, "~200246"},
		"refused":       {&fakePACE{voltages: map[pace.Route]int{route: 1}, status: 4}, Refused, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			result := probePACE(t, test.fake.start(t), 2)
			if result.Read != 0 || len(result.Failures) == 0 {
				t.Fatalf("got %+v", result)
			}
			if got := result.Failures[0]; got.Failure != test.want || !strings.Contains(fmt.Sprint(got), test.text) {
				t.Errorf("failure %v, want %v with %q", got, test.want, test.text)
			}
		})
	}
}

func TestPACEWritesNothing(t *testing.T) {
	t.Parallel()
	fake := &fakePACE{}
	conn, err := openProtocol(fake.start(t), 1, driver.ProtocolPACE)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.handler.Close()
	if _, err := conn.client.WriteSingleRegister(pace.RegisterVoltage, 1); err == nil || readFailure(err) != NoTable {
		t.Errorf("write: error = %v", err)
	}
	if _, err := conn.client.WriteMultipleRegisters(pace.RegisterVoltage, 1, []byte{0, 1}); err == nil {
		t.Error("a block write was taken")
	}
	if sent := fake.sent(); len(sent) > 0 {
		t.Errorf("a refused write sent %q", sent)
	}
}

func TestPACENeedsRawLine(t *testing.T) {
	cfg := config.DefaultSerial()
	cfg.Port, cfg.NetworkProtocol = "tcp://127.0.0.1:1", "modbus_tcp"
	if _, err := openProtocol(cfg, 1, driver.ProtocolPACE); err == nil || !strings.Contains(err.Error(), "rtu_over_tcp") {
		t.Errorf("error = %v", err)
	}
}
