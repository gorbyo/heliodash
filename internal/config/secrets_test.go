// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/notify"
)

func configWithSecrets() Config {
	cfg := Default()
	cfg.MQTT.Password = "mqtt-secret"
	cfg.Buses = append(cfg.Buses,
		BusConfig{ID: "ble", SerialConfig: SerialConfig{Port: "esphome://10.0.0.14:6053", APIKey: "key-one"}},
		BusConfig{ID: "plain", SerialConfig: SerialConfig{Port: "esphome://10.0.0.15:6053"}},
	)
	return cfg
}

func TestRedactedHidesSetSecretsOnly(t *testing.T) {
	t.Parallel()

	cfg := configWithSecrets()
	red := cfg.Redacted()

	if red.MQTT.Password != SecretPlaceholder {
		t.Fatalf("mqtt password = %q", red.MQTT.Password)
	}
	if red.Buses[1].APIKey != SecretPlaceholder || red.Buses[2].APIKey != "" {
		t.Fatalf("api keys = %q, %q", red.Buses[1].APIKey, red.Buses[2].APIKey)
	}
	// The original keeps its secrets: Redacted must not share the buses.
	if cfg.MQTT.Password != "mqtt-secret" || cfg.Buses[1].APIKey != "key-one" {
		t.Fatalf("original changed: %q, %q", cfg.MQTT.Password, cfg.Buses[1].APIKey)
	}

	empty := Default().Redacted()
	if empty.MQTT.Password != "" {
		t.Fatalf("empty password shown as %q", empty.MQTT.Password)
	}
}

func TestRestoreSecretsKeepsChangesAndClears(t *testing.T) {
	t.Parallel()

	current := configWithSecrets()

	// Sent back unchanged: the stored secrets return.
	got, err := current.Redacted().RestoreSecrets(current)
	if err != nil {
		t.Fatal(err)
	}
	if got.MQTT.Password != "mqtt-secret" || got.Buses[1].APIKey != "key-one" {
		t.Fatalf("restored %q, %q", got.MQTT.Password, got.Buses[1].APIKey)
	}

	// New values are kept, and empty ones clear the secret.
	edited := current.Redacted()
	edited.MQTT.Password = ""
	edited.Buses[1].APIKey = "key-two"
	got, err = edited.RestoreSecrets(current)
	if err != nil {
		t.Fatal(err)
	}
	if got.MQTT.Password != "" || got.Buses[1].APIKey != "key-two" {
		t.Fatalf("edited %q, %q", got.MQTT.Password, got.Buses[1].APIKey)
	}
}

func TestRestoreSecretsFollowsRenamedBus(t *testing.T) {
	t.Parallel()

	current := configWithSecrets()
	renamed := current.Redacted()
	renamed.Buses[1].ID = "seplos"

	got, err := renamed.RestoreSecrets(current)
	if err != nil {
		t.Fatal(err)
	}
	if got.Buses[1].APIKey != "key-one" {
		t.Fatalf("api key = %q", got.Buses[1].APIKey)
	}

	// A new bus has no stored key to stand for.
	added := current.Redacted()
	added.Buses = append(added.Buses, BusConfig{ID: "new", SerialConfig: SerialConfig{Port: "esphome://10.0.0.99:6053", APIKey: SecretPlaceholder}})
	if _, err := added.RestoreSecrets(current); err == nil || !strings.Contains(err.Error(), `"new"`) {
		t.Fatalf("error = %v", err)
	}
}

func TestNotificationSecrets(t *testing.T) {
	stored := Default()
	stored.Notifications.Telegram = notify.Telegram{Token: "1:SECRET", ChatID: "42"}
	stored.Notifications.Webhook = notify.Webhook{URL: "https://example.org/a", Token: "SECRET"}

	shown := stored.Redacted()
	if shown.Notifications.Telegram.Token != SecretPlaceholder || shown.Notifications.Webhook.Token != SecretPlaceholder {
		t.Errorf("shown %+v", shown.Notifications)
	}
	if back, err := shown.RestoreSecrets(stored); err != nil || !reflect.DeepEqual(back.Notifications, stored.Notifications) {
		t.Errorf("restored %+v, %v", back.Notifications, err)
	}
	shown.Notifications.Webhook.URL = "https://elsewhere.example/"
	if back, err := shown.RestoreSecrets(stored); err == nil {
		t.Errorf("the token went along to %s", back.Notifications.Webhook.URL)
	}
	if guest := stored.GuestView().Notifications; !reflect.DeepEqual(guest, notify.Config{}) {
		t.Errorf("a guest sees %+v", guest)
	}
}
