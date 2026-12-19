package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/auth"
)

const (
	sessionCookie = "heliodash_session"
	// renewBefore is how close to its expiry a session is renewed, so a
	// panel in daily use stays logged in.
	renewBefore = auth.SessionLifetime / 2
)

// WithAuth puts the API behind the panel password. Without it the API is
// open, as in the handler tests.
func (h *Handler) WithAuth(store *auth.Store) *Handler {
	h.auth = store
	h.limiter = auth.NewLimiter()
	return h
}

func (h *Handler) authRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth", h.handleAuthState)
	mux.HandleFunc("POST /api/v1/auth/setup", h.handleAuthSetup)
	mux.HandleFunc("POST /api/v1/auth/login", h.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", h.handleLogout)
	mux.HandleFunc("POST /api/v1/auth/password", h.handleChangePassword)
}

// publicPath reports whether a request needs no login: the health check,
// the login endpoints and the panel's static files, which hold no data.
func publicPath(path string) bool {
	if path == "/healthz" || path == "/api/v1/auth" || strings.HasPrefix(path, "/api/v1/auth/") {
		return true
	}
	return path != "/api" && !strings.HasPrefix(path, "/api/")
}

// requireAuth answers 401 to an API request without a valid session, and
// renews a session past half its life.
func (h *Handler) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.auth == nil || publicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		now := time.Now()
		expires, ok := h.session(r, now)
		if !ok {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		if expires.Sub(now) < renewBefore {
			h.startSession(w, r, now)
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) session(r *http.Request, now time.Time) (time.Time, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return time.Time{}, false
	}
	return h.auth.CheckSession(cookie.Value, now)
}

func (h *Handler) startSession(w http.ResponseWriter, r *http.Request, now time.Time) {
	token, expires := h.auth.NewSession(now)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(expires.Sub(now).Seconds()),
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
}

func clearSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
}

// handleAuthState tells the panel whether to show the login form, the form
// that sets the first password, or nothing.
func (h *Handler) handleAuthState(w http.ResponseWriter, r *http.Request) {
	if h.auth == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "passwordSet": false, "authenticated": true})
		return
	}
	_, ok := h.session(r, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":       true,
		"passwordSet":   h.auth.HasPassword(),
		"authenticated": ok,
	})
}

func decodePassword(w http.ResponseWriter, r *http.Request, payload any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return false
	}
	return true
}

// handleAuthSetup sets the first password. Anyone who reaches the panel
// before it is set can set it, so HelioDash logs that it is waiting for one.
func (h *Handler) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if h.auth == nil {
		writeError(w, http.StatusNotFound, "login is turned off")
		return
	}
	var payload struct {
		Password string `json:"password"`
	}
	if !decodePassword(w, r, &payload) {
		return
	}
	if err := h.auth.SetFirstPassword(payload.Password); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, auth.ErrPasswordSet) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	h.startSession(w, r, time.Now())
	writeJSON(w, http.StatusOK, map[string]string{"status": "password set"})
}

// checkPassword answers the request itself and returns false unless
// password is right and the client is not locked out.
func (h *Handler) checkPassword(w http.ResponseWriter, r *http.Request, password string) bool {
	client := clientAddress(r)
	if wait := h.limiter.Wait(client, time.Now()); wait > 0 {
		seconds := int(wait.Round(time.Second).Seconds())
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":      "too many wrong passwords, try again later",
			"retryAfter": seconds,
		})
		return false
	}
	ok, err := h.auth.CheckPassword(password)
	if errors.Is(err, auth.ErrNoPassword) {
		writeError(w, http.StatusConflict, err.Error())
		return false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return false
	}
	if !ok {
		h.limiter.Fail(client, time.Now())
		// 403, not 401: the panel takes a 401 as an ended session.
		writeError(w, http.StatusForbidden, "wrong password")
		return false
	}
	h.limiter.Succeed(client)
	return true
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	if h.auth == nil {
		writeError(w, http.StatusNotFound, "login is turned off")
		return
	}
	var payload struct {
		Password string `json:"password"`
	}
	if !decodePassword(w, r, &payload) || !h.checkPassword(w, r, payload.Password) {
		return
	}
	h.startSession(w, r, time.Now())
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged in"})
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	clearSession(w, r)
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged out"})
}

// handleChangePassword sets a new password for a logged-in user who knows
// the current one. It ends every other session.
func (h *Handler) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	if h.auth == nil {
		writeError(w, http.StatusNotFound, "login is turned off")
		return
	}
	if _, ok := h.session(r, time.Now()); !ok {
		writeError(w, http.StatusUnauthorized, "login required")
		return
	}
	var payload struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decodePassword(w, r, &payload) {
		return
	}
	if err := auth.ValidatePassword(payload.New); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.checkPassword(w, r, payload.Current) {
		return
	}
	if err := h.auth.SetPassword(payload.New); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.startSession(w, r, time.Now())
	writeJSON(w, http.StatusOK, map[string]string{"status": "password changed"})
}

// clientAddress is the IP the request came from, for the login limiter.
func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
