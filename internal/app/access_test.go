// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"net"
	"strconv"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/httpapi"
)

func TestPanelAccess(t *testing.T) {
	const own = "192.168.1.20"
	for _, tc := range []struct {
		listen, running, kind, own string
		want                       httpapi.PanelAccess
	}{
		{"127.0.0.1:8080", "127.0.0.1:8080", installOther, own, httpapi.PanelAccess{Scope: "local", Port: 8080, URL: "http://localhost:8080"}},
		{"localhost:8080", "localhost:8080", installOther, own, httpapi.PanelAccess{Scope: "local", Port: 8080, URL: "http://localhost:8080"}},
		{"0.0.0.0:8081", "127.0.0.1:8080", installOther, own, httpapi.PanelAccess{Scope: "network", Port: 8081, URL: "http://192.168.1.20:8081", Restart: true}},
		{":8080", ":8080", installOther, "", httpapi.PanelAccess{Scope: "network", Port: 8080}},
		{"10.0.0.5:80", "10.0.0.5:80", installOther, own, httpapi.PanelAccess{Scope: "custom", Port: 80, URL: "http://10.0.0.5:80"}},
		{"nonsense", "", installOther, own, httpapi.PanelAccess{Scope: "network"}},
		{"0.0.0.0:8080", "0.0.0.0:8080", "container", own, httpapi.PanelAccess{Managed: "container", Scope: "custom", Port: 8080}},
	} {
		tc.want.Listen = tc.listen
		if got := panelAccess(tc.listen, tc.running, tc.kind, tc.own); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.listen, got, tc.want)
		}
	}
}

func TestSetPanelAccess(t *testing.T) {
	a := auditTestApp(t, t.TempDir())
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := taken.Addr().(*net.TCPAddr).Port
	before := a.GetConfig().HTTP.Listen
	a.listening = before

	for name, wanted := range map[string]struct {
		scope string
		port  int
	}{
		"no scope":     {"", 8080},
		"an own scope": {httpapi.AccessCustom, 8080},
		"port 0":       {httpapi.AccessLocal, 0},
		"port 65536":   {httpapi.AccessLocal, 65536},
		"a taken port": {httpapi.AccessLocal, port},
		"taken on one": {httpapi.AccessNetwork, port},
	} {
		if got, err := a.setPanelAccess(wanted.scope, wanted.port); err == nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := a.GetConfig().HTTP.Listen; got != before {
		t.Fatalf("a refused address was kept: %s", got)
	}

	// The panel's own port is taken by the panel itself.
	a.listening = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	got, err := a.setPanelAccess(httpapi.AccessNetwork, port)
	want := net.JoinHostPort("0.0.0.0", strconv.Itoa(port))
	if err != nil || got.Listen != want || !got.Restart {
		t.Fatalf("%+v, %v", got, err)
	}
	stored, err := config.Load(a.configPath)
	if err != nil || stored.HTTP.Listen != want || a.GetConfig().HTTP.Listen != want {
		t.Fatalf("saved %q, runs with %q, %v", stored.HTTP.Listen, a.GetConfig().HTTP.Listen, err)
	}
	if changes := changesOf(t, a); len(changes) != 1 || changes[0].Item != "http.listen" {
		t.Errorf("the audit log holds %+v", changes)
	}
}
