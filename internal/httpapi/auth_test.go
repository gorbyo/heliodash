// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/auth"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

type authClient struct {
	t       *testing.T
	routes  http.Handler
	addr    string
	cookies []*http.Cookie
}

func newAuthHandler(t *testing.T) http.Handler {
	t.Helper()
	store, err := auth.Open(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := (&Handler{store: &fakeStore{cfg: config.Default()}}).WithAuth(store).WithHistory(&fakeHistory{})
	return h.Routes()
}

func (c *authClient) do(method, url, body string) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	req.RemoteAddr = c.addr + ":40000"
	for _, cookie := range c.cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	c.routes.ServeHTTP(rec, req)
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == sessionCookie {
			c.cookies = nil
			if cookie.MaxAge >= 0 {
				c.cookies = []*http.Cookie{cookie}
			}
		}
	}
	return rec
}

func expectStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status %d, want %d: %s", rec.Code, want, rec.Body)
	}
}

func TestAuthFlow(t *testing.T) {
	routes := newAuthHandler(t)
	alice := &authClient{t: t, routes: routes, addr: "192.0.2.1"}

	expectStatus(t, alice.do("GET", "/healthz", ""), http.StatusOK)
	expectStatus(t, alice.do("GET", "/api/v1/config", ""), http.StatusUnauthorized)
	if body := alice.do("GET", "/api/v1/auth", "").Body.String(); !strings.Contains(body, `"passwordSet":false`) {
		t.Fatalf("auth state before setup: %s", body)
	}
	expectStatus(t, alice.do("POST", "/api/v1/auth/login", `{"password":"anything"}`), http.StatusConflict)

	// The first password logs the browser in.
	expectStatus(t, alice.do("POST", "/api/v1/auth/setup", `{"password":"short"}`), http.StatusBadRequest)
	expectStatus(t, alice.do("POST", "/api/v1/auth/setup", `{"password":"correct horse"}`), http.StatusOK)
	expectStatus(t, alice.do("GET", "/api/v1/config", ""), http.StatusOK)
	if body := alice.do("GET", "/api/v1/auth", "").Body.String(); !strings.Contains(body, `"authenticated":true`) {
		t.Fatalf("auth state after setup: %s", body)
	}

	// Nobody can set it again.
	mallory := &authClient{t: t, routes: routes, addr: "192.0.2.66"}
	expectStatus(t, mallory.do("POST", "/api/v1/auth/setup", `{"password":"mallory's pass"}`), http.StatusConflict)
	expectStatus(t, mallory.do("GET", "/api/v1/status", ""), http.StatusUnauthorized)
	mallory.cookies = []*http.Cookie{{Name: sessionCookie, Value: "4102444800.forged"}}
	expectStatus(t, mallory.do("GET", "/api/v1/config", ""), http.StatusUnauthorized)

	// Logout ends the session in this browser.
	expectStatus(t, alice.do("POST", "/api/v1/auth/logout", ""), http.StatusOK)
	expectStatus(t, alice.do("GET", "/api/v1/config", ""), http.StatusUnauthorized)

	bob := &authClient{t: t, routes: routes, addr: "192.0.2.2"}
	expectStatus(t, bob.do("POST", "/api/v1/auth/login", `{"password":"correct horse"}`), http.StatusOK)
	expectStatus(t, bob.do("GET", "/api/v1/config", ""), http.StatusOK)

	// A password change needs the current one and ends other sessions.
	expectStatus(t, alice.do("POST", "/api/v1/auth/login", `{"password":"correct horse"}`), http.StatusOK)
	expectStatus(t, alice.do("POST", "/api/v1/auth/password", `{"current":"wrong","new":"new password"}`), http.StatusForbidden)
	expectStatus(t, alice.do("POST", "/api/v1/auth/password", `{"current":"correct horse","new":"new password"}`), http.StatusOK)
	expectStatus(t, alice.do("GET", "/api/v1/config", ""), http.StatusOK)
	expectStatus(t, bob.do("GET", "/api/v1/config", ""), http.StatusUnauthorized)
	expectStatus(t, mallory.do("POST", "/api/v1/auth/password", `{"current":"new password","new":"mallory's pass"}`), http.StatusUnauthorized)
}

func TestLoginLockout(t *testing.T) {
	routes := newAuthHandler(t)
	owner := &authClient{t: t, routes: routes, addr: "192.0.2.1"}
	expectStatus(t, owner.do("POST", "/api/v1/auth/setup", `{"password":"correct horse"}`), http.StatusOK)

	guesser := &authClient{t: t, routes: routes, addr: "192.0.2.66"}
	for range 5 {
		expectStatus(t, guesser.do("POST", "/api/v1/auth/login", `{"password":"guess guess"}`), http.StatusForbidden)
	}
	rec := guesser.do("POST", "/api/v1/auth/login", `{"password":"correct horse"}`)
	expectStatus(t, rec, http.StatusTooManyRequests)
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	// Another address is not locked out.
	expectStatus(t, (&authClient{t: t, routes: routes, addr: "192.0.2.3"}).do("POST", "/api/v1/auth/login", `{"password":"correct horse"}`), http.StatusOK)
}

func TestPublicPath(t *testing.T) {
	for path, want := range map[string]bool{
		"/":                     true,
		"/app.js":               true,
		"/locales/uk.js":        true,
		"/healthz":              true,
		"/api/v1/auth":          true,
		"/api/v1/auth/login":    true,
		"/api/v1/authx":         false,
		"/api":                  false,
		"/api/v1/status":        false,
		"/api/v1/config":        false,
		"/api/v1/registers/x/w": false,
	} {
		if got := publicPath(path); got != want {
			t.Errorf("publicPath(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestGuestOnlyLooks(t *testing.T) {
	routes := newAuthHandler(t)
	owner := &authClient{t: t, routes: routes, addr: "192.0.2.1"}
	expectStatus(t, owner.do("POST", "/api/v1/auth/setup", `{"password":"owner password"}`), http.StatusOK)
	expectStatus(t, owner.do("POST", "/api/v1/auth/guest", `{"password":"owner password"}`), http.StatusBadRequest)
	expectStatus(t, owner.do("POST", "/api/v1/auth/guest", `{"password":"guest password"}`), http.StatusOK)
	if body := owner.do("GET", "/api/v1/auth", "").Body.String(); !strings.Contains(body, `"role":"owner"`) || !strings.Contains(body, `"guestPasswordSet":true`) {
		t.Fatalf("owner's auth state: %s", body)
	}

	guest := &authClient{t: t, routes: routes, addr: "192.0.2.2"}
	if body := guest.do("POST", "/api/v1/auth/login", `{"password":"guest password"}`).Body.String(); !strings.Contains(body, `"role":"guest"`) {
		t.Fatalf("guest login: %s", body)
	}
	body := guest.do("GET", "/api/v1/auth", "").Body.String()
	if !strings.Contains(body, `"role":"guest"`) || strings.Contains(body, "guestPasswordSet") {
		t.Fatalf("guest's auth state: %s", body)
	}
	// A guest sees that a fault stopped a charge, not its code.
	if body := owner.do("GET", "/api/v1/events", "").Body.String(); !strings.Contains(body, "fault_code_1_19") || !strings.Contains(body, "Broken one") {
		t.Fatalf("owner's events: %s", body)
	}
	if body := guest.do("GET", "/api/v1/events", "").Body.String(); !strings.Contains(body, `"result":"fault"`) || strings.Contains(body, "fault_code_1_19") || strings.Contains(body, "Broken one") {
		t.Fatalf("guest's events: %s", body)
	}
	rec := guest.do("GET", "/api/v1/config", "")
	expectStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Fatalf("a guest sees the addresses: %s", rec.Body)
	}
	for _, req := range [][2]string{
		{"PUT", "/api/v1/config"},
		{"POST", "/api/v1/registers/x/write"},
		{"POST", "/api/v1/storm-charge/start"},
		{"PUT", "/api/v1/storm-charge/settings"},
		{"GET", "/api/v1/serial/ports"},
		{"GET", "/api/v1/inverter/clock"},
		{"POST", "/api/v1/inverter/clock/sync"},
		{"PUT", "/api/v1/outages/expected"},
		{"GET", "/api/v1/notifications"},
		{"GET", "/api/v1/changes"},
		{"GET", "/api/v1/diagnostics"},
		{"GET", "/api/v1/backup"},
		{"GET", "/api/v1/backup/restore"},
		{"POST", "/api/v1/backup/restore"},
		{"POST", "/api/v1/backup/check"},
		{"GET", "/api/v1/registers"},
		{"POST", "/api/v1/connection/test"},
		{"GET", "/api/v1/access"},
		{"PUT", "/api/v1/access"},
		{"GET", "/api/v1/profiles/own"},
		{"GET", "/api/v1/profiles/text"},
		{"POST", "/api/v1/profiles/check"},
		{"POST", "/api/v1/profiles/apply"},
		{"POST", "/api/v1/notifications/test"},
		{"POST", "/api/v1/notifications/telegram/chats"},
		{"POST", "/api/v1/auth/guest"},
		{"POST", "/api/v1/auth/password"},
	} {
		expectStatus(t, guest.do(req[0], req[1], `{}`), http.StatusForbidden)
	}

	// Removing the guest password ends the guest's session.
	expectStatus(t, owner.do("POST", "/api/v1/auth/guest", `{"password":""}`), http.StatusOK)
	expectStatus(t, guest.do("GET", "/api/v1/config", ""), http.StatusUnauthorized)
	expectStatus(t, owner.do("GET", "/api/v1/config", ""), http.StatusOK)
}

func TestGuestStatusHidesAddresses(t *testing.T) {
	failing := state.ServiceStatus{Name: "modbus", LastError: "dial tcp 10.45.6.12:8001: connection refused"}
	device := deviceStatus{ID: "srne_main", Name: "SRNE", Bus: "main", Port: "tcp://10.45.6.12:8001", TopicPrefix: "heliodash/srne_main", Service: &failing}
	response := map[string]any{
		"runtime":   map[string]any{"configPath": "/data/config.yaml", "uptime": "1h"},
		"service":   map[string]state.ServiceStatus{"modbus": failing},
		"devices":   []deviceStatus{device},
		"device":    device,
		"telemetry": []registers.DecodedValue{{ID: "battery_soc", Canonical: "battery_soc"}, {ID: "fault_code"}},
	}
	guestStatus(response)
	body, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"10.45.6.12", "config.yaml", "heliodash/srne_main", "fault_code"} {
		if strings.Contains(string(body), secret) {
			t.Errorf("a guest's status holds %q: %s", secret, body)
		}
	}
	if !strings.Contains(string(body), "battery_soc") || !strings.Contains(string(body), `"uptime":"1h"`) {
		t.Errorf("a guest's status lost what it may see: %s", body)
	}
	// The device itself is left as it was.
	if device.Port == "" || failing.LastError == "" {
		t.Error("guestStatus changed the values it was given")
	}
}
