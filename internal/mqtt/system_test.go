package mqtt

import (
	"encoding/json"
	"testing"

	"github.com/gorbyo/solargo/internal/buildinfo"
	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/driver"
	"github.com/gorbyo/solargo/internal/registers"
)

func systemValue(metric, rendered string) registers.DecodedValue {
	return registers.DecodedValue{ID: metric, Canonical: metric, Rendered: rendered, Synthetic: true}
}

// systemService returns a service with the given devices and system view.
func systemService(t *testing.T, ids []string, values []registers.DecodedValue) (*Service, *fakeProvider, *recordingClient, config.Config) {
	t.Helper()
	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "solargo"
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
		"state_topic": "solargo/system/state/pv_power", "availability_topic": "solargo/availability",
		"device_class": "power", "state_class": "measurement", "unit_of_measurement": "W",
	}
	for key, value := range want {
		if pv[key] != value {
			t.Errorf("pv_power %s = %#v, want %#v", key, pv[key], value)
		}
	}
	deviceInfo := pv["device"].(map[string]any)
	if ids := deviceInfo["identifiers"].([]any); len(ids) != 1 || ids[0] != "solargo_system" || deviceInfo["name"] != "SolarGo System" {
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
		"solargo/system/state/pv_power":                 "1200",
		"solargo/system/state/battery_soc":              "54",
		"solargo/system/state/grid_import_energy_total": "812.4",
	} {
		if last[topic] != payload {
			t.Errorf("%s = %q, want %q", topic, last[topic], payload)
		}
	}
	for _, topic := range []string{
		"homeassistant/sensor/solargo_system/grid_voltage/config",
		"homeassistant/sensor/solargo_system/load_power/config",
		"solargo/system/state/grid_voltage",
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
		if topic == "homeassistant/sensor/solargo_system/pv_power/config" || topic == "solargo/system/state/pv_power" {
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
