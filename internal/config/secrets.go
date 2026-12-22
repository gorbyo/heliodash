// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package config

import (
	"errors"
	"fmt"
	"slices"

	"github.com/gorbyo/heliodash/internal/notify"
)

// SecretPlaceholder stands for a secret that is set but not shown. The web
// API sends it in place of the MQTT password, the ESPHome API keys and the
// notifications' tokens, and a configuration sent back with it keeps the stored secret.
const SecretPlaceholder = "********"

// Redacted returns a copy of the configuration with every secret that is set
// replaced by SecretPlaceholder. The receiver is left unchanged.
func (c Config) Redacted() Config {
	c.Buses = slices.Clone(c.Buses)
	for i := range c.Buses {
		if c.Buses[i].APIKey != "" {
			c.Buses[i].APIKey = SecretPlaceholder
		}
	}
	if c.MQTT.Password != "" {
		c.MQTT.Password = SecretPlaceholder
	}
	for _, token := range []*string{&c.Notifications.Telegram.Token, &c.Notifications.Webhook.Token} {
		if *token != "" {
			*token = SecretPlaceholder
		}
	}
	return c
}

// RestoreSecrets replaces each SecretPlaceholder in c with the secret stored
// in the current configuration. A bus finds its stored key by ID, or by port
// when it was renamed; an empty secret stays empty, which clears it.
func (c Config) RestoreSecrets(current Config) (Config, error) {
	c.Buses = slices.Clone(c.Buses)
	for i := range c.Buses {
		bus := &c.Buses[i]
		if bus.APIKey != SecretPlaceholder {
			continue
		}
		stored, ok := current.Bus(bus.ID)
		if !ok {
			stored, ok = current.busByPort(bus.Port)
		}
		if !ok || stored.APIKey == "" {
			return c, fmt.Errorf("bus %q: enter the API encryption key again", bus.ID)
		}
		bus.APIKey = stored.APIKey
	}
	if c.MQTT.Password == SecretPlaceholder {
		c.MQTT.Password = current.MQTT.Password
	}
	var err error
	c.Notifications, err = RestoreNotificationSecrets(c.Notifications, current.Notifications)
	return c, err
}

// RestoreNotificationSecrets does for the notifications what RestoreSecrets
// does. A webhook's token stays with its address: sent to another one, it
// would give the token away.
func RestoreNotificationSecrets(c, current notify.Config) (notify.Config, error) {
	if c.Telegram.Token == SecretPlaceholder {
		c.Telegram.Token = current.Telegram.Token
	}
	if c.Webhook.Token == SecretPlaceholder {
		if c.Webhook.URL != current.Webhook.URL {
			return c, errors.New("notifications: enter the webhook's token again for the new address")
		}
		c.Webhook.Token = current.Webhook.Token
	}
	return c, nil
}

func (c Config) busByPort(port string) (BusConfig, bool) {
	for _, bus := range c.Buses {
		if bus.Port == port {
			return bus, true
		}
	}
	return BusConfig{}, false
}

// GuestView is the configuration a guest of the panel sees: what the panel
// needs to show the installation, without where it is or how it is
// reached. The buses' ports and keys, the MQTT connection, the HTTP
// address, the station's coordinates, the outage sources' URLs, which may
// hold private tokens, and where the notifications go are left out.
func (c Config) GuestView() Config {
	c = c.Redacted()
	c.Buses = slices.Clone(c.Buses)
	for i := range c.Buses {
		bus := &c.Buses[i]
		bus.Port, bus.APIKey, bus.BLEAddress = "", "", ""
	}
	c.MQTT = MQTTConfig{}
	c.HTTP = HTTPConfig{}
	c.Notifications = notify.Config{}
	c.Site.Latitude, c.Site.Longitude = 0, 0
	c.Outages.Sources = slices.Clone(c.Outages.Sources)
	for i := range c.Outages.Sources {
		c.Outages.Sources[i].URL = ""
	}
	return c
}
