// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/httpapi"
)

const testProfile = `schema: 2
manufacturer: Acme
model: Inverter
kind: inverter
points:
  - {id: battery_voltage, name: Battery Voltage, address: 0x101, scale: 0.1, unit: V}
  - {id: current_limit, name: Current Limit, address: 0xE001, unit: A, writable: true, min: 1, max: 10, step: 1}
`

func profileTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	before := modbusprofile.Dir()
	t.Cleanup(func() { modbusprofile.SetDir(before) })
	modbusprofile.SetDir(filepath.Join(dir, "profiles"))
	return auditTestApp(t, dir)
}

func TestApplyProfileReachesItsDevices(t *testing.T) {
	a := profileTestApp(t)
	change := httpapi.ProfileChange{Action: httpapi.ProfileSave, Name: "srne/asp", Text: testProfile}

	report, err := a.CheckProfile(change)
	if err != nil {
		t.Fatal(err)
	}
	if !report.ReplacesBuiltIn || report.Points != 2 || len(report.Writable) != 1 || report.Writable[0].Change != modbusprofile.PointNew ||
		len(report.Devices) != 1 || report.Devices[0] != "Inverter" {
		t.Fatalf("report %+v", report)
	}
	if len(a.OwnProfiles()) != 0 {
		t.Fatal("the check saved the profile")
	}
	if _, err := a.ApplyProfile(change); !errors.Is(err, errProfileBuiltIn) {
		t.Fatalf("a built-in profile was replaced unasked: %v", err)
	}
	change.ReplaceBuiltIn = true
	if _, err := a.ApplyProfile(change); err != nil {
		t.Fatal(err)
	}
	if got := len(a.DeviceDriver("inverter").Catalog()); got != 2 {
		t.Fatalf("the device has %d points", got)
	}
	if list := a.OwnProfiles(); len(list) != 1 || !list[0].Saved || !list[0].BuiltIn || len(list[0].Devices) != 1 {
		t.Fatalf("own profiles %+v", list)
	}
	// Saved again as it is, it is no change.
	if report, err := a.ApplyProfile(change); err != nil || !report.Unchanged {
		t.Fatalf("the same text: %+v, %v", report, err)
	}
	// Without its own profile the device goes back to the built-in one.
	if _, err := a.ApplyProfile(httpapi.ProfileChange{Action: httpapi.ProfileRemove, Name: "srne/asp"}); err != nil {
		t.Fatal(err)
	}
	if got := len(a.DeviceDriver("inverter").Catalog()); got < 50 {
		t.Fatalf("the built-in profile has %d points", got)
	}

	changes := changesOf(t, a)
	if len(changes) != 2 {
		t.Fatalf("audit log %+v", changes)
	}
	if c := changes[0]; c.Item != "profiles[srne/asp]" || c.Origin != "panel" || c.Old != "built-in" || !strings.HasPrefix(c.New, "own ") {
		t.Errorf("the save %+v", c)
	}
	if c := changes[1]; c.Old != changes[0].New || c.New != "built-in" {
		t.Errorf("the removal %+v", c)
	}
}

func TestRemoveProfileForever(t *testing.T) {
	a := profileTestApp(t)
	run := func(change httpapi.ProfileChange) {
		t.Helper()
		change.Name = "acme/inverter"
		if _, err := a.ApplyProfile(change); err != nil {
			t.Fatal(err)
		}
	}
	run(httpapi.ProfileChange{Action: httpapi.ProfileSave, Text: testProfile})
	run(httpapi.ProfileChange{Action: httpapi.ProfileRemove, Forever: true})
	if list := a.OwnProfiles(); len(list) != 0 {
		t.Fatalf("left after the removal for good: %+v", list)
	}
	// One removed before, whose version was kept.
	run(httpapi.ProfileChange{Action: httpapi.ProfileSave, Text: testProfile})
	run(httpapi.ProfileChange{Action: httpapi.ProfileRemove})
	if len(a.OwnProfiles()) != 1 {
		t.Fatal("no version was kept")
	}
	run(httpapi.ProfileChange{Action: httpapi.ProfileRemove, Forever: true})
	if list := a.OwnProfiles(); len(list) != 0 {
		t.Fatalf("the kept version is left: %+v", list)
	}
	changes := changesOf(t, a)
	if len(changes) != 5 || changes[1].New != profileDeleted || changes[3].New != "" || changes[4].New != profileDeleted || changes[4].Old != changes[0].New {
		t.Errorf("audit log %+v", changes)
	}
}

func TestApplyProfileRefusals(t *testing.T) {
	a := profileTestApp(t)
	save := func(name, text string) error {
		_, err := a.ApplyProfile(httpapi.ProfileChange{Action: httpapi.ProfileSave, Name: name, Text: text})
		return err
	}
	if err := save("acme/base", testProfile); err != nil {
		t.Fatal(err)
	}
	if err := save("acme/inverter", "schema: 2\nextends: base\n"); err != nil {
		t.Fatal(err)
	}
	cfg := a.GetConfig()
	cfg.Devices = append([]config.DeviceConfig(nil), cfg.Devices...)
	cfg.Devices[0].Profile = "acme/inverter"
	if err := a.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}

	// The base cannot go while a device needs it, nor lose what it needs.
	if _, err := a.ApplyProfile(httpapi.ProfileChange{Action: httpapi.ProfileRemove, Name: "acme/base"}); err == nil {
		t.Error("the base of a device's profile was removed")
	}
	if err := save("acme/base", "schema: 2\npoints: nonsense\n"); err == nil {
		t.Error("a profile with an error was saved")
	}
	if got := len(a.DeviceDriver("inverter").Catalog()); got != 2 {
		t.Errorf("the device has %d points", got)
	}
	// A change of the base reaches the device.
	if err := save("acme/base", strings.Replace(testProfile, "0xE001", "0xE002", 1)); err != nil {
		t.Fatal(err)
	}
	if got := a.DeviceDriver("inverter").Catalog()[1].Address; got != 0xE002 {
		t.Errorf("the device writes to 0x%04X", got)
	}
	previous, err := a.PreviousProfileText("acme/base")
	if err != nil {
		t.Fatal(err)
	}
	if err := save("acme/base", string(previous)); err != nil {
		t.Fatal(err)
	}
	if got := a.DeviceDriver("inverter").Catalog()[1].Address; got != 0xE001 {
		t.Errorf("after the restore the device writes to 0x%04X", got)
	}

	a.mu.Lock()
	a.cfg.Mode = config.ModeInformation
	a.mu.Unlock()
	if err := save("acme/other", testProfile); !errors.Is(err, ErrInformationMode) {
		t.Errorf("a profile saved in the information mode: %v", err)
	}
}
