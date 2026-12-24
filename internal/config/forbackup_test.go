// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package config

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/outages"
)

func TestForBackupHoldsNoSecret(t *testing.T) {
	cfg := Default()
	cfg.Buses = []BusConfig{{ID: "ble", SerialConfig: SerialConfig{APIKey: "hush-key"}}, {ID: "plain"}}
	cfg.MQTT.Password = "hush-mqtt"
	cfg.MQTT.Broker = "tcp://user:hush-broker@10.0.0.1:1883"
	cfg.Notifications.Telegram.Token = "1:hush-telegram"
	cfg.Notifications.Webhook = notify.Webhook{URL: "https://ntfy.example/hush-topic", Token: "hush-webhook"}
	cfg.Outages.Sources = []outages.SourceConfig{{Type: "ical", URL: "https://a:hush-ical@example.org/x.ics"}}

	safe, hidden := cfg.ForBackup()
	text, err := yaml.Marshal(&safe)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "hush") {
		t.Errorf("a secret is left:\n%s", text)
	}
	want := []string{
		"buses[ble].api_key", "mqtt.password", "notifications.telegram.token", "notifications.webhook.token",
		"notifications.webhook.url", "mqtt.broker", "outages.sources.url",
	}
	if !reflect.DeepEqual(hidden, want) {
		t.Errorf("hidden %v", hidden)
	}
	if cfg.Buses[0].APIKey != "hush-key" || !strings.Contains(cfg.Outages.Sources[0].URL, "hush") {
		t.Error("the configuration itself was changed")
	}
	if _, hidden := Default().ForBackup(); hidden != nil {
		t.Errorf("nothing to hide, but %v", hidden)
	}
}

// TestEverySecretIsKnown fails for a new setting that is named like a secret,
// until ForBackup and Redacted hide it.
func TestEverySecretIsKnown(t *testing.T) {
	known := map[string]bool{"password": true, "api_key": true, "token": true}
	places := 0
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		for typ.Kind() == reflect.Slice || typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || !strings.Contains(typ.PkgPath(), "heliodash") {
			return
		}
		for i := range typ.NumField() {
			field := typ.Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
			for _, word := range []string{"password", "token", "secret", "key"} {
				if strings.Contains(name, word) {
					places++
					if !known[name] {
						t.Errorf("%s.%s looks like a secret", typ, field.Name)
					}
					break
				}
			}
			walk(field.Type)
		}
	}
	walk(reflect.TypeFor[Config]())
	if places != 4 {
		t.Errorf("%d secrets in the configuration, 4 are hidden", places)
	}
}
