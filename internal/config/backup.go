// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// BackupKeep is how many configuration backups are kept.
const BackupKeep = 20

// BackupDir returns the directory that holds the backups of the
// configuration file at path: backups next to it.
func BackupDir(path string) string {
	return filepath.Join(filepath.Dir(path), "backups")
}

// Backup copies the configuration file at path into BackupDir, named by
// the time now, and removes the oldest backups beyond keep. It returns the
// backup's path, or "" when there is no file to back up. Backups hold the
// secrets of the configuration, so only the owner can read them.
func Backup(path string, now time.Time, keep int) (string, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read config for backup: %w", err)
	}
	dir := BackupDir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create backup directory: %w", err)
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	name := filepath.Join(dir, fmt.Sprintf("%s-%s.yaml", base, now.UTC().Format("20060102T150405.000Z")))
	if err := os.WriteFile(name, data, 0o600); err != nil {
		return "", fmt.Errorf("write config backup: %w", err)
	}
	if err := pruneBackups(dir, base, keep); err != nil {
		return name, err
	}
	return name, nil
}

// pruneBackups removes the oldest backups of base beyond keep. Their names
// sort by time.
func pruneBackups(dir, base string, keep int) error {
	matches, err := filepath.Glob(filepath.Join(dir, base+"-*.yaml"))
	if err != nil {
		return err
	}
	sort.Strings(matches)
	for len(matches) > keep {
		if err := os.Remove(matches[0]); err != nil {
			return fmt.Errorf("remove old config backup: %w", err)
		}
		matches = matches[1:]
	}
	return nil
}

// Change is a setting that differs between two configurations. Buses and
// devices are named by ID in Key, such as "buses[charger].port".
type Change struct {
	Key      string
	Old, New string
	// Added and Removed mark a setting only one of the two has.
	Added, Removed bool
	// Hidden marks a secret, whose values are not given.
	Hidden bool
}

func (c Change) String() string {
	switch {
	case c.Hidden:
		return c.Key + ": changed"
	case c.Added:
		return fmt.Sprintf("%s: set to %s", c.Key, c.New)
	case c.Removed:
		return fmt.Sprintf("%s: removed (was %s)", c.Key, c.Old)
	}
	return fmt.Sprintf("%s: %s -> %s", c.Key, c.Old, c.New)
}

// Changes lists what differs between two configurations, the secrets first.
func Changes(before, after Config) ([]Change, error) {
	var changes []Change
	hidden := func(key string, changed bool) {
		if changed {
			changes = append(changes, Change{Key: key, Hidden: true})
		}
	}
	hidden("mqtt.password", before.MQTT.Password != after.MQTT.Password)
	for _, bus := range after.Buses {
		old, ok := before.Bus(bus.ID)
		hidden(fmt.Sprintf("buses[%s].api_key", bus.ID), ok && old.APIKey != bus.APIKey)
	}
	was, now := &before.Notifications, &after.Notifications
	hidden("notifications.telegram.token", was.Telegram.Token != now.Telegram.Token)
	hidden("notifications.webhook.token", was.Webhook.Token != now.Webhook.Token)
	// The address may hold a token or the name of a secret topic.
	hidden("notifications.webhook.url", was.Webhook.URL != now.Webhook.URL)
	was.Webhook.URL, now.Webhook.URL = "", ""

	old, err := flatten(before.Redacted())
	if err != nil {
		return changes, err
	}
	updated, err := flatten(after.Redacted())
	if err != nil {
		return changes, err
	}
	keys := make([]string, 0, len(old))
	for key := range old {
		keys = append(keys, key)
	}
	for key := range updated {
		if _, ok := old[key]; !ok {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		if slices.ContainsFunc(changes, func(c Change) bool { return c.Hidden && c.Key == key }) {
			continue // a secret set or removed is there by its placeholder
		}
		was, hadIt := old[key]
		now, hasIt := updated[key]
		if hadIt != hasIt || was != now {
			changes = append(changes, Change{Key: key, Old: was, New: now, Added: !hadIt, Removed: !hasIt})
		}
	}
	return changes, nil
}

// flatten turns a configuration into setting paths and their values. List
// items with an id are keyed by it, so reordering a list changes nothing but
// the order line.
func flatten(cfg Config) (map[string]string, error) {
	data, err := yaml.Marshal(&cfg)
	if err != nil {
		return nil, err
	}
	var tree any
	if err := yaml.Unmarshal(data, &tree); err != nil {
		return nil, err
	}
	out := map[string]string{}
	flattenInto(out, "", tree)
	return out, nil
}

func flattenInto(out map[string]string, path string, node any) {
	join := func(key string) string {
		if path == "" {
			return key
		}
		return path + "." + key
	}
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			flattenInto(out, join(key), child)
		}
	case []any:
		var ids []string
		for i, item := range value {
			if fields, ok := item.(map[string]any); ok {
				if id, ok := fields["id"].(string); ok && id != "" {
					ids = append(ids, id)
					flattenInto(out, fmt.Sprintf("%s[%s]", path, id), withoutID(fields))
					continue
				}
			}
			flattenInto(out, fmt.Sprintf("%s[%d]", path, i), item)
		}
		if len(ids) == len(value) && len(ids) > 0 {
			out[path+" order"] = strings.Join(ids, ", ")
		}
	default:
		var text bytes.Buffer
		fmt.Fprint(&text, value)
		out[path] = text.String()
	}
}

func withoutID(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if key != "id" {
			out[key] = value
		}
	}
	return out
}
