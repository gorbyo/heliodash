// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/httpapi"
	"github.com/gorbyo/heliodash/internal/modbus"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestReadRegistersInInformationMode(t *testing.T) {
	a := auditTestApp(t, t.TempDir())
	a.mu.Lock()
	a.cfg.Mode = config.ModeInformation
	a.mu.Unlock()
	reading, err := a.ReadRegisters("inverter", registers.TableHolding, 0xE004, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(reading.Words) != 3 || reading.Words[1] != 150 {
		t.Fatalf("words %v", reading.Words)
	}
	for _, p := range reading.Points {
		if p.ID == "charge_overvoltage" {
			if p.Address != 0xE005 || p.Rendered != "60.0" || p.Unit != "V" {
				t.Errorf("point %+v", p)
			}
			return
		}
	}
	t.Errorf("the overvoltage limit is not named in %+v", reading.Points)
}

func TestKnownPoints(t *testing.T) {
	catalog := []registers.Register{
		{ID: "long", Address: 0x10, Count: 2, Type: registers.TypeUint32, WordOrder: registers.WordOrderHighLow},
		{ID: "action", Address: 0x11, Count: 1, WriteOnly: true},
		{ID: "input", Address: 0x10, Count: 1, Table: registers.TableInput},
		{ID: "computed", Address: 0x10, Count: 1, Synthetic: true},
	}
	points := knownPoints(catalog, registers.TableHolding, 0x10, []uint16{1, 2}, time.Now())
	if len(points) != 2 || points[0].Rendered != "65538" || points[1].ID != "action" || points[1].Rendered != "" {
		t.Errorf("both registers: %+v", points)
	}
	points = knownPoints(catalog, registers.TableHolding, 0x10, []uint16{1}, time.Now())
	if len(points) != 1 || points[0].ID != "long" || points[0].Count != 2 || points[0].Rendered != "" {
		t.Errorf("half of a value: %+v", points)
	}
}

// failingReader answers every read with one failure.
type failingReader struct{ failure modbus.ReadFailure }

func (r failingReader) ReadRegisters(string, registers.Table, uint16, uint16) (httpapi.RegisterReading, error) {
	return httpapi.RegisterReading{}, &modbus.ReadError{Failure: r.failure, Err: http.ErrServerClosed}
}

func TestRegisterReaderAPI(t *testing.T) {
	get := func(reader httpapi.RegisterReader, query string) (int, map[string]any) {
		h := httpapi.NewHandler(buildinfo.Info{}, httpapi.StatusSnapshot{}, nil, nil, nil, nil, nil, fstest.MapFS{}).WithRegisterReader(reader).Routes()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/registers?"+query, nil))
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v in %q", query, err, rec.Body)
		}
		return rec.Code, body
	}
	a := auditTestApp(t, t.TempDir())
	if code, body := get(a, "device=inverter&address=0xE005&count=1"); code != http.StatusOK || body["words"].([]any)[0] != 150.0 {
		t.Errorf("a read: %d %v", code, body)
	}
	for _, query := range []string{
		"device=inverter&count=1", "device=inverter&address=70000&count=1", "device=inverter&address=1&count=0",
		"device=inverter&address=1&count=65", "device=inverter&address=0xFFFF&count=2", "device=inverter&address=1&count=1&table=coil",
		"device=other&address=1&count=1",
	} {
		if code, body := get(a, query); code != http.StatusBadRequest || body["error"] == "" {
			t.Errorf("%s: %d %v", query, code, body)
		}
	}
	for _, failure := range []modbus.ReadFailure{modbus.NotConnected, modbus.NoAnswer, modbus.NoRegister, modbus.NoTable, modbus.Refused} {
		code, body := get(failingReader{failure}, "device=x&address=1&count=1")
		if code < 400 || body["error"] == "" || body["detail"] == "" {
			t.Errorf("%s: %d %v", failure, code, body)
		}
	}
	for count, advice := range map[string]bool{"1": false, "2": true} {
		_, body := get(failingReader{modbus.NoRegister}, "device=x&address=1&count="+count)
		if text, _ := body["error"].(string); strings.Contains(text, "fewer") != advice {
			t.Errorf("%s registers: %q", count, text)
		}
	}
}
