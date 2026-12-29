// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package launcher

import (
	"net"
	"path/filepath"
	"testing"
)

func TestSetPortKeepsTheRestOfTheFile(t *testing.T) {
	for before, after := range map[string]string{
		"# mine\nhttp:\n  # why\n  listen: 127.0.0.1:8080 # local\nmode: full\n": "# mine\nhttp:\n  # why\n  listen: \"127.0.0.1:8085\" # local\nmode: full\n",
		"http:\r\n  listen: \"0.0.0.0:8080\"\r\nmode: full\r\n":                  "http:\r\n  listen: \"0.0.0.0:8085\"\r\nmode: full\r\n",
		"http: {listen: ':8080'}\n":                                              "http: {listen: \":8085\"}\n",
	} {
		data := t.TempDir()
		path := filepath.Join(data, ConfigName)
		write(t, path, before)
		if err := SetPort(data, 8085); err != nil || read(t, path) != after {
			t.Errorf("%q became %q, %v", before, read(t, path), err)
		}
		if _, port, err := Listen(data); err != nil || port != 8085 {
			t.Errorf("Listen = %d, %v", port, err)
		}
	}
}

func TestSetPortWithoutListenChangesNothing(t *testing.T) {
	data := t.TempDir()
	path := filepath.Join(data, ConfigName)
	write(t, path, "mode: full\n")
	if err := SetPort(data, 8085); err == nil || read(t, path) != "mode: full\n" {
		t.Errorf("SetPort: %v, file %q", err, read(t, path))
	}
}

func TestAForeignAddressIsNotATakenPort(t *testing.T) {
	if PortTaken("192.0.2.1", 8080) {
		t.Error("an address of another computer counts as a taken port")
	}
}

func TestFreePortSkipsOnesTaken(t *testing.T) {
	// A program on all addresses is found from the loopback one too.
	for _, address := range []string{"127.0.0.1:0", "0.0.0.0:0"} {
		listener, err := net.Listen("tcp4", address)
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		taken := listener.Addr().(*net.TCPAddr).Port
		if !PortTaken("127.0.0.1", taken) || !PortTaken("0.0.0.0", taken) {
			t.Errorf("port %d on %s is not seen as taken", taken, address)
		}
		if taken > 65000 {
			continue
		}
		free, err := FreePort("127.0.0.1", taken)
		if err != nil || free <= taken || PortTaken("127.0.0.1", free) {
			t.Errorf("FreePort(%d) = %d, %v", taken, free, err)
		}
	}
}
