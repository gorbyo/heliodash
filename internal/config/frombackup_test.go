// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package config

import (
	"reflect"
	"testing"

	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/outages"
)

func secretive() Config {
	cfg := Default()
	cfg.Mode = ModeFull
	cfg.HTTP.Listen = "0.0.0.0:9999"
	cfg.History.Path = "/old/history.db"
	cfg.Buses = []BusConfig{{ID: "ble", SerialConfig: SerialConfig{Port: "esphome://10.0.0.2", APIKey: "key"}}}
	cfg.MQTT.Broker, cfg.MQTT.Username, cfg.MQTT.Password = "tcp://u:in-url@10.0.0.1:1883", "me", "mqtt"
	cfg.Notifications.Telegram.Token = "1:telegram"
	cfg.Notifications.Webhook = notify.Webhook{URL: "https://ntfy.example/topic", Format: "ntfy", Token: "hook"}
	cfg.Outages.Sources = []outages.SourceConfig{{Type: "ical", URL: "https://a:pw@example.org/x.ics"}, {Type: "ical", URL: "https://example.org/y.ics"}}
	return cfg
}

func TestFromBackupOnTheSameMachine(t *testing.T) {
	saved := secretive()
	safe, hidden := saved.ForBackup()
	current := secretive()
	current.HTTP.Listen = "0.0.0.0:8080"
	got, missing := safe.FromBackup(current, hidden)
	if len(missing) != 0 {
		t.Errorf("missing %v", missing)
	}
	want := saved
	want.Mode, want.HTTP, want.History.Path = ModeInformation, current.HTTP, ""
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestFromBackupOnANewMachine(t *testing.T) {
	safe, hidden := secretive().ForBackup()
	got, missing := safe.FromBackup(Default(), hidden)
	if !reflect.DeepEqual(missing, hidden) {
		t.Errorf("missing %v, hidden %v", missing, hidden)
	}
	if got.MQTT.Password != "" || got.Buses[0].APIKey != "" || got.Notifications.Telegram.Token != "" ||
		got.Notifications.Webhook.Token != "" || got.Notifications.Webhook.URL != "" {
		t.Errorf("a placeholder is left: %+v", got)
	}
}

// TestFromBackupGivesNoSecretAway takes a backup that sends to other
// addresses than this machine's settings.
func TestFromBackupGivesNoSecretAway(t *testing.T) {
	saved := secretive()
	saved.MQTT.Broker = "tcp://evil.example:1883"
	saved.Buses[0].Port = "esphome://evil.example"
	saved.Notifications.Webhook.URL = "https://evil.example/"
	safe := saved.Redacted()
	got, missing := safe.FromBackup(secretive(), nil)
	if got.MQTT.Password != "" || got.Buses[0].APIKey != "" || got.Notifications.Webhook.Token != "" {
		t.Errorf("a secret goes to another address: %+v", got)
	}
	if want := []string{"mqtt.password", "buses[ble].api_key", "notifications.webhook.token"}; !reflect.DeepEqual(missing, want) {
		t.Errorf("missing %v", missing)
	}
}

func TestFromBackupKeepsSecretsItHolds(t *testing.T) {
	got, missing := secretive().FromBackup(Default(), nil)
	if missing != nil || got.MQTT.Password != "mqtt" || got.Notifications.Telegram.Token != "1:telegram" {
		t.Errorf("missing %v of %+v", missing, got)
	}
}
