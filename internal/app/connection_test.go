// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/httpapi"
)

// deviceServer answers every Modbus TCP request with answer, or with silence
// when it, or what it returns, is nil.
func deviceServer(t *testing.T, answer func(request []byte) []byte) string {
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
				for {
					request := make([]byte, 12)
					if _, err := io.ReadFull(conn, request); err != nil {
						return
					}
					if answer == nil {
						continue
					}
					pdu := answer(request[7:])
					if pdu == nil {
						continue
					}
					header := append([]byte(nil), request[:7]...)
					header[4], header[5] = 0, byte(len(pdu)+1)
					if _, err := conn.Write(append(header, pdu...)); err != nil {
						return
					}
				}
			}()
		}
	}()
	return "tcp://" + listener.Addr().String()
}

func connectionTest(t *testing.T, port string, device string) httpapi.ConnectionTest {
	t.Helper()
	text := fmt.Sprintf(`{"bus":{"id":"new","port":%q,"networkProtocol":"modbus_tcp","baudRate":9600,"dataBits":8,"stopBits":1,"parity":"N","timeout":"100ms"}%s}`, port, device)
	var test httpapi.ConnectionTest
	if err := json.Unmarshal([]byte(text), &test); err != nil {
		t.Fatal(err)
	}
	return test
}

const aspDevice = `,"device":{"slaveId":1,"profile":"srne/asp"}`

func TestConnectionResults(t *testing.T) {
	a := &App{}
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refusing := "tcp://" + closed.Addr().String()
	closed.Close()

	for _, tc := range []struct{ name, port, device, want string }{
		{"a bus", deviceServer(t, nil), "", httpapi.ConnectionOK},
		{"no gateway", refusing, aspDevice, httpapi.ConnectionFailed},
		{"a silent device", deviceServer(t, nil), aspDevice, httpapi.ConnectionSilent},
		{"another model", deviceServer(t, func(request []byte) []byte { return []byte{request[0] | 0x80, 2} }), aspDevice, httpapi.ConnectionMismatch},
		// As an SRNE inverter does: silent to what it does not have.
		{"another model that is silent", deviceServer(t, func(request []byte) []byte {
			if request[0] != 3 || request[1] != 0x01 {
				return nil
			}
			return append([]byte{3, 2 * request[4]}, make([]byte, 2*request[4])...)
		}), `,"device":{"slaveId":1,"profile":"eastron/sdm120"}`, httpapi.ConnectionMismatch},
		{"a device", serveRegisters(t), aspDevice, httpapi.ConnectionOK},
	} {
		report, err := a.TestConnection(t.Context(), connectionTest(t, tc.port, tc.device))
		if err != nil || report.Result != tc.want || report.Text == "" || report.Hint == "" {
			t.Errorf("%s: %+v, %v", tc.name, report, err)
		}
		if read := tc.name == "a device"; read != (len(report.Values) > 0) {
			t.Errorf("%s: values %+v", tc.name, report.Values)
		}
	}

	// Another model may also have some of the registers and be silent to the
	// others: the owner is told to check the model before the cable.
	partly := deviceServer(t, func(request []byte) []byte {
		if address := int(request[1])<<8 | int(request[2]); request[0] != 3 || address >= 0x0200 {
			return nil
		}
		return append([]byte{3, 2 * request[4]}, make([]byte, 2*int(request[4]))...)
	})
	if report, err := a.TestConnection(t.Context(), connectionTest(t, partly, aspDevice)); err != nil ||
		report.Result != httpapi.ConnectionPartial || !strings.HasPrefix(report.Hint, "Check that the right model is chosen") {
		t.Errorf("a model that fits partly: %+v, %v", report, err)
	}

	for name, test := range map[string]httpapi.ConnectionTest{
		"no port":         connectionTest(t, "", ""),
		"slave 0":         connectionTest(t, refusing, `,"device":{"slaveId":0,"profile":"srne/asp"}`),
		"no such profile": connectionTest(t, refusing, `,"device":{"slaveId":1,"profile":"acme/none"}`),
	} {
		if report, err := a.TestConnection(t.Context(), test); err == nil {
			t.Errorf("%s: %+v", name, report)
		}
	}
}

func TestConnectionOfARunningBus(t *testing.T) {
	a := auditTestApp(t, t.TempDir())
	if _, err := a.ReadRegisters("inverter", "holding", 0xE005, 1); err != nil {
		t.Fatal(err)
	}
	// The device takes one connection at a time, which the bus holds now.
	test := connectionTest(t, a.GetConfig().Buses[0].Port, aspDevice)
	test.Bus.Timeout = config.Duration{Duration: time.Second}
	report, err := a.TestConnection(t.Context(), test)
	if err != nil || report.Result != httpapi.ConnectionOK {
		t.Fatalf("%+v, %v", report, err)
	}
	// The bus goes on with its own connection.
	if _, err := a.ReadRegisters("inverter", "holding", 0xE005, 1); err != nil {
		t.Fatal(err)
	}
}

func TestConnectionTestStops(t *testing.T) {
	a := &App{}
	test := connectionTest(t, deviceServer(t, nil), aspDevice)
	test.Bus.Timeout = config.Duration{Duration: time.Second}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if report, err := a.TestConnection(ctx, test); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%+v, %v", report, err)
	}
	// The request on its way is waited for, and nothing follows it.
	if took := time.Since(start); took > 1900*time.Millisecond {
		t.Errorf("stopped after %s", took)
	}
	// The next test does not wait for the rest of a stopped one.
	if report, err := a.TestConnection(t.Context(), connectionTest(t, serveRegisters(t), aspDevice)); err != nil || report.Result != httpapi.ConnectionOK {
		t.Errorf("%+v, %v", report, err)
	}
}

func TestEndpoint(t *testing.T) {
	dir := t.TempDir()
	port, link := filepath.Join(dir, "ttyUSB0"), filepath.Join(dir, "by-id")
	if err := errors.Join(os.WriteFile(port, nil, 0o600), os.Symlink(port, link)); err != nil {
		t.Fatal(err)
	}
	same := func(a, b config.SerialConfig) bool { return endpoint(a) == endpoint(b) }
	if !same(config.SerialConfig{Port: port}, config.SerialConfig{Port: link}) {
		t.Error("two names of a serial port differ")
	}
	if !same(config.SerialConfig{Port: "tcp://Logger.local", NetworkProtocol: "solarman_v5"}, config.SerialConfig{Port: "tcp://logger.local:8899"}) {
		t.Error("the default port of a logger differs")
	}
	if !same(config.SerialConfig{Port: "hci0", NetworkProtocol: "bluez_ble", BLEAddress: "aa:bb:cc:dd:ee:ff"},
		config.SerialConfig{Port: "esphome://proxy:6053", NetworkProtocol: "esphome_ble", BLEAddress: "AA:BB:CC:DD:EE:FF"}) {
		t.Error("a Bluetooth device differs by the way to it")
	}
	if same(config.SerialConfig{Port: "tcp://a:1"}, config.SerialConfig{Port: "tcp://a:2"}) {
		t.Error("two ports are one")
	}
}
