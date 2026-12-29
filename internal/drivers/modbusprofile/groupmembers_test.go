// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"testing"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

func TestTheSeplosGroupNamesItsBatteries(t *testing.T) {
	t.Parallel()

	group, err := OpenDevice("seplos/bms_v3_system")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		values []registers.DecodedValue
		want   driver.GroupMembers
		ok     bool
	}{
		{name: "not read yet"},
		{name: "two", values: []registers.DecodedValue{{ID: "pack_count", Value: 2, Rendered: "2"}},
			want: driver.GroupMembers{Profile: "seplos/bms_v3", Count: 2, FirstSlave: 1}, ok: true},
		{name: "none", values: []registers.DecodedValue{{ID: "pack_count", Value: 0, Rendered: "0"}}},
		{name: "misread", values: []registers.DecodedValue{{ID: "pack_count", Value: 65535, Rendered: "65535"}}},
	} {
		got, ok := group.(driver.GroupReporter).GroupMembers(state.Snapshot{Telemetry: tc.values})
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: GroupMembers() = %+v, %t; want %+v, %t", tc.name, got, ok, tc.want, tc.ok)
		}
	}

	// The profile it names exists and reads a battery.
	member, err := OpenDevice("seplos/bms_v3")
	if err != nil || driver.KindOf(member) != driver.KindBattery {
		t.Fatalf("the profile of the batteries: kind %s, error %v", driver.KindOf(member), err)
	}
}

func TestCheckGroupMembers(t *testing.T) {
	t.Parallel()

	catalog := []registers.Register{{ID: "pack_count"}}
	good := GroupMembers{Profile: "seplos/bms_v3", Count: "pack_count"}
	if err := checkGroupMembers(&good, driver.KindBattery, catalog); err != nil {
		t.Fatal(err)
	}
	if checkGroupMembers(&good, driver.KindInverter, catalog) == nil {
		t.Error("an inverter's profile may name group members")
	}
	for _, bad := range []GroupMembers{{Profile: "bms_v3", Count: "pack_count"}, {Profile: "seplos/bms_v3", Count: "packs"}} {
		if checkGroupMembers(&bad, driver.KindBattery, catalog) == nil {
			t.Errorf("checkGroupMembers(%+v) accepted it", bad)
		}
	}
}

func TestSingleBattery(t *testing.T) {
	for name, want := range map[string]bool{"jk/pb": true, "jk/pb_listen": true, "seplos/bms_v3_system": false} {
		drv, err := OpenDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := drv.Info().SingleBattery; got != want {
			t.Errorf("%s: SingleBattery = %t", name, got)
		}
	}
	if _, err := Parse([]byte("schema: 2\nmanufacturer: A\nmodel: B\nkind: meter\nsingle_battery: true\npoints:\n  - {id: a, address: 1}\n")); err == nil {
		t.Error("a meter was accepted as a single battery")
	}
}
