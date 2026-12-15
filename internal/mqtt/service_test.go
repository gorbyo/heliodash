package mqtt

import (
	"encoding/json"
	"regexp"
	"sync"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/gorbyo/solargo/internal/buildinfo"
	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/driver"
	"github.com/gorbyo/solargo/internal/drivers/srne"
	"github.com/gorbyo/solargo/internal/registers"
	"github.com/gorbyo/solargo/internal/state"
	"github.com/gorbyo/solargo/internal/stormcharge"
)

var testInfo = driver.Info{Manufacturer: "SRNE", Model: "SRNE Inverter"}

func mustDriver(t *testing.T, profile string) driver.Driver {
	t.Helper()
	drv, err := srne.New(profile)
	if err != nil {
		t.Fatalf("srne.New(%q) error = %v", profile, err)
	}
	return drv
}

// fakeProvider serves drivers and telemetry per device.
type fakeProvider struct {
	cfg       config.Config
	drivers   map[string]driver.Driver
	snapshots map[string]state.Snapshot
	storm     string
	writes    []string
}

func (p *fakeProvider) GetConfig() config.Config                 { return p.cfg }
func (p *fakeProvider) DeviceDriver(id string) driver.Driver     { return p.drivers[id] }
func (p *fakeProvider) StormDeviceID() string                    { return p.storm }
func (p *fakeProvider) GetStormChargeStatus() stormcharge.Status { return stormcharge.Status{} }
func (p *fakeProvider) UpdateStormChargeSettings(stormcharge.Settings) error {
	return nil
}
func (p *fakeProvider) StartStormCharge(stormcharge.Settings) error { return nil }
func (p *fakeProvider) CancelStormCharge() error                    { return nil }
func (p *fakeProvider) DeviceSnapshot(id string) (state.Snapshot, bool) {
	snapshot, ok := p.snapshots[id]
	return snapshot, ok
}
func (p *fakeProvider) WriteRegister(deviceID, id string, value any) error {
	p.writes = append(p.writes, deviceID+"/"+id)
	return nil
}

// device returns a device configuration for discovery tests.
func device(id, name string) config.DeviceConfig {
	return config.DeviceConfig{ID: id, Name: name, Bus: "main", SlaveID: 1, Driver: "srne", Profile: "asp"}
}

func TestWritableDiscoveryPayloadUsesButtonForWriteOnlySingleOption(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		MQTT: config.MQTTConfig{
			TopicPrefix: "srne/srne-main",
		},
	}
	dev := config.DeviceConfig{ID: "srne_main", Name: "srne-main", TopicPrefix: "srne/srne-main"}
	reg := registers.Register{
		ID:          "reset_machine",
		Name:        "Reset Machine",
		Writable:    true,
		WriteOnly:   true,
		ButtonClass: "restart",
		Icon:        "mdi:restart-alert",
		Entity:      "config",
		Enum: map[int64]string{
			1: "Reset",
		},
	}

	payload, component := writableDiscoveryPayload(cfg, dev, buildinfo.Info{Version: "test"}, testInfo, reg)

	if component != "button" {
		t.Fatalf("component = %q, want %q", component, "button")
	}
	if got := payload["payload_press"]; got != "1" {
		t.Fatalf("payload_press = %#v, want %q", got, "1")
	}
	if got := payload["device_class"]; got != "restart" {
		t.Fatalf("device_class = %#v, want %q", got, "restart")
	}
	if _, ok := payload["state_topic"]; ok {
		t.Fatal("button payload should not define state_topic")
	}
}

func TestWritableDiscoveryPayloadSkipsButtonClassWhenUnset(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		MQTT: config.MQTTConfig{
			TopicPrefix: "srne/srne-main",
		},
	}
	dev := config.DeviceConfig{ID: "srne_main", Name: "srne-main", TopicPrefix: "srne/srne-main"}
	reg := registers.Register{
		ID:        "maintenance_ping",
		Name:      "Maintenance Ping",
		Writable:  true,
		WriteOnly: true,
		Icon:      "mdi:wrench",
		Entity:    "config",
		Enum: map[int64]string{
			1: "Ping",
		},
	}

	payload, component := writableDiscoveryPayload(cfg, dev, buildinfo.Info{Version: "test"}, testInfo, reg)

	if component != "button" {
		t.Fatalf("component = %q, want %q", component, "button")
	}
	if _, ok := payload["device_class"]; ok {
		t.Fatal("button payload should not define device_class when ButtonClass is empty")
	}
}

func TestWritableDiscoveryPayloadUsesSelectForRegularEnum(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		MQTT: config.MQTTConfig{
			TopicPrefix: "srne/srne-main",
		},
	}
	dev := config.DeviceConfig{ID: "srne_main", Name: "srne-main", TopicPrefix: "srne/srne-main"}
	reg := registers.Register{
		ID:       "output_source_priority",
		Name:     "Output Source Priority",
		Writable: true,
		Icon:     "mdi:home-switch-outline",
		Entity:   "config",
		Enum: map[int64]string{
			0: "Solar",
			1: "Utility",
		},
	}

	payload, component := writableDiscoveryPayload(cfg, dev, buildinfo.Info{Version: "test"}, testInfo, reg)

	if component != "select" {
		t.Fatalf("component = %q, want %q", component, "select")
	}
	if got := payload["state_topic"]; got != "srne/srne-main/state/output_source_priority" {
		t.Fatalf("state_topic = %#v, want %q", got, "srne/srne-main/state/output_source_priority")
	}
}

func TestWritableDiscoveryPayloadUsesTextForPackedTime(t *testing.T) {
	t.Parallel()

	cfg := config.Config{MQTT: config.MQTTConfig{TopicPrefix: "srne/srne-main"}}
	dev := config.DeviceConfig{ID: "srne_main", Name: "srne-main", TopicPrefix: "srne/srne-main"}
	reg := registers.Register{
		ID:       "timed_charge_slot_1_start",
		Name:     "Timed Utility Charge Slot 1 Start",
		Type:     registers.TypePackedTime,
		Writable: true,
		Entity:   "config",
	}

	payload, component := writableDiscoveryPayload(cfg, dev, buildinfo.Info{Version: "test"}, testInfo, reg)

	if component != "text" {
		t.Fatalf("component = %q, want text", component)
	}
	pattern, ok := payload["pattern"].(string)
	if !ok {
		t.Fatalf("pattern = %#v", payload["pattern"])
	}
	re := regexp.MustCompile(pattern)
	for _, value := range []string{"00:00", "6:05", "06:00", "23:59"} {
		if !re.MatchString(value) {
			t.Errorf("pattern rejects %q", value)
		}
	}
	for _, value := range []string{"24:00", "12:60", "noon", "12:30:00"} {
		if re.MatchString(value) {
			t.Errorf("pattern accepts %q", value)
		}
	}
	for _, key := range []string{"step", "unit_of_measurement"} {
		if _, ok := payload[key]; ok {
			t.Errorf("text payload has number key %q", key)
		}
	}
}

func TestSPIProfileRemovesHESPGridDiscovery(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		MQTT: config.MQTTConfig{
			DiscoveryPrefix: "homeassistant",
		},
	}
	dev := config.DeviceConfig{ID: "srne-002", Name: "srne-002", Profile: "spi_h3p"}

	got := staleDiscoveryTopics(cfg, dev, mustDriver(t, dev.Profile), buildinfo.Info{})
	want := map[string]bool{
		"homeassistant/sensor/srne-002/grid_operating_mode/config":         true,
		"homeassistant/select/srne-002/grid_operating_mode_control/config": true,
		"homeassistant/sensor/srne-002/on_grid_max_power/config":           true,
		"homeassistant/number/srne-002/on_grid_max_power_control/config":   true,
		"homeassistant/sensor/srne-002/zero_export_power/config":           true,
		"homeassistant/number/srne-002/zero_export_power_control/config":   true,
	}

	if len(got) != len(want) {
		t.Fatalf("stale topic count = %d, want %d: %#v", len(got), len(want), got)
	}
	for _, topic := range got {
		if !want[topic] {
			t.Fatalf("unexpected stale topic %q", topic)
		}
	}
}

func TestHESPProfileKeepsGridDiscovery(t *testing.T) {
	t.Parallel()

	cfg := config.Config{}
	dev := config.DeviceConfig{ID: "srne-hesp", Name: "srne-hesp", Profile: "hesp_sh3"}

	if got := staleDiscoveryTopics(cfg, dev, mustDriver(t, dev.Profile), buildinfo.Info{}); len(got) != 0 {
		t.Fatalf("HESP stale topics = %#v, want none", got)
	}
}

func TestStormChargeDiscoveryPublishesHAControlsAndPowerSensor(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "srne/srne-002"
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	client := &recordingClient{}
	service := &Service{
		build:         buildinfo.Info{Version: "test"},
		client:        client,
		lastPublished: make(map[string]string),
	}

	published := map[string]struct{}{}
	if err := service.publishStormChargeDiscovery(cfg, device("srne_002", "srne-002"), testInfo, published); err != nil {
		t.Fatalf("publishStormChargeDiscovery() error = %v", err)
	}

	wantTopics := map[string]bool{
		"homeassistant/switch/srne_002/storm_charge/config":                 false,
		"homeassistant/number/srne_002/storm_charge_target_soc/config":      false,
		"homeassistant/number/srne_002/storm_charge_max_current/config":     false,
		"homeassistant/number/srne_002/storm_charge_timeout_minutes/config": false,
		"homeassistant/sensor/srne_002/storm_charge_estimated_power/config": false,
	}
	for _, published := range client.publishes {
		if _, ok := wantTopics[published.topic]; !ok {
			continue
		}
		wantTopics[published.topic] = true
		var payload map[string]any
		if err := json.Unmarshal([]byte(published.payload), &payload); err != nil {
			t.Fatalf("decode %s payload: %v", published.topic, err)
		}
		if payload["availability_topic"] != "srne/srne-002/availability" {
			t.Fatalf("%s availability topic = %#v", published.topic, payload["availability_topic"])
		}
		if published.topic == "homeassistant/switch/srne_002/storm_charge/config" &&
			payload["command_topic"] != "srne/srne-002/srne_002/command/storm_charge" {
			t.Fatalf("storm charge command topic = %#v", payload["command_topic"])
		}
	}
	for topic, found := range wantTopics {
		if !found {
			t.Fatalf("discovery topic %s was not published", topic)
		}
		if _, ok := published[topic]; !ok {
			t.Fatalf("discovery topic %s was not recorded as published", topic)
		}
	}
}

func TestClearStormChargeDiscoveryRemovesAllEntities(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	client := &recordingClient{}
	service := &Service{client: client, lastPublished: make(map[string]string)}

	if err := service.clearStormChargeDiscovery(cfg, "srne_main"); err != nil {
		t.Fatalf("clearStormChargeDiscovery() error = %v", err)
	}
	if got := len(client.publishes); got != 9 {
		t.Fatalf("cleared discovery topic count = %d, want 9", got)
	}
	for _, published := range client.publishes {
		if published.payload != "" || !published.retained {
			t.Fatalf("clear publish = %#v, want empty retained payload", published)
		}
	}
}

func TestPublishCommandStatePublishesOptimisticState(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Devices: []config.DeviceConfig{{ID: "srne_main", TopicPrefix: "srne/srne-main"}},
		MQTT: config.MQTTConfig{
			TopicPrefix: "srne",
			Retain:      true,
		},
	}
	reg := registers.Register{
		ID:       "charger_source_priority",
		Name:     "Charger Source Priority",
		Writable: true,
		Count:    1,
		Type:     registers.TypeUint16,
		Group:    registers.GroupSlow,
		Enum: map[int64]string{
			0: "PV Priority",
			1: "Utility Priority",
			2: "Hybrid",
			3: "PV Only",
		},
	}

	fakeClient := &recordingClient{}
	service := &Service{
		state:         state.New(),
		client:        fakeClient,
		lastPublished: make(map[string]string),
	}

	if err := service.publishCommandState(cfg, "srne_main", reg, "Utility Priority"); err != nil {
		t.Fatalf("publishCommandState() error = %v", err)
	}

	if len(fakeClient.publishes) != 1 {
		t.Fatalf("publish count = %d, want 1", len(fakeClient.publishes))
	}
	got := fakeClient.publishes[0]
	if got.topic != "srne/srne-main/state/charger_source_priority" {
		t.Fatalf("topic = %q", got.topic)
	}
	if got.payload != "Utility Priority" {
		t.Fatalf("payload = %q", got.payload)
	}
}

func TestResetClientClearsStuckClient(t *testing.T) {
	t.Parallel()

	fakeClient := &recordingClient{}
	service := &Service{
		client:        fakeClient,
		key:           "mqtt-key",
		discoveryKey:  "discovery-key",
		lastPublished: map[string]string{"topic": "payload"},
	}

	service.resetClient("test reset", fakeClient)

	if service.client != nil {
		t.Fatal("client should be cleared")
	}
	if service.key != "" {
		t.Fatalf("key = %q, want empty", service.key)
	}
	if service.discoveryKey != "" {
		t.Fatalf("discoveryKey = %q, want empty", service.discoveryKey)
	}
	if len(service.lastPublished) != 0 {
		t.Fatalf("lastPublished length = %d, want 0", len(service.lastPublished))
	}
	if service.unhealthySince.IsZero() {
		t.Fatal("unhealthySince should be set after reset")
	}
	if fakeClient.disconnects != 1 {
		t.Fatalf("disconnects = %d, want 1", fakeClient.disconnects)
	}
}

func TestMarkUnhealthyKeepsFirstFailureTime(t *testing.T) {
	t.Parallel()

	service := &Service{}
	first := time.Date(2026, time.April, 21, 6, 0, 0, 0, time.UTC)
	second := first.Add(3 * time.Minute)

	if got := service.markUnhealthy(first); got != 0 {
		t.Fatalf("first mark duration = %s, want 0", got)
	}
	if got := service.markUnhealthy(second); got != 3*time.Minute {
		t.Fatalf("second mark duration = %s, want 3m", got)
	}

	service.markHealthy()
	if !service.unhealthySince.IsZero() {
		t.Fatal("unhealthySince should be cleared after markHealthy")
	}
}

type publishedMessage struct {
	topic    string
	payload  string
	retained bool
}

type recordingClient struct {
	mu          sync.Mutex
	publishes   []publishedMessage
	disconnects int
}

func (c *recordingClient) IsConnected() bool      { return true }
func (c *recordingClient) IsConnectionOpen() bool { return true }
func (c *recordingClient) Connect() paho.Token    { return immediateToken{} }

func (c *recordingClient) Disconnect(uint) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.disconnects++
}

func (c *recordingClient) Publish(topic string, qos byte, retained bool, payload interface{}) paho.Token {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.publishes = append(c.publishes, publishedMessage{
		topic:    topic,
		payload:  payload.(string),
		retained: retained,
	})
	return immediateToken{}
}

func (c *recordingClient) Subscribe(string, byte, paho.MessageHandler) paho.Token {
	return immediateToken{}
}

func (c *recordingClient) SubscribeMultiple(map[string]byte, paho.MessageHandler) paho.Token {
	return immediateToken{}
}

func (c *recordingClient) Unsubscribe(...string) paho.Token     { return immediateToken{} }
func (c *recordingClient) AddRoute(string, paho.MessageHandler) {}
func (c *recordingClient) OptionsReader() paho.ClientOptionsReader {
	return paho.ClientOptionsReader{}
}

type immediateToken struct{}

func (immediateToken) Wait() bool                     { return true }
func (immediateToken) WaitTimeout(time.Duration) bool { return true }
func (immediateToken) Done() <-chan struct{}          { ch := make(chan struct{}); close(ch); return ch }
func (immediateToken) Error() error                   { return nil }

func TestPublishDiscoveryRemovesPointsDroppedFromCatalog(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.Devices = []config.DeviceConfig{device("srne_main", "srne-main")}
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	client := &recordingClient{}
	provider := &fakeProvider{cfg: cfg, drivers: map[string]driver.Driver{"srne_main": mustDriver(t, "asp")}}
	service := &Service{provider: provider, build: buildinfo.Info{Version: "test"}, client: client, lastPublished: make(map[string]string)}

	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	provider.drivers["srne_main"] = mustDriver(t, "spi_h3p")
	client.publishes = nil
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}

	last := map[string]string{}
	for _, message := range client.publishes {
		last[message.topic] = message.payload
	}
	// grid_voltage exists only on the single-phase ASP profile.
	if payload, ok := last["homeassistant/sensor/srne_main/grid_voltage/config"]; !ok || payload != "" {
		t.Fatalf("grid_voltage discovery = %q (published %v), want it cleared", payload, ok)
	}
	if payload := last["homeassistant/sensor/srne_main/pv1_voltage/config"]; payload == "" {
		t.Fatal("pv1_voltage discovery was not published")
	}
	if payload := last["homeassistant/sensor/srne_main/battery_soc/config"]; payload == "" {
		t.Fatal("battery_soc discovery was cleared")
	}
}

func TestPublishDiscoveryPublishesEachDeviceSeparately(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "solargo"
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	cfg.Devices = []config.DeviceConfig{device("inv1", "Inverter 1"), device("inv2", "Inverter 2")}
	client := &recordingClient{}
	// Both offer storm charge; only the storm device publishes it.
	provider := &fakeProvider{cfg: cfg, storm: "inv1", drivers: map[string]driver.Driver{
		"inv1": mustDriver(t, "spi_h3p"),
		"inv2": mustDriver(t, "spi_h3p"),
	}}
	service := &Service{provider: provider, build: buildinfo.Info{Version: "test"}, client: client, lastPublished: make(map[string]string)}

	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	last := map[string]map[string]any{}
	for _, message := range client.publishes {
		var payload map[string]any
		if message.payload != "" {
			if err := json.Unmarshal([]byte(message.payload), &payload); err != nil {
				t.Fatalf("decode %s: %v", message.topic, err)
			}
		}
		last[message.topic] = payload
	}

	for _, id := range []string{"inv1", "inv2"} {
		payload := last["homeassistant/sensor/"+id+"/battery_soc/config"]
		if payload == nil {
			t.Fatalf("%s battery_soc discovery was not published", id)
		}
		if got := payload["state_topic"]; got != "solargo/"+id+"/state/battery_soc" {
			t.Fatalf("%s state topic = %#v", id, got)
		}
		if got := payload["unique_id"]; got != id+"_battery_soc" {
			t.Fatalf("%s unique_id = %#v", id, got)
		}
		if got := payload["availability_topic"]; got != "solargo/availability" {
			t.Fatalf("%s availability topic = %#v", id, got)
		}
		deviceInfo := payload["device"].(map[string]any)
		if ids := deviceInfo["identifiers"].([]any); len(ids) != 1 || ids[0] != id {
			t.Fatalf("%s identifiers = %#v", id, ids)
		}
	}
	if last["homeassistant/switch/inv1/storm_charge/config"] == nil {
		t.Fatal("storm charge was not published on the storm device")
	}
	if payload, ok := last["homeassistant/switch/inv2/storm_charge/config"]; !ok || payload != nil {
		t.Fatalf("storm charge on the second device = %#v, want it cleared", payload)
	}

	// Removing a device removes its entities.
	cfg.Devices = cfg.Devices[:1]
	provider.cfg = cfg
	client.publishes = nil
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	cleared := map[string]bool{}
	for _, message := range client.publishes {
		if message.payload == "" {
			cleared[message.topic] = true
		}
	}
	if !cleared["homeassistant/sensor/inv2/battery_soc/config"] {
		t.Fatal("entities of the removed device were not cleared")
	}
	if cleared["homeassistant/sensor/inv1/battery_soc/config"] {
		t.Fatal("entities of the remaining device were cleared")
	}
}

func TestPublishTelemetryUsesDeviceTopics(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "solargo"
	legacy := device("srne_main", "srne-main")
	legacy.TopicPrefix = "srne/srne-main"
	cfg.Devices = []config.DeviceConfig{legacy, device("meter", "Meter")}
	value := func(id, rendered string) registers.DecodedValue {
		return registers.DecodedValue{ID: id, Rendered: rendered}
	}
	provider := &fakeProvider{cfg: cfg, snapshots: map[string]state.Snapshot{
		"srne_main": {Telemetry: []registers.DecodedValue{value("battery_soc", "80")}},
		"meter":     {Telemetry: []registers.DecodedValue{value("grid_power", "120")}},
	}}
	client := &recordingClient{}
	service := &Service{provider: provider, client: client, lastPublished: make(map[string]string)}

	if err := service.publishTelemetry(cfg); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, message := range client.publishes {
		got[message.topic] = message.payload
	}
	if got["srne/srne-main/state/battery_soc"] != "80" || got["solargo/meter/state/grid_power"] != "120" || len(got) != 2 {
		t.Fatalf("published telemetry = %#v", got)
	}
}
