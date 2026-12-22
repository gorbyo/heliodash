// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/auth"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/homeassistant"
)

func newIngressHandler(t *testing.T) http.Handler {
	t.Helper()
	store, err := auth.Open(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := (&Handler{store: &fakeStore{cfg: config.Default()}}).WithAuth(store).WithIngress(IngressProxy)
	return h.Routes()
}

func ingressRequest(routes http.Handler, method, url, from string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, url, strings.NewReader("{}"))
	req.RemoteAddr = from + ":40000"
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, req)
	return rec
}

func TestIngressAdminIsTheOwner(t *testing.T) {
	routes := newIngressHandler(t)
	admin := map[string]string{headerRemoteUserID: "u1", headerRemoteUserGroups: "system-users,system-admin"}

	expectStatus(t, ingressRequest(routes, http.MethodGet, "/api/v1/config", IngressProxy, admin), http.StatusOK)
	// The owner may do what a guest may not, such as list serial ports.
	expectStatus(t, ingressRequest(routes, http.MethodGet, "/api/v1/serial/ports", IngressProxy, admin), http.StatusOK)

	rec := ingressRequest(routes, http.MethodGet, "/api/v1/auth", IngressProxy, admin)
	var state map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if state["authenticated"] != true || state["role"] != string(auth.RoleOwner) || state["homeAssistant"] != true {
		t.Fatalf("auth state = %v", state)
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == sessionCookie {
			t.Fatal("an Ingress request got a session cookie")
		}
	}
}

func TestIngressUserIsAGuest(t *testing.T) {
	routes := newIngressHandler(t)
	for name, headers := range map[string]map[string]string{
		"user":      {headerRemoteUserID: "u2", headerRemoteUserGroups: "system-users"},
		"no groups": {headerRemoteUserID: "u3"},
		"no user":   {headerRemoteUserGroups: "system-admin"},
	} {
		expectStatus(t, ingressRequest(routes, http.MethodGet, "/api/v1/config", IngressProxy, headers), http.StatusOK)
		if rec := ingressRequest(routes, http.MethodGet, "/api/v1/serial/ports", IngressProxy, headers); rec.Code != http.StatusForbidden {
			t.Fatalf("%s: serial ports status %d, want 403", name, rec.Code)
		}
	}
}

func TestIngressHeadersFromElsewhereAreIgnored(t *testing.T) {
	routes := newIngressHandler(t)
	admin := map[string]string{headerRemoteUserID: "u1", headerRemoteUserGroups: "system-admin"}
	// Another add-on or a browser on the LAN sending the same headers.
	for _, from := range []string{"172.30.33.5", "192.168.1.10", "172.30.32.1"} {
		expectStatus(t, ingressRequest(routes, http.MethodGet, "/api/v1/config", from, admin), http.StatusUnauthorized)
	}
}

func TestIngressOffWithoutWithIngress(t *testing.T) {
	routes := newAuthHandler(t)
	admin := map[string]string{headerRemoteUserID: "u1", headerRemoteUserGroups: "system-admin"}
	expectStatus(t, ingressRequest(routes, http.MethodGet, "/api/v1/config", IngressProxy, admin), http.StatusUnauthorized)
}

func TestIngressSetupOnlyForAdmin(t *testing.T) {
	routes := newIngressHandler(t)
	admin := map[string]string{headerRemoteUserID: "u1", headerRemoteUserGroups: "system-admin"}
	user := map[string]string{headerRemoteUserID: "u2", headerRemoteUserGroups: "system-users"}

	// On port 8080, before a password is set, the panel refuses setup.
	lan := &authClient{t: t, routes: routes, addr: "192.168.1.10"}
	if body := lan.do(http.MethodGet, "/api/v1/auth", "").Body.String(); !strings.Contains(body, `"setupInHomeAssistant":true`) {
		t.Fatalf("lan auth state before setup: %s", body)
	}
	expectStatus(t, lan.do(http.MethodPost, "/api/v1/auth/setup", `{"password":"stolen password"}`), http.StatusForbidden)
	// A Home Assistant non-admin cannot set it either.
	expectStatus(t, ingressRequest(routes, http.MethodPost, "/api/v1/auth/setup", IngressProxy, user), http.StatusForbidden)

	// A Home Assistant admin sets the first password from Ingress, without a cookie.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", strings.NewReader(`{"password":"admin password"}`))
	req.RemoteAddr = IngressProxy + ":40000"
	for k, v := range admin {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, req)
	expectStatus(t, rec, http.StatusOK)
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == sessionCookie {
			t.Fatal("an Ingress setup got a session cookie")
		}
	}

	// Port 8080 now logs in with that password.
	if body := lan.do(http.MethodGet, "/api/v1/auth", "").Body.String(); !strings.Contains(body, `"passwordSet":true`) || strings.Contains(body, "setupInHomeAssistant") {
		t.Fatalf("lan auth state after setup: %s", body)
	}
	expectStatus(t, lan.do(http.MethodPost, "/api/v1/auth/login", `{"password":"admin password"}`), http.StatusOK)
	expectStatus(t, lan.do(http.MethodGet, "/api/v1/config", ""), http.StatusOK)
}

type fakeSyncer struct{ create bool }

func (f *fakeSyncer) State() homeassistant.DashboardState {
	return homeassistant.DashboardState{URLPath: homeassistant.DashboardPath}
}

func (f *fakeSyncer) Sync(_ context.Context, _, _ string, create bool) (homeassistant.SyncResult, error) {
	f.create = create
	return homeassistant.SyncResult{Status: "created", URLPath: homeassistant.DashboardPath}, nil
}

func TestHADashboardOnlyForTheOwner(t *testing.T) {
	store, err := auth.Open(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	syncer := &fakeSyncer{}
	routes := (&Handler{store: &fakeStore{cfg: config.Default()}}).WithAuth(store).WithIngress(IngressProxy).WithHomeAssistantDashboard(syncer).Routes()
	admin := map[string]string{headerRemoteUserID: "u1", headerRemoteUserGroups: "system-admin"}
	user := map[string]string{headerRemoteUserID: "u2", headerRemoteUserGroups: "system-users"}

	expectStatus(t, ingressRequest(routes, http.MethodGet, "/api/v1/homeassistant/dashboard", IngressProxy, user), http.StatusForbidden)
	expectStatus(t, ingressRequest(routes, http.MethodPost, "/api/v1/homeassistant/dashboard", IngressProxy, user), http.StatusForbidden)
	rec := ingressRequest(routes, http.MethodGet, "/api/v1/homeassistant/dashboard", IngressProxy, admin)
	expectStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"available":true`) {
		t.Fatalf("state: %s", rec.Body)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/homeassistant/dashboard", strings.NewReader(`{"yaml":"title: x","create":true}`))
	req.RemoteAddr = IngressProxy + ":1"
	for k, v := range admin {
		req.Header.Set(k, v)
	}
	rec = httptest.NewRecorder()
	routes.ServeHTTP(rec, req)
	expectStatus(t, rec, http.StatusOK)
	if !syncer.create {
		t.Fatal("create was not passed on")
	}
}
