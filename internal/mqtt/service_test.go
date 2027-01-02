// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package mqtt

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/gorbyo/heliodash/internal/batterygroup"
	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/inverterclock"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
	"github.com/gorbyo/heliodash/internal/stormcharge"
	"github.com/gorbyo/heliodash/internal/supervisor"
)

var testInfo = driver.Info{Manufacturer: "SRNE", Model: "SRNE Inverter"}

func mustDriver(t *testing.T, profile string) driver.Driver {
	t.Helper()
	drv, err := modbusprofile.OpenDevice("srne/" + profile)
	if err != nil {
		t.Fatalf("OpenDevice(%q) error = %v", profile, err)
	}
	return drv
}

// fakeProvider serves drivers and telemetry per device.
type fakeProvider struct {
	cfg       config.Config
	drivers   map[string]driver.Driver
	snapshots map[string]state.Snapshot
	storm     string
	system    []registers.DecodedValue
	writes    []string
	synced    []string
	// online says which devices answer; one left out is not known.
	online map[string]bool
}

func (p *fakeProvider) GetConfig() config.Config                  { return p.cfg }
func (p *fakeProvider) DeviceDriver(id string) driver.Driver      { return p.drivers[id] }
func (p *fakeProvider) StormDeviceID() string                     { return p.storm }
func (p *fakeProvider) SystemTelemetry() []registers.DecodedValue { return p.system }
func (p *fakeProvider) GetStormChargeStatus() stormcharge.Status  { return stormcharge.Status{} }
func (p *fakeProvider) UpdateStormChargeSettings(stormcharge.Settings) error {
	return nil
}
func (p *fakeProvider) StartStormCharge(stormcharge.Settings) error { return nil }
func (p *fakeProvider) CancelStormCharge() error                    { return nil }
func (p *fakeProvider) UpdateChargePlans(update func(*config.StormChargeConfig)) error {
	cfg := p.cfg
	update(&cfg.StormCharge)
	if err := cfg.Validate(); err != nil {
		return err
	}
	p.cfg = cfg
	return nil
}
func (p *fakeProvider) SyncInverterClock(deviceID string) (inverterclock.DateTime, error) {
	p.synced = append(p.synced, deviceID)
	return inverterclock.DateTime{}, nil
}
func (p *fakeProvider) DeviceSnapshot(id string) (state.Snapshot, bool) {
	snapshot, ok := p.snapshots[id]
	return snapshot, ok
}
func (p *fakeProvider) DeviceOnline(id string) (bool, bool) {
	online, known := p.online[id]
	return online, known
}
func (p *fakeProvider) WriteRegister(deviceID, id string, value any) error {
	p.writes = append(p.writes, deviceID+"/"+id)
	return nil
}

// device returns a device configuration for discovery tests.
func device(id, name string) config.DeviceConfig {
	return config.DeviceConfig{ID: id, Name: name, Bus: "main", SlaveID: 1, Profile: "srne/asp"}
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

func TestWritableDiscoveryPayloadOffersInputStep(t *testing.T) {
	t.Parallel()

	cfg := config.Config{MQTT: config.MQTTConfig{TopicPrefix: "srne/srne-main"}}
	dev := config.DeviceConfig{ID: "srne_main", Name: "srne-main", TopicPrefix: "srne/srne-main"}
	reg := registers.Register{
		ID:        "mains_charge_current_limit",
		Name:      "Mains Charge Current Limit",
		Type:      registers.TypeUint16,
		Unit:      "A",
		Writable:  true,
		Entity:    "config",
		WriteMin:  5,
		WriteMax:  120,
		WriteStep: 0.1,
		InputStep: 5,
	}

	payload, component := writableDiscoveryPayload(cfg, dev, buildinfo.Info{Version: "test"}, testInfo, reg)
	if component != "number" || payload["step"] != 5.0 {
		t.Fatalf("component = %q, step = %#v; want number with step 5", component, payload["step"])
	}

	reg.InputStep = 0
	payload, _ = writableDiscoveryPayload(cfg, dev, buildinfo.Info{Version: "test"}, testInfo, reg)
	if payload["step"] != 0.1 {
		t.Fatalf("step without an input step = %#v, want the write step 0.1", payload["step"])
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
	if got, want := len(client.publishes), 9+len(planEntities); got != want {
		t.Fatalf("cleared discovery topic count = %d, want %d", got, want)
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
	mu            sync.Mutex
	publishes     []publishedMessage
	disconnects   int
	subscriptions map[string]byte
	handler       paho.MessageHandler
}

func (c *recordingClient) IsConnected() bool      { return true }
func (c *recordingClient) IsConnectionOpen() bool { return true }
func (c *recordingClient) Connect() paho.Token    { return immediateToken{} }

func (c *recordingClient) Disconnect(uint) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.disconnects++
}

func (c *recordingClient) Publish(topic string, qos byte, retained bool, payload any) paho.Token {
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

func (c *recordingClient) SubscribeMultiple(filters map[string]byte, handler paho.MessageHandler) paho.Token {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.subscriptions = filters
	c.handler = handler
	return immediateToken{}
}

// countPublished counts the messages published on topics with prefix.
func (c *recordingClient) countPublished(prefix string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, message := range c.publishes {
		if strings.HasPrefix(message.topic, prefix) {
			n++
		}
	}
	return n
}

// fakeMessage is a received MQTT message.
type fakeMessage struct {
	topic   string
	payload string
}

func (m fakeMessage) Duplicate() bool   { return false }
func (m fakeMessage) Qos() byte         { return 0 }
func (m fakeMessage) Retained() bool    { return false }
func (m fakeMessage) Topic() string     { return m.topic }
func (m fakeMessage) MessageID() uint16 { return 0 }
func (m fakeMessage) Payload() []byte   { return []byte(m.payload) }
func (m fakeMessage) Ack()              {}

func TestHomeAssistantBirthRepublishesDiscovery(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.Broker = "tcp://broker:1883"
	cfg.MQTT.TopicPrefix = "heliodash"
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	cfg.Devices = []config.DeviceConfig{device("inv1", "Inverter 1")}
	provider := &fakeProvider{cfg: cfg, drivers: map[string]driver.Driver{"inv1": mustDriver(t, "asp_sh3")},
		snapshots: map[string]state.Snapshot{"inv1": {Telemetry: []registers.DecodedValue{{ID: "battery_soc", Rendered: "80"}}}}}
	client := &recordingClient{}
	service := &Service{provider: provider, state: state.New(), build: buildinfo.Info{Version: "test"},
		client: client, key: mqttKey(cfg), lastPublished: make(map[string]string)}

	if err := service.subscribeCommands(client, cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := client.subscriptions["homeassistant/status"]; !ok {
		t.Fatalf("subscriptions = %v, want homeassistant/status", client.subscriptions)
	}

	discovery := "homeassistant/"
	batterySOC := "heliodash/inv1/state/battery_soc"
	service.sync()
	first := client.countPublished(discovery)
	if first == 0 || client.countPublished(batterySOC) != 1 {
		t.Fatalf("first sync published %d discovery and %d state messages", first, client.countPublished(batterySOC))
	}
	service.sync()
	if got := client.countPublished(discovery); got != first {
		t.Fatalf("discovery republished without a reason: %d, want %d", got, first)
	}

	client.handler(client, fakeMessage{topic: "homeassistant/status", payload: "offline"})
	service.sync()
	if got := client.countPublished(discovery); got != first {
		t.Fatalf("discovery republished on offline: %d, want %d", got, first)
	}

	client.handler(client, fakeMessage{topic: "homeassistant/status", payload: "online"})
	service.sync()
	if got := client.countPublished(discovery); got != 2*first {
		t.Fatalf("discovery after birth = %d, want %d", got, 2*first)
	}
	if got := client.countPublished(batterySOC); got != 2 {
		t.Fatalf("state after birth published %d times, want 2", got)
	}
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
	provider.drivers["srne_main"] = mustDriver(t, "asp_sh3")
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

func TestSensorDiscoveryUsesOnlyCategoriesHomeAssistantAccepts(t *testing.T) {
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
	for topic, payload := range last {
		if !strings.HasPrefix(topic, "homeassistant/sensor/") || payload == nil {
			continue
		}
		if category, ok := payload["entity_category"]; ok && category != "diagnostic" {
			t.Errorf("%s: entity_category %v; Home Assistant drops a sensor with it", topic, category)
		}
	}
	// A time slot is a setting: its sensor has no category, its control
	// keeps "config".
	sensor := last["homeassistant/sensor/srne_main/timed_charge_slot_1_start/config"]
	if sensor == nil {
		t.Fatal("timed_charge_slot_1_start sensor was not published")
	}
	control := last["homeassistant/text/srne_main/timed_charge_slot_1_start_control/config"]
	if control == nil || control["entity_category"] != "config" {
		t.Fatalf("timed_charge_slot_1_start control = %#v, want entity_category config", control)
	}
}

func TestPublishDiscoveryPublishesEachDeviceSeparately(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "heliodash"
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	cfg.Devices = []config.DeviceConfig{device("inv1", "Inverter 1"), device("inv2", "Inverter 2")}
	client := &recordingClient{}
	// Both offer storm charge; only the storm device publishes it.
	provider := &fakeProvider{cfg: cfg, storm: "inv1", drivers: map[string]driver.Driver{
		"inv1": mustDriver(t, "asp_sh3"),
		"inv2": mustDriver(t, "asp_sh3"),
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
		if got := payload["state_topic"]; got != "heliodash/"+id+"/state/battery_soc" {
			t.Fatalf("%s state topic = %#v", id, got)
		}
		if got := payload["unique_id"]; got != id+"_battery_soc" {
			t.Fatalf("%s unique_id = %#v", id, got)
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
	cfg.MQTT.TopicPrefix = "heliodash"
	inverter := device("srne_main", "srne-main")
	inverter.TopicPrefix = "srne/srne-main"
	cfg.Devices = []config.DeviceConfig{inverter, device("meter", "Meter")}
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
	if got["srne/srne-main/state/battery_soc"] != "80" || got["heliodash/meter/state/grid_power"] != "120" || len(got) != 2 {
		t.Fatalf("published telemetry = %#v", got)
	}
}

func TestClockSyncButtonOnDevicesWithAClock(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.TopicPrefix = "heliodash"
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	cfg.Devices = []config.DeviceConfig{device("inv1", "Inverter 1")}
	client := &recordingClient{}
	provider := &fakeProvider{cfg: cfg, drivers: map[string]driver.Driver{"inv1": mustDriver(t, "asp")}}
	service := &Service{provider: provider, build: buildinfo.Info{Version: "test"}, client: client, lastPublished: make(map[string]string)}

	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	var button map[string]any
	for _, message := range client.publishes {
		if message.topic == "homeassistant/button/inv1/sync_inverter_clock/config" && message.payload != "" {
			if err := json.Unmarshal([]byte(message.payload), &button); err != nil {
				t.Fatal(err)
			}
		}
	}
	if button == nil {
		t.Fatal("the clock sync button was not published")
	}
	if got := button["command_topic"]; got != "heliodash/inv1/command/sync_inverter_clock" {
		t.Fatalf("command topic = %#v", got)
	}
	if got := button["entity_category"]; got != "config" {
		t.Fatalf("entity_category = %#v", got)
	}

	service.handleClockSync("inv1")
	if len(provider.synced) != 1 || provider.synced[0] != "inv1" {
		t.Fatalf("synced = %v, want [inv1]", provider.synced)
	}
}

func TestPanelOnlyPointsGetNoControl(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	cfg.Devices = []config.DeviceConfig{device("inv1", "Inverter 1")}
	client := &recordingClient{}
	provider := &fakeProvider{cfg: cfg, drivers: map[string]driver.Driver{"inv1": mustDriver(t, "asp")}}
	service := &Service{provider: provider, build: buildinfo.Info{Version: "test"}, client: client, lastPublished: make(map[string]string)}

	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	cleared := false
	for _, message := range client.publishes {
		if !strings.Contains(message.topic, "reset_machine") {
			continue
		}
		if message.topic != "homeassistant/button/inv1/reset_machine_control/config" || message.payload != "" {
			t.Fatalf("reset_machine: %s = %q, want only its control cleared", message.topic, message.payload)
		}
		cleared = true
	}
	if !cleared {
		t.Fatal("the reset_machine control was not cleared")
	}
}

func TestInformationModePublishesOnlyCanonicalSensors(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.Devices = []config.DeviceConfig{device("srne_main", "srne-main")}
	cfg.MQTT.DiscoveryPrefix = "homeassistant"
	drv := mustDriver(t, "asp")
	client := &recordingClient{}
	provider := &fakeProvider{cfg: cfg, drivers: map[string]driver.Driver{"srne_main": drv}}
	service := &Service{provider: provider, build: buildinfo.Info{Version: "test"}, client: client, lastPublished: make(map[string]string)}
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}

	cfg.Mode = config.ModeInformation
	client.publishes = nil
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	canonical := map[string]bool{}
	for _, reg := range drv.Catalog() {
		if reg.Canonical != "" {
			canonical[reg.ID] = true
		}
	}
	last := map[string]string{}
	for _, message := range client.publishes {
		last[message.topic] = message.payload
	}
	kept, cleared := 0, 0
	for topic, payload := range last {
		if payload == "" {
			cleared++
			continue
		}
		parts := strings.Split(topic, "/")
		if parts[1] != "sensor" || !canonical[parts[3]] {
			t.Errorf("information mode published %s", topic)
		}
		kept++
	}
	if kept == 0 || cleared == 0 {
		t.Fatalf("kept %d and cleared %d entities", kept, cleared)
	}
	if last["homeassistant/sensor/srne_main/battery_soc/config"] == "" {
		t.Fatal("battery_soc was not published")
	}
}

type fakeBrokerSource struct {
	broker supervisor.MQTT
	err    error
}

func (f fakeBrokerSource) Get() (supervisor.MQTT, error) { return f.broker, f.err }
func (fakeBrokerSource) Forget()                         {}

func TestHomeAssistantBrokerFillsOnlyAnEmptyBroker(t *testing.T) {
	s := &Service{}
	s.UseHomeAssistantBroker(fakeBrokerSource{broker: supervisor.MQTT{Broker: "tcp://core-mosquitto:1883", Username: "u", Password: "p"}})

	var cfg config.Config
	got, used := s.withHomeAssistantBroker(cfg)
	if !used || got.MQTT.Broker != "tcp://core-mosquitto:1883" || got.MQTT.Username != "u" || got.MQTT.Password != "p" {
		t.Fatalf("empty broker: used=%t mqtt=%+v", used, got.MQTT)
	}

	cfg.MQTT.Broker = "tcp://mine:1883"
	got, used = s.withHomeAssistantBroker(cfg)
	if used || got.MQTT.Broker != "tcp://mine:1883" || got.MQTT.Username != "" {
		t.Fatalf("own broker: used=%t mqtt=%+v", used, got.MQTT)
	}
}

func TestHomeAssistantBrokerErrorLeavesTheBrokerEmpty(t *testing.T) {
	s := &Service{}
	s.UseHomeAssistantBroker(fakeBrokerSource{err: supervisor.ErrNoService})
	got, used := s.withHomeAssistantBroker(config.Config{})
	if used || got.MQTT.Broker != "" || s.homeAssistantErr == "" {
		t.Fatalf("used=%t broker=%q err=%q", used, got.MQTT.Broker, s.homeAssistantErr)
	}
}

func TestABatteryInsideAGroupIsNotPublished(t *testing.T) {
	t.Parallel()

	group, pack := device("polo", "Polo"), device("polo_1", "Polo 1")
	values := state.Snapshot{Telemetry: []registers.DecodedValue{{ID: "battery_soc", Rendered: "77"}}}
	provider := &fakeProvider{
		drivers:   map[string]driver.Driver{"polo": mustDriver(t, "asp"), "polo_1": mustDriver(t, "asp")},
		snapshots: map[string]state.Snapshot{"polo": values, "polo_1": values},
		online:    map[string]bool{"polo": true, "polo_1": true},
	}
	client := &recordingClient{}
	service := &Service{provider: provider, client: client, lastPublished: make(map[string]string)}
	sync := func(devices ...config.DeviceConfig) map[string]string {
		cfg := config.Default()
		cfg.MQTT.TopicPrefix, cfg.MQTT.DiscoveryPrefix = "heliodash", "homeassistant"
		cfg.Devices = devices
		provider.cfg = cfg
		client.publishes = nil
		for _, publish := range []func(config.Config) error{
			service.publishDiscovery, service.publishDeviceAvailability, service.publishTelemetry,
		} {
			if err := publish(cfg); err != nil {
				t.Fatal(err)
			}
		}
		last := map[string]string{}
		for _, message := range client.publishes {
			last[message.topic] = message.payload
		}
		return last
	}

	const entity = "homeassistant/sensor/polo_1/battery_soc/config"
	if sync(group, pack)[entity] == "" {
		t.Fatal("a battery of its own is not published")
	}
	// Put into the group, it leaves Home Assistant.
	pack.PartOf = "polo"
	last := sync(group, pack)
	if payload, ok := last[entity]; !ok || payload != "" {
		t.Errorf("%s = %q, want it cleared", entity, payload)
	}
	for topic, payload := range last {
		if strings.Contains(topic, "polo_1") && payload != "" {
			t.Errorf("published %s = %q", topic, payload)
		}
	}
	if last["homeassistant/sensor/polo/battery_soc/config"] == "" {
		t.Error("the group is not published")
	}
}

// TestAComputedGroupIsPublishedForItsBatteries: Home Assistant gets the same
// entities as of a group that its BMS reports, and none of the batteries.
func TestAComputedGroupIsPublishedForItsBatteries(t *testing.T) {
	t.Parallel()

	battery, err := modbusprofile.OpenDevice("seplos/bms_v3_listen")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.MQTT.TopicPrefix, cfg.MQTT.DiscoveryPrefix = "heliodash", "homeassistant"
	cfg.Devices = []config.DeviceConfig{
		{ID: "seplos", Name: "Seplos", Profile: config.BatteryGroupProfile},
		{ID: "seplos_1", Name: "Seplos 1", PartOf: "seplos"}, {ID: "seplos_2", Name: "Seplos 2", PartOf: "seplos"},
	}
	client := &recordingClient{}
	service := &Service{client: client, lastPublished: map[string]string{}, provider: &fakeProvider{cfg: cfg,
		drivers: map[string]driver.Driver{"seplos": batterygroup.New(battery), "seplos_1": battery, "seplos_2": battery}}}
	if err := service.publishDiscovery(cfg); err != nil {
		t.Fatal(err)
	}
	last := lastPublishes(client)
	for _, id := range []string{"battery_soc", "battery_current", "battery_power", "battery_remaining_capacity", "charge_current_limit", "cell_voltage_max", "cell_temperature_min"} {
		if last["homeassistant/sensor/seplos/"+id+"/config"] == "" {
			t.Errorf("%s of the group is not published", id)
		}
	}
	for topic, payload := range last {
		if payload != "" && (strings.Contains(topic, "seplos_1") || strings.Contains(topic, "seplos_2")) {
			t.Errorf("%s is published", topic)
		}
	}
}
