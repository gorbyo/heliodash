// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package stormcharge

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

// metered is a device without BMS communication whose battery's state of
// charge is measured by others.
type metered struct {
	*state.Store
	soc   float64
	known bool
}

func (m *metered) MeasuredSOC() (float64, bool) { return m.soc, m.known }

func meteredManager(t *testing.T, soc float64) (*Manager, *metered, func(time.Duration)) {
	t.Helper()
	source := &metered{Store: readyState(), soc: soc, known: true}
	source.UpsertTelemetry([]registers.DecodedValue{
		rawValue("bms_communication_enable", 0, "Disabled"),
		numericValue("battery_voltage", 53, "V"),
	})
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), &recordingWriter{}, source, spiDriver)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	return manager, source, func(d time.Duration) {
		now = now.Add(d)
		manager.evaluate()
	}
}

func TestMeasuredSOCEndsASessionWithoutBMSCommunication(t *testing.T) {
	manager, source, step := meteredManager(t, 80)
	if err := manager.Start(testSettings()); err != nil {
		t.Fatal(err)
	}
	if v := manager.Status(testSettings()).TargetVoltage; v != 0 {
		t.Errorf("the status shows a voltage goal of %v V", v)
	}
	source.soc = 96
	step(time.Second)
	source.soc = 90 // one wrong reading
	step(2 * time.Minute)
	source.soc = 95
	step(time.Second)
	source.known = false // a BMS stopped answering: the voltage decides
	step(2 * time.Minute)
	source.known = true
	step(time.Second)
	if !manager.IsActive() {
		t.Fatal("the session ended before the SOC stayed at the target")
	}
	step(socHold)
	if status := manager.Status(testSettings()); status.Active || status.Reason != "target_reached" {
		t.Fatalf("active %t, reason %q", status.Active, status.Reason)
	}
	if err := manager.Start(testSettings()); err == nil {
		t.Error("a session started with the battery at the target")
	}
}

func TestVoltageEndsASessionBeforeTheMeasuredSOC(t *testing.T) {
	manager, source, step := meteredManager(t, 80)
	if err := manager.Start(testSettings()); err != nil {
		t.Fatal(err)
	}
	source.UpsertTelemetry([]registers.DecodedValue{numericValue("battery_voltage", 56, "V")})
	step(time.Second)
	step(5 * time.Minute)
	if status := manager.Status(testSettings()); status.Active || status.Reason != "target_voltage_reached" {
		t.Fatalf("active %t, reason %q", status.Active, status.Reason)
	}
}

func TestFullChargeIsLeftToTheVoltage(t *testing.T) {
	manager, _, step := meteredManager(t, 100)
	full := testSettings()
	full.TargetSOC = 100
	if err := manager.Start(full); err != nil {
		t.Fatal(err)
	}
	step(time.Second)
	step(10 * time.Minute)
	if status := manager.Status(full); !status.Active || status.TargetVoltage != 56 {
		t.Fatalf("active %t, voltage goal %v", status.Active, status.TargetVoltage)
	}
}
