// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package mqtt

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/registers"
)

func systemValue(metric, rendered string) registers.DecodedValue {
	return registers.DecodedValue{ID: metric, Canonical: metric, Rendered: rendered, Synthetic: true}
}

// systemService returns a service with the given devices and system view.
func systemService(t *testing.T, ids []string, values []registers.DecodedValue) (*Service, *fakeProvider, *recordingClient, config.Config) {
	t.Helper()
	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "heliodash"
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	cfg.Devices = nil
	drivers := map[string]driver.Driver{}
	for _, id := range ids {
		cfg.Devices = append(cfg.Devices, device(id, id))
		drivers[id] = mustDriver(t, "asp")
	}
	client := &recordingClient{}
	provider := &fakeProvider{cfg: cfg, drivers: drivers, system: values}
	service := &Service{provider: provider, build: buildinfo.Info{Version: "test"}, client: client, lastPublished: make(map[string]string)}
	return service, provider, client, cfg
}

func lastPublishes(client *recordingClient) map[string]string {
	last := map[string]string{}
	for _, message := range client.publishes {
		last[message.topic] = message.payload
	}
	return last
}

func TestSystemDevicePublishesCombinedMetrics(t *testing.T) {
	t.Parallel()

	service, _, client, cfg := systemService(t, []string{"inv1", "inv2"}, []registers.DecodedValue{
		systemValue("pv_power", "1200"),
		systemValue("battery_soc", "54"),
		systemValue("grid_import_energy_total", "812.4"),
		// Not one of the system device's sensors.
		systemValue("grid_voltage", "230.1"),
	})

	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	if err := service.publishTelemetry(cfg); err != nil {
		t.Fatal(err)
	}
	last := lastPublishes(client)

	var pv map[string]any
	if err := json.Unmarshal([]byte(last["homeassistant/sensor/solargo_system/pv_power/config"]), &pv); err != nil {
		t.Fatalf("pv_power discovery: %v", err)
	}
	want := map[string]any{
		"name": "PV power", "unique_id": "solargo_system_pv_power",
		"state_topic": "heliodash/system/state/pv_power", "availability_topic": "heliodash/availability",
		"device_class": "power", "state_class": "measurement", "unit_of_measurement": "W",
		// The entity IDs keep the former name on every installation, for the
		// panel's dashboard YAML.
		"object_id": "solargo_system_pv_power", "default_entity_id": "sensor.solargo_system_pv_power",
	}
	for key, value := range want {
		if pv[key] != value {
			t.Errorf("pv_power %s = %#v, want %#v", key, pv[key], value)
		}
	}
	deviceInfo := pv["device"].(map[string]any)
	if ids := deviceInfo["identifiers"].([]any); len(ids) != 1 || ids[0] != "solargo_system" || deviceInfo["name"] != "HelioDash System" {
		t.Errorf("device = %#v", deviceInfo)
	}

	var energy map[string]any
	if err := json.Unmarshal([]byte(last["homeassistant/sensor/solargo_system/grid_import_energy_total/config"]), &energy); err != nil {
		t.Fatalf("grid_import_energy_total discovery: %v", err)
	}
	if energy["device_class"] != "energy" || energy["state_class"] != "total_increasing" || energy["unit_of_measurement"] != "kWh" {
		t.Errorf("grid_import_energy_total = %#v", energy)
	}

	for topic, payload := range map[string]string{
		"heliodash/system/state/pv_power":                 "1200",
		"heliodash/system/state/battery_soc":              "54",
		"heliodash/system/state/grid_import_energy_total": "812.4",
	} {
		if last[topic] != payload {
			t.Errorf("%s = %q, want %q", topic, last[topic], payload)
		}
	}
	for _, topic := range []string{
		"homeassistant/sensor/solargo_system/grid_voltage/config",
		"homeassistant/sensor/solargo_system/load_power/config",
		"heliodash/system/state/grid_voltage",
	} {
		if _, ok := last[topic]; ok {
			t.Errorf("%s was published", topic)
		}
	}
}

func TestSystemDeviceNeedsTwoDevices(t *testing.T) {
	t.Parallel()

	service, _, client, cfg := systemService(t, []string{"inv1"}, []registers.DecodedValue{systemValue("pv_power", "1200")})
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	if err := service.publishTelemetry(cfg); err != nil {
		t.Fatal(err)
	}
	for topic := range lastPublishes(client) {
		if topic == "homeassistant/sensor/solargo_system/pv_power/config" || topic == "heliodash/system/state/pv_power" {
			t.Errorf("%s was published with one device", topic)
		}
	}
}

func TestSystemDeviceFollowsAvailableMetrics(t *testing.T) {
	t.Parallel()

	service, provider, client, cfg := systemService(t, []string{"inv1", "inv2"}, []registers.DecodedValue{
		systemValue("pv_power", "1200"),
		systemValue("load_power", "800"),
	})
	before := service.discoveryKeyFor(cfg)
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}

	provider.system = []registers.DecodedValue{systemValue("pv_power", "1100")}
	if service.discoveryKeyFor(cfg) == before {
		t.Fatal("discovery key did not change when a system metric went away")
	}
	client.publishes = nil
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	last := lastPublishes(client)
	if payload, ok := last["homeassistant/sensor/solargo_system/load_power/config"]; !ok || payload != "" {
		t.Fatalf("load_power discovery = %q (published %v), want it cleared", payload, ok)
	}
	if last["homeassistant/sensor/solargo_system/pv_power/config"] == "" {
		t.Fatal("pv_power discovery was cleared")
	}
}

func TestSystemObjectIDMatchesPanelSanitizer(t *testing.T) {
	// The panel builds sensor.solargo_system_<sanitizeEntity(name)>.
	for name, want := range map[string]string{
		"PV power":                "solargo_system_pv_power",
		"Battery state of charge": "solargo_system_battery_state_of_charge",
		" Grid import today ":     "solargo_system_grid_import_today",
		"A--b  c":                 "solargo_system_a_b_c",
	} {
		if got := systemObjectID(name); got != want {
			t.Errorf("systemObjectID(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSystemDeviceCarriesBatteryRuntimeWithOneDevice(t *testing.T) {
	t.Parallel()

	service, provider, client, cfg := systemService(t, []string{"inv1"}, []registers.DecodedValue{
		systemValue("pv_power", "1200"),
		systemValue("battery_usable_energy", "5.2"),
		systemValue("battery_runtime", "312"),
	})
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	if err := service.publishTelemetry(cfg); err != nil {
		t.Fatal(err)
	}
	last := lastPublishes(client)
	var runtime map[string]any
	if err := json.Unmarshal([]byte(last["homeassistant/sensor/solargo_system/battery_runtime/config"]), &runtime); err != nil {
		t.Fatalf("battery_runtime discovery: %v", err)
	}
	if runtime["device_class"] != "duration" || runtime["unit_of_measurement"] != "min" || runtime["default_entity_id"] != "sensor.solargo_system_battery_runtime" {
		t.Errorf("battery_runtime = %#v", runtime)
	}
	for topic, payload := range map[string]string{
		"heliodash/system/state/battery_usable_energy": "5.2",
		"heliodash/system/state/battery_runtime":       "312",
		// Not charging: unknown, but the entity stays.
		"heliodash/system/state/battery_time_to_full": "None",
	} {
		if last[topic] != payload {
			t.Errorf("%s = %q, want %q", topic, last[topic], payload)
		}
	}
	if _, ok := last["heliodash/system/state/pv_power"]; ok {
		t.Error("pv_power was published with one device")
	}

	// Without a usable energy there are no runtime entities.
	provider.system = []registers.DecodedValue{systemValue("pv_power", "1200")}
	client.publishes = nil
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	if payload, ok := lastPublishes(client)["homeassistant/sensor/solargo_system/battery_runtime/config"]; ok && payload != "" {
		t.Errorf("battery_runtime discovery = %q, want it cleared or absent", payload)
	}
}

func TestSystemDeviceCarriesTheTariffWithOneDevice(t *testing.T) {
	t.Parallel()

	cost := systemValue("grid_cost_today", "17.28")
	cost.Unit = "UAH"
	service, _, client, cfg := systemService(t, []string{"inv1"}, []registers.DecodedValue{
		systemValue("tariff_zone", "night"), cost,
	})
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	if err := service.publishTelemetry(cfg); err != nil {
		t.Fatal(err)
	}
	last := lastPublishes(client)
	var zone, today map[string]any
	if err := json.Unmarshal([]byte(last["homeassistant/sensor/solargo_system/tariff_zone/config"]), &zone); err != nil {
		t.Fatalf("tariff_zone discovery: %v", err)
	}
	if zone["device_class"] != "enum" || len(zone["options"].([]any)) != 2 {
		t.Errorf("tariff_zone = %#v", zone)
	}
	for _, key := range []string{"state_class", "unit_of_measurement"} {
		if _, ok := zone[key]; ok {
			t.Errorf("tariff_zone has %s", key)
		}
	}
	if err := json.Unmarshal([]byte(last["homeassistant/sensor/solargo_system/grid_cost_today/config"]), &today); err != nil {
		t.Fatalf("grid_cost_today discovery: %v", err)
	}
	if today["device_class"] != "monetary" || today["unit_of_measurement"] != "UAH" {
		t.Errorf("grid_cost_today = %#v", today)
	}
	if last["heliodash/system/state/tariff_zone"] != "night" || last["heliodash/system/state/grid_cost_today"] != "17.28" {
		t.Errorf("states %q %q", last["heliodash/system/state/tariff_zone"], last["heliodash/system/state/grid_cost_today"])
	}
}

func TestSystemDeviceCarriesTheOutageSchedule(t *testing.T) {
	t.Parallel()

	service, _, client, cfg := systemService(t, []string{"inv1"}, []registers.DecodedValue{
		systemValue("outage_scheduled", "off"),
	})
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	if err := service.publishTelemetry(cfg); err != nil {
		t.Fatal(err)
	}
	last := lastPublishes(client)
	var start map[string]any
	if err := json.Unmarshal([]byte(last["homeassistant/sensor/solargo_system/outage_start/config"]), &start); err != nil {
		t.Fatalf("outage_start discovery: %v", err)
	}
	if start["device_class"] != "timestamp" {
		t.Errorf("outage_start = %#v", start)
	}
	if last["heliodash/system/state/outage_scheduled"] != "off" || last["heliodash/system/state/outage_start"] != "None" {
		t.Errorf("states %q %q", last["heliodash/system/state/outage_scheduled"], last["heliodash/system/state/outage_start"])
	}
}

func TestNotificationsAreAnEventEntity(t *testing.T) {
	t.Parallel()

	service, _, client, cfg := systemService(t, []string{"inv1"}, nil)
	service.WithNotifications([]string{"outage_started", "test"})
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	service.Notify(notify.Message{Event: "test", Title: "old", Time: now.Add(-time.Hour)})
	service.Notify(notify.Message{Event: "outage_started", Title: "out", Text: "since 21:02", Time: now})
	if err := service.publishNotes(cfg, now); err != nil {
		t.Fatal(err)
	}
	got := lastPublishes(client)
	var entity, event map[string]any
	if err := json.Unmarshal([]byte(got["homeassistant/event/solargo_system/notification/config"]), &entity); err != nil {
		t.Fatal(err)
	}
	topic, _ := entity["state_topic"].(string)
	if err := json.Unmarshal([]byte(got[topic]), &event); err != nil {
		t.Fatalf("%s: %v", topic, err)
	}
	if event["event_type"] != "outage_started" || event["message"] != "since 21:02" || client.countPublished(topic) != 1 {
		t.Errorf("event %v", event)
	}
}
