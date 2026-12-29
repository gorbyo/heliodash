// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/auth"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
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
	mux.HandleFunc("POST /api/v1/auth/guest", h.handleGuestPassword)
}

// guestPaths are the API requests a guest may make: reading what the
// installation does, never a setting or a device.
var guestPaths = map[string]bool{
	"/api/v1/status":         true,
	"/api/v1/config":         true,
	"/api/v1/profiles":       true,
	"/api/v1/history":        true,
	"/api/v1/history/energy": true,
	"/api/v1/events":         true,
	"/api/v1/tariff/cost":    true,
	"/api/v1/outages":        true,
	"/api/v1/storm-charge":   true,
}

// guestAllowed reports whether a guest may make the request.
func guestAllowed(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && guestPaths[r.URL.Path]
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
		expires, role, ok := h.session(r, now)
		if !ok {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		if role == auth.RoleGuest && !guestAllowed(r) {
			writeError(w, http.StatusForbidden, "a guest can only look")
			return
		}
		if expires.Sub(now) < renewBefore {
			h.startSession(w, r, role, now)
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) session(r *http.Request, now time.Time) (time.Time, auth.Role, bool) {
	if role, ok := h.ingressRole(r); ok {
		// Home Assistant keeps this login: it never needs renewing.
		return now.Add(auth.SessionLifetime), role, true
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return time.Time{}, "", false
	}
	return h.auth.CheckSession(cookie.Value, now)
}

// isGuest reports whether the request comes from a guest's login.
func (h *Handler) isGuest(r *http.Request) bool {
	if h.auth == nil {
		return false
	}
	_, role, ok := h.session(r, time.Now())
	return ok && role == auth.RoleGuest
}

// guestError stands for an error's text, which may hold an address, for a
// guest.
const guestError = "not available"

// ownerSession answers the request itself and returns false unless it
// comes from the owner.
func (h *Handler) ownerSession(w http.ResponseWriter, r *http.Request) bool {
	_, role, ok := h.session(r, time.Now())
	switch {
	case !ok:
		writeError(w, http.StatusUnauthorized, "login required")
	case role != auth.RoleOwner:
		writeError(w, http.StatusForbidden, "a guest can only look")
	default:
		return true
	}
	return false
}

func (h *Handler) startSession(w http.ResponseWriter, r *http.Request, role auth.Role, now time.Time) {
	token, expires := h.auth.NewSessionFor(role, now)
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
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "passwordSet": false, "authenticated": true, "role": auth.RoleOwner})
		return
	}
	_, role, ok := h.session(r, time.Now())
	state := map[string]any{
		"enabled":       true,
		"passwordSet":   h.auth.HasPassword(),
		"authenticated": ok,
	}
	_, ingress := h.ingressRole(r)
	if ingress {
		// The login is Home Assistant's: the panel offers no log out.
		state["homeAssistant"] = true
	} else if h.ingressProxy != nil && !h.auth.HasPassword() {
		// On port 8080 of an add-on, only an administrator in Home
		// Assistant's sidebar may set the first password.
		state["setupInHomeAssistant"] = true
	}
	if ok {
		state["role"] = role
		if role == auth.RoleOwner {
			state["guestPasswordSet"] = h.auth.HasGuestPassword()
		}
	}
	writeJSON(w, http.StatusOK, state)
}

func decodePassword(w http.ResponseWriter, r *http.Request, payload any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return false
	}
	return true
}

// handleAuthSetup sets the first password. Outside an add-on, anyone who
// reaches the panel before it is set can set it, so HelioDash logs that it is
// waiting for one. In an add-on, only an administrator through Home
// Assistant's Ingress may set it, so port 8080 cannot be claimed on the LAN.
func (h *Handler) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if h.auth == nil {
		writeError(w, http.StatusNotFound, "login is turned off")
		return
	}
	role, ingress := h.ingressRole(r)
	if h.ingressProxy != nil && (!ingress || role != auth.RoleOwner) {
		writeError(w, http.StatusForbidden, "set the panel password from Home Assistant's sidebar as an administrator")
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
	if !ingress {
		h.startSession(w, r, auth.RoleOwner, time.Now())
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "password set"})
}

// checkPassword answers the request itself and returns false unless
// password is the owner's and the client is not locked out.
func (h *Handler) checkPassword(w http.ResponseWriter, r *http.Request, password string) bool {
	return h.checkLogin(w, r, password, false) == auth.RoleOwner
}

// checkLogin answers the request itself and returns "" unless password is
// the owner's, or the guest's when guest is true, and the client is not
// locked out.
func (h *Handler) checkLogin(w http.ResponseWriter, r *http.Request, password string, guest bool) auth.Role {
	client := clientAddress(r)
	if wait := h.limiter.Wait(client, time.Now()); wait > 0 {
		seconds := int(wait.Round(time.Second).Seconds())
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":      "too many wrong passwords, try again later",
			"retryAfter": seconds,
		})
		return ""
	}
	role, ok, err := auth.RoleOwner, false, error(nil)
	if guest {
		role, ok, err = h.auth.CheckLogin(password)
	} else {
		ok, err = h.auth.CheckPassword(password)
	}
	if errors.Is(err, auth.ErrNoPassword) {
		writeError(w, http.StatusConflict, err.Error())
		return ""
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return ""
	}
	if !ok {
		h.limiter.Fail(client, time.Now())
		// 403, not 401: the panel takes a 401 as an ended session.
		writeError(w, http.StatusForbidden, "wrong password")
		return ""
	}
	h.limiter.Succeed(client)
	return role
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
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
	role := h.checkLogin(w, r, payload.Password, true)
	if role == "" {
		return
	}
	h.startSession(w, r, role, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"status": "logged in", "role": role})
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
	if !h.ownerSession(w, r) {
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
	h.startSession(w, r, auth.RoleOwner, time.Now())
	writeJSON(w, http.StatusOK, map[string]string{"status": "password changed"})
}

// handleGuestPassword sets the guest password, or removes it when it is
// empty, for the owner. Either ends every guest session.
func (h *Handler) handleGuestPassword(w http.ResponseWriter, r *http.Request) {
	if h.auth == nil {
		writeError(w, http.StatusNotFound, "login is turned off")
		return
	}
	if !h.ownerSession(w, r) {
		return
	}
	var payload struct {
		Password string `json:"password"`
	}
	if !decodePassword(w, r, &payload) {
		return
	}
	if err := h.auth.SetGuestPassword(payload.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status := "guest password set"
	if payload.Password == "" {
		status = "guest password removed"
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}

// clientAddress is the IP the request came from, for the login limiter.
func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// guestStatus leaves out of a status response what a guest is not to see:
// where the devices are reached (ports, protocols, MQTT topics), the
// configuration's path, the errors' texts, which may hold addresses, and
// the raw registers, keeping the canonical metrics.
func guestStatus(response map[string]any) {
	if runtime, ok := response["runtime"].(map[string]any); ok {
		delete(runtime, "configPath")
	}
	if services, ok := response["service"].(map[string]state.ServiceStatus); ok {
		clean := make(map[string]state.ServiceStatus, len(services))
		for name, service := range services {
			clean[name] = guestService(service)
		}
		response["service"] = clean
	}
	if devices, ok := response["devices"].([]deviceStatus); ok {
		clean := make([]deviceStatus, len(devices))
		for i, device := range devices {
			clean[i] = guestDevice(device)
		}
		response["devices"] = clean
	}
	if device, ok := response["device"].(deviceStatus); ok {
		response["device"] = guestDevice(device)
	}
	if telemetry, ok := response["telemetry"].([]registers.DecodedValue); ok {
		response["telemetry"] = slices.DeleteFunc(slices.Clone(telemetry), func(v registers.DecodedValue) bool {
			return v.Canonical == ""
		})
	}
}

func guestService(service state.ServiceStatus) state.ServiceStatus {
	if service.LastError != "" {
		service.LastError = guestError
	}
	return service
}

func guestDevice(device deviceStatus) deviceStatus {
	device.Bus, device.Port, device.NetworkProtocol, device.TopicPrefix, device.SlaveID = "", "", "", "", 0
	device.GroupMembers, device.Balance = nil, nil
	if device.Service != nil {
		service := guestService(*device.Service)
		device.Service = &service
	}
	return device
}
