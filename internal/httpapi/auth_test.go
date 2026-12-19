package httpapi

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/auth"
	"github.com/gorbyo/heliodash/internal/config"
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
	h := (&Handler{store: &fakeStore{cfg: config.Default()}}).WithAuth(store)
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
