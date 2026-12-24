// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package mqtt

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
)

func TestWillSaysOffline(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "heliodash/"
	cfg.MQTT.Broker = "tcp://127.0.0.1:1883"
	client := &recordingClient{}
	service := &Service{client: client}
	opts := service.clientOptions(cfg)
	if !opts.WillEnabled || !opts.WillRetained || opts.WillTopic != "heliodash/availability" || string(opts.WillPayload) != "offline" {
		t.Errorf("will %t, retained %t: %s %q", opts.WillEnabled, opts.WillRetained, opts.WillTopic, opts.WillPayload)
	}

	// A restart by the watchdog ends the session without a word of it.
	service.Leave()
	if client.disconnects != 1 || len(client.publishes) != 0 || service.client == nil {
		t.Errorf("%d disconnects, published %v", client.disconnects, client.publishes)
	}
	(&Service{}).Leave()
}

func TestDeviceAvailability(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "heliodash"
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	own := device("own", "Own prefix")
	own.TopicPrefix = "heliodash"
	cfg.Devices = []config.DeviceConfig{device("inv", "Inverter"), device("bms", "BMS"), device("new", "New"), own}
	drv := mustDriver(t, "asp_sh3")
	provider := &fakeProvider{cfg: cfg, storm: "inv",
		drivers: map[string]driver.Driver{"inv": drv, "bms": drv, "new": drv, "own": drv},
		online:  map[string]bool{"inv": true, "bms": false, "own": false},
	}
	client := &recordingClient{}
	service := &Service{provider: provider, client: client, lastPublished: map[string]string{}}

	if err := service.publishDeviceAvailability(cfg); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"heliodash/inv/availability": "online", "heliodash/bms/availability": "offline",
		"heliodash/device_availability": "offline",
	}
	if got := lastPublishes(client); !reflect.DeepEqual(got, want) {
		t.Fatalf("published %v, want %v", got, want)
	}
	for _, message := range client.publishes {
		if !message.retained {
			t.Errorf("%s is not retained", message.topic)
		}
	}

	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	last := lastPublishes(client)
	for topic, wantTopics := range map[string][]string{
		"homeassistant/sensor/bms/battery_soc/config":         {"heliodash/availability", "heliodash/bms/availability"},
		"homeassistant/button/bms/sync_inverter_clock/config": {"heliodash/availability", "heliodash/bms/availability"},
		"homeassistant/sensor/own/battery_soc/config":         {"heliodash/availability", "heliodash/device_availability"},
		"homeassistant/sensor/inv/storm_charge_status/config": nil,
		"homeassistant/switch/inv/storm_charge/config":        nil,
	} {
		var payload struct {
			Topic        string `json:"availability_topic"`
			Mode         string `json:"availability_mode"`
			Availability []struct{ Topic string }
		}
		if err := json.Unmarshal([]byte(last[topic]), &payload); err != nil {
			t.Fatalf("%s: %v", topic, err)
		}
		var topics []string
		for _, item := range payload.Availability {
			topics = append(topics, item.Topic)
		}
		if !reflect.DeepEqual(topics, wantTopics) {
			t.Errorf("%s: availability %v, want %v", topic, topics, wantTopics)
		}
		// Home Assistant refuses an entity with both forms.
		if (payload.Topic == "") != (wantTopics != nil) || (payload.Mode == "all") != (wantTopics != nil) {
			t.Errorf("%s: availability_topic %q, mode %q", topic, payload.Topic, payload.Mode)
		}
	}

	// A device taken out leaves no availability behind.
	cfg.Devices = cfg.Devices[:1]
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	if got, ok := lastPublishes(client)["heliodash/bms/availability"]; !ok || got != "" {
		t.Errorf("the removed device's availability is %q", got)
	}
}
