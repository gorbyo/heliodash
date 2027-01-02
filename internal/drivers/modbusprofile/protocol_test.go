// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/driver"
)

func TestProtocolIsInherited(t *testing.T) {
	for name, want := range map[string]driver.Protocol{
		"jbd/bms": driver.ProtocolJBD, "jbd/bms_16s": driver.ProtocolJBD, "rfn/bms": driver.ProtocolModbus,
		"jk/pb": driver.ProtocolModbus, "jk/pb_listen": driver.ProtocolJKListen, "rfn/bms_pack": driver.ProtocolRFNLink, "rfn/bms_battery": driver.ProtocolRFN,
		"seplos/bms_v3": driver.ProtocolModbus, "seplos/bms_v3_listen": driver.ProtocolSeplosListen,
		"pace/bms": driver.ProtocolModbus, "pace/ascii": driver.ProtocolPACE, "pace/ascii_16s": driver.ProtocolPACE,
		"voltronic/pi30": driver.ProtocolPI30, "voltronic/pi30_king": driver.ProtocolPI30, "voltronic/pi30_max": driver.ProtocolPI30, "voltronic/pi30_vm": driver.ProtocolPI30,
	} {
		drv, err := OpenDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := driver.ProtocolOf(drv); got != want {
			t.Errorf("%s speaks %q, want %q", name, got, want)
		}
	}
}

func TestProtocolSurvivesMarshal(t *testing.T) {
	profile, err := Resolve("jbd/bms")
	if err != nil {
		t.Fatal(err)
	}
	text, _, err := Marshal(*profile)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse(text)
	if err != nil || again.Protocol != driver.ProtocolJBD {
		t.Fatalf("protocol %q, error %v", again.Protocol, err)
	}
}

func TestProtocolJBDOnlyReadsWhatItHas(t *testing.T) {
	const head = "schema: 2\nmanufacturer: A\nmodel: B\nprotocol: jbd\n"
	for name, tail := range map[string]string{
		"writable":     "points:\n  - {id: a, address: 0x0300, writable: true, min: 0, max: 1, step: 1}\n",
		"address":      "points:\n  - {id: a, address: 0x0100}\n",
		"input table":  "points:\n  - {id: a, address: 0x0300, table: input}\n",
		"write before": "write_prepare:\n  - {address: 0x0300, value: 1}\npoints:\n  - {id: a, address: 0x0300}\n",
	} {
		if _, err := Parse([]byte(head + tail)); err == nil || !strings.Contains(err.Error(), "protocol jbd") {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := Parse([]byte(head + "points:\n  - {id: a, address: 0x0300}\n")); err != nil {
		t.Error(err)
	}
	if _, err := Parse([]byte(strings.Replace(head, "jbd", "other", 1) + "points:\n  - {id: a, address: 0x0300}\n")); err == nil {
		t.Error("an unknown protocol was accepted")
	}
}
