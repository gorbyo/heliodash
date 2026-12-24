// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package config

import (
	"net/url"
	"slices"
)

// FromBackup makes a configuration out of a backup fit for this machine and
// returns it with the settings whose secrets have to be entered again. hidden
// are those that ForBackup left out.
//
// The station comes back in information mode, as the machine the backup was
// made on may still run and write to the same devices. The panel's address
// and the place of the history stay this machine's. A secret is taken from
// current only where it goes to the same address as before.
func (c Config) FromBackup(current Config, hidden []string) (Config, []string) {
	c.Mode = ModeInformation
	c.HTTP = current.HTTP
	c.History.Path = ""

	missing := slices.Clone(hidden)
	settle := func(key string, found bool) {
		if found {
			missing = slices.DeleteFunc(missing, func(k string) bool { return k == key })
		} else if !slices.Contains(missing, key) {
			missing = append(missing, key)
		}
	}
	fill := func(key string, secret *string, stored string, same bool) {
		if *secret != SecretPlaceholder {
			return
		}
		*secret = ""
		if same {
			*secret = stored
		}
		settle(key, *secret != "")
	}

	if slices.Contains(hidden, "mqtt.broker") {
		found := sameWithoutPassword(c.MQTT.Broker, current.MQTT.Broker)
		if found {
			c.MQTT.Broker = current.MQTT.Broker
		}
		settle("mqtt.broker", found)
	}
	fill("mqtt.password", &c.MQTT.Password, current.MQTT.Password,
		c.MQTT.Broker == current.MQTT.Broker && c.MQTT.Username == current.MQTT.Username)

	c.Buses = slices.Clone(c.Buses)
	for i := range c.Buses {
		bus := &c.Buses[i]
		stored, ok := current.Bus(bus.ID)
		fill("buses["+bus.ID+"].api_key", &bus.APIKey, stored.APIKey, ok && stored.Port == bus.Port)
	}

	fill("notifications.telegram.token", &c.Notifications.Telegram.Token, current.Notifications.Telegram.Token, true)
	hook, stored := &c.Notifications.Webhook, current.Notifications.Webhook
	fill("notifications.webhook.url", &hook.URL, stored.URL, hook.Format == stored.Format)
	fill("notifications.webhook.token", &hook.Token, stored.Token, hook.URL == stored.URL)

	const sources = "outages.sources.url"
	if slices.Contains(hidden, sources) {
		found := true
		c.Outages.Sources = slices.Clone(c.Outages.Sources)
		for i := range c.Outages.Sources {
			source := &c.Outages.Sources[i]
			if u, err := url.Parse(source.URL); err != nil || u.User == nil {
				continue
			}
			known := false
			for _, stored := range current.Outages.Sources {
				if sameWithoutPassword(source.URL, stored.URL) {
					source.URL, known = stored.URL, true
				}
			}
			found = found && known
		}
		settle(sources, found)
	}
	return c, missing
}

// sameWithoutPassword reports whether stored is address with a password.
func sameWithoutPassword(address, stored string) bool {
	stripped, had := withoutPassword(stored)
	return had && stripped == address
}
