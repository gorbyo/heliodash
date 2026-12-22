// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package homeassistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// DashboardPath is the address of the dashboard HelioDash keeps, under Home
// Assistant's own; Home Assistant wants a hyphen in it.
const DashboardPath = "helio-dash"

// uidPrefix marks an entity by its MQTT unique ID in the dashboard the panel
// sends, such as uid:inverter_battery_soc.
const uidPrefix = "uid:"

// SyncResult tells what a sync did.
type SyncResult struct {
	// Status is created, updated, unchanged, off (HelioDash keeps no
	// dashboard) or removed (it was deleted in Home Assistant).
	Status  string `json:"status"`
	URLPath string `json:"urlPath"`
	// Missing counts the entities Home Assistant does not have, left out.
	Missing int `json:"missing"`
	// MissingIDs names them by unique ID, each once.
	MissingIDs []string `json:"missingIds,omitempty"`
}

// DashboardState tells whether HelioDash keeps a dashboard.
type DashboardState struct {
	Managed bool   `json:"managed"`
	URLPath string `json:"urlPath"`
}

// Manager keeps HelioDash's dashboard in Home Assistant.
type Manager struct {
	client    *Client
	statePath string

	mu sync.Mutex
}

type savedState struct {
	Managed bool   `json:"managed"`
	Hash    string `json:"hash,omitempty"`
}

// NewManager returns a manager that remembers its dashboard in statePath.
func NewManager(client *Client, statePath string) *Manager {
	return &Manager{client: client, statePath: statePath}
}

// StatePathFor returns the state file of a configuration file.
func StatePathFor(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "homeassistant.json")
}

func (m *Manager) load() savedState {
	var state savedState
	if data, err := os.ReadFile(m.statePath); err == nil {
		_ = json.Unmarshal(data, &state)
	}
	return state
}

func (m *Manager) save(state savedState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tmp := m.statePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.statePath)
}

// State tells whether HelioDash keeps a dashboard.
func (m *Manager) State() DashboardState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return DashboardState{Managed: m.load().Managed, URLPath: DashboardPath}
}

// Sync puts the dashboard in dashboardYAML into Home Assistant, with the
// entity IDs Home Assistant gave the unique IDs in it. Create makes the
// dashboard when HelioDash keeps none; without it a sync only updates the
// one HelioDash keeps, and only when it changed.
func (m *Manager) Sync(ctx context.Context, title, dashboardYAML string, create bool) (SyncResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	result := SyncResult{URLPath: DashboardPath}
	state := m.load()
	if !create && !state.Managed {
		result.Status = "off"
		return result, nil
	}

	var config map[string]any
	if err := yaml.Unmarshal([]byte(dashboardYAML), &config); err != nil {
		return result, fmt.Errorf("dashboard yaml: %w", err)
	}
	if len(config) == 0 {
		return result, errors.New("dashboard yaml is empty")
	}

	session, err := m.client.Open(ctx)
	if err != nil {
		return result, err
	}
	defer session.Close()

	ids, err := session.MQTTEntities()
	if err != nil {
		return result, err
	}
	resolved, missing := Resolve(config, ids)
	result.Missing = missing
	result.MissingIDs = MissingIDs(config, ids)
	data, err := json.Marshal(resolved)
	if err != nil {
		return result, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])

	exists, err := session.HasDashboard(DashboardPath)
	if err != nil {
		return result, err
	}
	switch {
	case !exists && !create:
		// Deleted in Home Assistant: HelioDash keeps it no more.
		result.Status = "removed"
		return result, m.save(savedState{})
	case !exists:
		if err := session.CreateDashboard(Dashboard{
			URLPath:       DashboardPath,
			Title:         title,
			Icon:          "mdi:solar-power-variant",
			ShowInSidebar: true,
		}); err != nil {
			return result, err
		}
		result.Status = "created"
	case create || state.Hash != hash:
		result.Status = "updated"
	default:
		result.Status = "unchanged"
		return result, nil
	}

	if err := session.SaveDashboardConfig(DashboardPath, resolved.(map[string]any)); err != nil {
		return result, err
	}
	return result, m.save(savedState{Managed: true, Hash: hash})
}

// MissingIDs returns the unique IDs in a dashboard that Home Assistant does
// not have, sorted, each once.
func MissingIDs(node any, ids map[string]string) []string {
	seen := make(map[string]struct{})
	var walk func(any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		case string:
			if uid, ok := strings.CutPrefix(value, uidPrefix); ok {
				if _, found := ids[uid]; !found {
					seen[uid] = struct{}{}
				}
			}
		}
	}
	walk(node)
	out := make([]string, 0, len(seen))
	for uid := range seen {
		out = append(out, uid)
	}
	sort.Strings(out)
	return out
}

// Resolve replaces every "uid:<unique ID>" entity in a dashboard with the
// entity ID Home Assistant has for it. A card, or an item of a card's
// entities, whose entity Home Assistant lacks is left out, and so is a
// card left with no entities. It returns how many entities were missing.
func Resolve(node any, ids map[string]string) (any, int) {
	missing := 0
	out, _ := resolve(node, ids, &missing)
	return out, missing
}

func resolve(node any, ids map[string]string, missing *int) (any, bool) {
	switch value := node.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, child := range value {
			if key == "entity" {
				if text, ok := child.(string); ok && strings.HasPrefix(text, uidPrefix) {
					id, found := ids[strings.TrimPrefix(text, uidPrefix)]
					if !found {
						*missing++
						return nil, false
					}
					out[key] = id
					continue
				}
			}
			resolved, keep := resolve(child, ids, missing)
			if !keep {
				continue
			}
			out[key] = resolved
		}
		if entities, ok := value["entities"].([]any); ok && len(entities) > 0 {
			if kept, _ := out["entities"].([]any); len(kept) == 0 {
				return nil, false
			}
		}
		if visibility, ok := value["visibility"].([]any); ok && len(visibility) > 0 {
			if kept, _ := out["visibility"].([]any); len(kept) < len(visibility) {
				return nil, false
			}
		}
		if cards, ok := value["cards"].([]any); ok && len(cards) > 0 {
			if kept, _ := out["cards"].([]any); len(kept) < len(cards) && !hasNonHeadingCard(kept) {
				return nil, false
			}
		}
		return out, true
	case []any:
		out := make([]any, 0, len(value))
		for _, child := range value {
			if resolved, keep := resolve(child, ids, missing); keep {
				out = append(out, resolved)
			}
		}
		return out, true
	case string:
		if strings.HasPrefix(value, uidPrefix) {
			id, found := ids[strings.TrimPrefix(value, uidPrefix)]
			if !found {
				*missing++
				return nil, false
			}
			return id, true
		}
		return value, true
	default:
		return value, true
	}
}

func hasNonHeadingCard(cards []any) bool {
	for _, card := range cards {
		m, ok := card.(map[string]any)
		if !ok || m["type"] != "heading" {
			return true
		}
	}
	return false
}
