// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package config

import (
	"net/url"
	"slices"
)

// ForBackup returns c with a placeholder for every secret, and the settings
// it hid. Unlike Redacted, which is for the owner's own panel, it also hides
// addresses that hold a password or are one.
func (c Config) ForBackup() (Config, []string) {
	var hidden []string
	for _, bus := range c.Buses {
		if bus.APIKey != "" {
			hidden = append(hidden, "buses["+bus.ID+"].api_key")
		}
	}
	for _, secret := range []struct{ key, value string }{
		{"mqtt.password", c.MQTT.Password},
		{"notifications.telegram.token", c.Notifications.Telegram.Token},
		{"notifications.webhook.token", c.Notifications.Webhook.Token},
	} {
		if secret.value != "" {
			hidden = append(hidden, secret.key)
		}
	}
	c = c.Redacted()
	if c.Notifications.Webhook.URL != "" {
		// It may hold a token or the name of a secret topic.
		c.Notifications.Webhook.URL = SecretPlaceholder
		hidden = append(hidden, "notifications.webhook.url")
	}
	if address, ok := withoutPassword(c.MQTT.Broker); ok {
		c.MQTT.Broker = address
		hidden = append(hidden, "mqtt.broker")
	}
	c.Outages.Sources = slices.Clone(c.Outages.Sources)
	for i := range c.Outages.Sources {
		if address, ok := withoutPassword(c.Outages.Sources[i].URL); ok {
			c.Outages.Sources[i].URL = address
			hidden = append(hidden, "outages.sources.url")
		}
	}
	return c, hidden
}

// withoutPassword takes the password out of an address, if it has one.
func withoutPassword(address string) (string, bool) {
	u, err := url.Parse(address)
	if err != nil || u.User == nil {
		return address, false
	}
	if _, ok := u.User.Password(); !ok {
		return address, false
	}
	u.User = url.User(u.User.Username())
	return u.String(), true
}
