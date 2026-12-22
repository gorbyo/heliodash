// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

// Package homeassistant talks to Home Assistant's WebSocket API, as an add-on
// does through the Supervisor's proxy, to keep a dashboard of HelioDash's
// entities.
package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// SupervisorURL is Home Assistant's WebSocket API inside an add-on that has
// homeassistant_api in its config.
const SupervisorURL = "ws://supervisor/core/websocket"

// Client opens a connection for each call: dashboards change rarely.
type Client struct {
	url   string
	token string
}

// New returns a client of the WebSocket API at url, logging in with token.
func New(url, token string) *Client {
	return &Client{url: url, token: token}
}

// ErrNotFound answers a dashboard Home Assistant does not have.
var ErrNotFound = errors.New("not found")

// Entity is an entry of Home Assistant's entity registry.
type Entity struct {
	EntityID string `json:"entity_id"`
	UniqueID string `json:"unique_id"`
	Platform string `json:"platform"`
}

// Dashboard is a dashboard of Home Assistant's own (storage mode).
type Dashboard struct {
	ID            string `json:"id,omitempty"`
	URLPath       string `json:"url_path"`
	Title         string `json:"title"`
	Icon          string `json:"icon,omitempty"`
	ShowInSidebar bool   `json:"show_in_sidebar"`
	RequireAdmin  bool   `json:"require_admin"`
}

// Session is one logged-in connection.
type Session struct {
	conn *websocket.Conn
	next int
}

// Open connects and logs in.
func (c *Client) Open(ctx context.Context) (*Session, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, resp, err := dialer.DialContext(ctx, c.url, http.Header{})
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("home assistant api: %s: %w", resp.Status, err)
		}
		return nil, fmt.Errorf("home assistant api: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetReadDeadline(deadline)
		_ = conn.SetWriteDeadline(deadline)
	}
	s := &Session{conn: conn, next: 1}
	var hello struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	if err := conn.ReadJSON(&hello); err != nil {
		conn.Close()
		return nil, fmt.Errorf("home assistant api: %w", err)
	}
	if hello.Type == "auth_required" {
		if err := conn.WriteJSON(map[string]string{"type": "auth", "access_token": c.token}); err != nil {
			conn.Close()
			return nil, fmt.Errorf("home assistant api: %w", err)
		}
		if err := conn.ReadJSON(&hello); err != nil {
			conn.Close()
			return nil, fmt.Errorf("home assistant api: %w", err)
		}
	}
	if hello.Type != "auth_ok" {
		conn.Close()
		return nil, fmt.Errorf("home assistant api: login refused: %s %s", hello.Type, hello.Message)
	}
	return s, nil
}

// Close ends the connection.
func (s *Session) Close() error { return s.conn.Close() }

// call sends a command and decodes its result into out.
func (s *Session) call(command map[string]any, out any) error {
	id := s.next
	s.next++
	command["id"] = id
	if err := s.conn.WriteJSON(command); err != nil {
		return err
	}
	for {
		var answer struct {
			ID      int             `json:"id"`
			Type    string          `json:"type"`
			Success bool            `json:"success"`
			Result  json.RawMessage `json:"result"`
			Error   *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := s.conn.ReadJSON(&answer); err != nil {
			return err
		}
		if answer.ID != id || answer.Type != "result" {
			continue
		}
		if !answer.Success {
			if answer.Error != nil {
				if answer.Error.Code == "config_not_found" || answer.Error.Code == "not_found" {
					return fmt.Errorf("%s: %w", command["type"], ErrNotFound)
				}
				return fmt.Errorf("%s: %s: %s", command["type"], answer.Error.Code, answer.Error.Message)
			}
			return fmt.Errorf("%s failed", command["type"])
		}
		if out == nil || len(answer.Result) == 0 || string(answer.Result) == "null" {
			return nil
		}
		return json.Unmarshal(answer.Result, out)
	}
}

// MQTTEntities returns the entity IDs of the MQTT entities by unique ID.
func (s *Session) MQTTEntities() (map[string]string, error) {
	var entries []Entity
	if err := s.call(map[string]any{"type": "config/entity_registry/list"}, &entries); err != nil {
		return nil, err
	}
	ids := make(map[string]string)
	for _, entry := range entries {
		if entry.Platform == "mqtt" && entry.UniqueID != "" {
			ids[entry.UniqueID] = entry.EntityID
		}
	}
	return ids, nil
}

// Dashboards lists the dashboards made in Home Assistant's interface.
func (s *Session) Dashboards() ([]Dashboard, error) {
	var list []Dashboard
	err := s.call(map[string]any{"type": "lovelace/dashboards/list"}, &list)
	return list, err
}

// CreateDashboard adds a dashboard to Home Assistant's sidebar.
func (s *Session) CreateDashboard(d Dashboard) error {
	return s.call(map[string]any{
		"type":            "lovelace/dashboards/create",
		"url_path":        d.URLPath,
		"title":           d.Title,
		"icon":            d.Icon,
		"show_in_sidebar": d.ShowInSidebar,
		"require_admin":   d.RequireAdmin,
		"mode":            "storage",
	}, nil)
}

// DashboardConfig returns a dashboard's cards.
func (s *Session) DashboardConfig(urlPath string) (map[string]any, error) {
	var config map[string]any
	err := s.call(map[string]any{"type": "lovelace/config", "url_path": urlPath, "force": true}, &config)
	return config, err
}

// SaveDashboardConfig replaces a dashboard's cards.
func (s *Session) SaveDashboardConfig(urlPath string, config map[string]any) error {
	return s.call(map[string]any{"type": "lovelace/config/save", "url_path": urlPath, "config": config}, nil)
}

// HasDashboard reports whether Home Assistant has a dashboard at urlPath.
func (s *Session) HasDashboard(urlPath string) (bool, error) {
	list, err := s.Dashboards()
	if err != nil {
		return false, err
	}
	for _, d := range list {
		if strings.EqualFold(d.URLPath, urlPath) {
			return true, nil
		}
	}
	return false, nil
}
