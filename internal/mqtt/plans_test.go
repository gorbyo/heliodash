// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package mqtt

import (
	"encoding/json"
	"testing"

	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/outages"
)

func TestChargePlanEntities(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "srne/srne-002"
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	discover := func(cfg config.Config) map[string]string {
		client := &recordingClient{}
		service := &Service{build: buildinfo.Info{Version: "test"}, client: client, lastPublished: map[string]string{}}
		if err := service.publishStormChargeDiscovery(cfg, device("srne_002", "srne-002"), testInfo, map[string]struct{}{}); err != nil {
			t.Fatal(err)
		}
		return lastPublishes(client)
	}

	// Without a night zone or an outage source, no plan entities.
	if got := discover(cfg); got["homeassistant/switch/srne_002/night_charge/config"] != "" || got["homeassistant/switch/srne_002/outage_charge/config"] != "" {
		t.Fatal("plan entities without plans")
	}
	cfg.Tariff = config.TariffConfig{DayPrice: 4.32, NightPrice: 2.16, NightStart: "23:00", NightEnd: "07:00"}
	cfg.Outages.Sources = []outages.SourceConfig{{Type: outages.TypeICal, URL: "https://example.com/a.ics"}}
	got := discover(cfg)
	var target map[string]any
	if err := json.Unmarshal([]byte(got["homeassistant/number/srne_002/night_charge_target_soc/config"]), &target); err != nil {
		t.Fatalf("night target discovery: %v", err)
	}
	if target["command_topic"] != "srne/srne-002/srne_002/command/night_charge_target_soc" || target["min"] != 50.0 || target["unit_of_measurement"] != "%" {
		t.Errorf("night target %#v", target)
	}
	if got["homeassistant/switch/srne_002/outage_charge/config"] == "" {
		t.Error("no before-outage switch")
	}
}

func TestChargePlanCommands(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.Tariff = config.TariffConfig{DayPrice: 4.32, NightPrice: 2.16, NightStart: "23:00", NightEnd: "07:00"}
	provider := &fakeProvider{cfg: cfg}
	service := &Service{provider: provider, lastPublished: map[string]string{}, client: &recordingClient{}}
	prefix := "heliodash/srne"
	send := func(id, payload string) {
		if !service.handleStormChargeCommand(prefix, fakeMessage{topic: commandTopic(prefix, id), payload: payload}) {
			t.Fatalf("%s not handled", id)
		}
	}

	send("night_charge", "ON")
	send("night_charge_target_soc", "80")
	send("night_charge_max_current", "200")
	if n := provider.cfg.StormCharge.Night; !n.Enabled || n.TargetSOC != 80 || n.MaxCurrentA != 0 {
		t.Errorf("night %+v", n)
	}
	// Charging before an outage needs an outage source: refused.
	send("outage_charge", "ON")
	if provider.cfg.StormCharge.BeforeOutage.Enabled {
		t.Error("charging before an outage turned on without an outage source")
	}
	for _, plan := range planEntities {
		if plan.objectID == "night_charge_target_soc" && plan.state(provider.cfg.StormCharge) != "80" {
			t.Errorf("night target state %q", plan.state(provider.cfg.StormCharge))
		}
	}
}
