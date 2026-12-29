// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/httpapi"
)

// PanelAccess says where the panel can be opened from.
func (a *App) PanelAccess() httpapi.PanelAccess {
	a.mu.RLock()
	listen, running := a.cfg.HTTP.Listen, a.listening
	a.mu.RUnlock()
	return panelAccess(listen, running, installKind(), networkAddress())
}

// SetPanelAccess saves where the panel listens from the next start on. An
// address that could not be opened then is refused now, as it would leave
// the owner without the panel.
func (a *App) SetPanelAccess(scope string, port int) (httpapi.PanelAccess, error) {
	if kind := installKind(); kind != installOther {
		return httpapi.PanelAccess{}, errors.New("The address of the panel is set outside HelioDash here.")
	}
	return a.setPanelAccess(scope, port)
}

func (a *App) setPanelAccess(scope string, port int) (httpapi.PanelAccess, error) {
	host := ""
	switch scope {
	case httpapi.AccessLocal:
		host = "127.0.0.1"
	case httpapi.AccessNetwork:
		host = "0.0.0.0"
	default:
		return httpapi.PanelAccess{}, errors.New("Choose where the panel can be opened from.")
	}
	if port < 1 || port > 65535 {
		return httpapi.PanelAccess{}, errors.New("The port must be from 1 to 65535.")
	}
	a.mu.RLock()
	running := a.listening
	a.mu.RUnlock()
	// The port in use now is held by this very panel.
	if _, inUse := splitListen(running); inUse != port {
		if err := checkPort(host, port); err != nil {
			return httpapi.PanelAccess{}, err
		}
	}
	listen := net.JoinHostPort(host, strconv.Itoa(port))
	if err := a.changeConfig(originPanel, func(cfg *config.Config) { cfg.HTTP.Listen = listen }); err != nil {
		return httpapi.PanelAccess{}, err
	}
	return panelAccess(listen, running, installOther, networkAddress()), nil
}

// panelAccess describes the saved address listen while the panel listens on
// running; own is this computer's address in the network, if known.
func panelAccess(listen, running, kind, own string) httpapi.PanelAccess {
	host, port := splitListen(listen)
	access := httpapi.PanelAccess{Scope: httpapi.AccessCustom, Port: port, Listen: listen, Restart: running != "" && listen != running}
	if kind != installOther {
		access.Managed = kind
		return access
	}
	ip := net.ParseIP(host)
	switch {
	case host == "localhost" || ip != nil && ip.IsLoopback():
		access.Scope, host = httpapi.AccessLocal, "localhost"
	case host == "" || ip != nil && ip.IsUnspecified():
		access.Scope, host = httpapi.AccessNetwork, own
	}
	if host != "" && port != 0 {
		access.URL = "http://" + net.JoinHostPort(host, strconv.Itoa(port))
	}
	return access
}

// splitListen returns the host and port of a listen address, port 0 when it
// has no proper one.
func splitListen(listen string) (string, int) {
	host, service, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return "", 0
	}
	port, err := strconv.Atoi(service)
	if err != nil {
		return host, 0
	}
	return host, port
}

// checkPort reports whether the panel could listen there. The loopback
// address is tried as well: some systems let a program take the port of all
// addresses although another holds it on one.
func checkPort(host string, port int) error {
	for _, try := range []string{"127.0.0.1", host} {
		listener, err := net.Listen("tcp", net.JoinHostPort(try, strconv.Itoa(port)))
		if err != nil {
			return fmt.Errorf("Port %d is taken by another program or not allowed. Choose another one.", port)
		}
		listener.Close()
	}
	return nil
}

// networkAddress is the address this computer has in the home network, or
// empty. Choosing the way to an address of the documentation range tells it;
// a UDP connection sends nothing.
func networkAddress() string {
	conn, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer conn.Close()
	if own, ok := conn.LocalAddr().(*net.UDPAddr); ok && own.IP.IsPrivate() {
		return own.IP.String()
	}
	return ""
}
