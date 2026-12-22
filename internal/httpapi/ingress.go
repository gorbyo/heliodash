// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package httpapi

import (
	"net"
	"net/http"
	"strings"

	"github.com/gorbyo/heliodash/internal/auth"
)

// IngressProxy is the address the Home Assistant Supervisor's Ingress proxy
// connects from, on the add-ons' network.
const IngressProxy = "172.30.32.2"

// The Supervisor sets these on every Ingress request, replacing whatever the
// browser sent, after Home Assistant has logged the user in.
const (
	headerRemoteUserID     = "X-Remote-User-Id"
	headerRemoteUserGroups = "X-Remote-User-Groups"
	// adminGroup is Home Assistant's group of administrators; the owner is
	// in it too.
	adminGroup = "system-admin"
)

// WithIngress trusts Home Assistant's login on requests from the Ingress
// proxy at proxy: an administrator of Home Assistant gets the owner's role,
// any other user the guest's. Set it only in an add-on, where nothing else
// can connect from that address.
func (h *Handler) WithIngress(proxy string) *Handler {
	h.ingressProxy = net.ParseIP(proxy)
	return h
}

// ingressRole returns the role of a request that came through Ingress, and
// false for any other request.
func (h *Handler) ingressRole(r *http.Request) (auth.Role, bool) {
	if h.ingressProxy == nil {
		return "", false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "", false
	}
	if ip := net.ParseIP(host); ip == nil || !ip.Equal(h.ingressProxy) {
		return "", false
	}
	// The groups are left out by a Supervisor older than 2026.10.4 and when
	// Home Assistant could not be asked: such a user is a guest.
	if r.Header.Get(headerRemoteUserID) != "" {
		for _, group := range strings.Split(r.Header.Get(headerRemoteUserGroups), ",") {
			if strings.TrimSpace(group) == adminGroup {
				return auth.RoleOwner, true
			}
		}
	}
	return auth.RoleGuest, true
}
