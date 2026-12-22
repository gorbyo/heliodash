// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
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

// Changes lists what differs between two configurations, one line per
// setting, such as "buses[charger].port: tcp://a:8002 -> tcp://a:8001".
// Buses and devices are named by ID. Secrets are not shown: a changed one
// reads "changed".
func Changes(before, after Config) []string {
	var lines []string
	if before.MQTT.Password != after.MQTT.Password {
		lines = append(lines, "mqtt.password: changed")
	}
	for _, bus := range after.Buses {
		if old, ok := before.Bus(bus.ID); ok && old.APIKey != bus.APIKey {
			lines = append(lines, fmt.Sprintf("buses[%s].api_key: changed", bus.ID))
		}
	}
	was, now := &before.Notifications, &after.Notifications
	if was.Telegram.Token != now.Telegram.Token {
		lines = append(lines, "notifications.telegram.token: changed")
	}
	if was.Webhook.Token != now.Webhook.Token {
		lines = append(lines, "notifications.webhook.token: changed")
	}
	// The address may hold a token or the name of a secret topic.
	if was.Webhook.URL != now.Webhook.URL {
		lines = append(lines, "notifications.webhook.url: changed")
	}
	was.Webhook.URL, now.Webhook.URL = "", ""
	old, err1 := flatten(before.Redacted())
	updated, err2 := flatten(after.Redacted())
	if err1 != nil || err2 != nil {
		return append(lines, "changes could not be listed")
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
		was, hadIt := old[key]
		now, hasIt := updated[key]
		switch {
		case !hadIt:
			lines = append(lines, fmt.Sprintf("%s: set to %s", key, now))
		case !hasIt:
			lines = append(lines, fmt.Sprintf("%s: removed (was %s)", key, was))
		case was != now:
			lines = append(lines, fmt.Sprintf("%s: %s -> %s", key, was, now))
		}
	}
	return lines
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
