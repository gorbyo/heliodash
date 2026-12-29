// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package mqtt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/inverterclock"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
	"github.com/gorbyo/heliodash/internal/stormcharge"
	"github.com/gorbyo/heliodash/internal/supervisor"
)

type ConfigProvider interface {
	GetConfig() config.Config
	DeviceDriver(id string) driver.Driver
	DeviceSnapshot(id string) (state.Snapshot, bool)
	// DeviceOnline reports whether a device answers, and whether that is
	// known yet.
	DeviceOnline(id string) (online, known bool)
	// StormDeviceID names the device whose entities carry storm charge.
	StormDeviceID() string
	// SystemTelemetry returns the canonical metrics combined across devices.
	SystemTelemetry() []registers.DecodedValue
	WriteRegister(deviceID, id string, value any) error
	GetStormChargeStatus() stormcharge.Status
	UpdateStormChargeSettings(stormcharge.Settings) error
	StartStormCharge(stormcharge.Settings) error
	CancelStormCharge() error
	// UpdateChargePlans changes the night and before-outage charge plans.
	UpdateChargePlans(update func(*config.StormChargeConfig)) error
	// SyncInverterClock sets a device's clock to HelioDash's local time.
	SyncInverterClock(deviceID string) (inverterclock.DateTime, error)
}

// syncClockObjectID names the button that sets a device's clock.
const syncClockObjectID = "sync_inverter_clock"

type Service struct {
	provider ConfigProvider
	// homeAssistant offers the broker of Home Assistant's MQTT add-on when
	// HelioDash runs as an add-on and its config names no broker.
	homeAssistant BrokerSource
	// homeAssistantErr is the last error of homeAssistant, logged once.
	homeAssistantErr string
	// state receives the MQTT service status.
	state *state.Store
	build buildinfo.Info

	mu            sync.Mutex
	key           string
	client        paho.Client
	discoveryKey  string
	lastPublished map[string]string
	// discovered holds the point discovery and device availability topics published with a config
	// since the process started, so that points dropped from a catalog, or
	// devices dropped from the configuration, can be removed from Home
	// Assistant.
	discovered     map[string]struct{}
	unhealthySince time.Time
	// rediscover is set when Home Assistant announces that it is online, so
	// that the next sync publishes discovery and every state again.
	rediscover atomic.Bool
	// noteEvents are the types of the notifications, and notes those not
	// yet published.
	noteEvents []string
	notes      []notify.Message
}

const mqttClientResetAfter = 2 * time.Minute

// BrokerSource offers a broker that the configuration leaves out, such as the
// Supervisor's MQTT service in a Home Assistant add-on.
type BrokerSource interface {
	Get() (supervisor.MQTT, error)
	// Forget drops a cached broker, so that the next Get asks again.
	Forget()
}

// UseHomeAssistantBroker makes the service connect to source's broker while
// the configuration's broker is empty. Call it before Run.
func (s *Service) UseHomeAssistantBroker(source BrokerSource) {
	s.homeAssistant = source
}

// withHomeAssistantBroker fills an empty broker from homeAssistant. It only
// changes this copy of the configuration: the config file keeps its empty
// broker, so new credentials of the add-on are picked up on their own.
func (s *Service) withHomeAssistantBroker(cfg config.Config) (config.Config, bool) {
	if s.homeAssistant == nil || strings.TrimSpace(cfg.MQTT.Broker) != "" {
		return cfg, false
	}
	broker, err := s.homeAssistant.Get()
	if err != nil {
		if msg := err.Error(); msg != s.homeAssistantErr {
			s.homeAssistantErr = msg
			log.Printf("mqtt broker from home assistant: %v", err)
		}
		return cfg, false
	}
	if s.homeAssistantErr != "" {
		s.homeAssistantErr = ""
		log.Printf("mqtt broker from home assistant: %s", broker.Broker)
	}
	cfg.MQTT.Broker = broker.Broker
	cfg.MQTT.Username = broker.Username
	cfg.MQTT.Password = broker.Password
	return cfg, true
}

func NewService(provider ConfigProvider, runtimeState *state.Store, build buildinfo.Info) *Service {
	return &Service{
		provider:      provider,
		state:         runtimeState,
		build:         build,
		lastPublished: make(map[string]string),
	}
}

func (s *Service) Run(ctx context.Context) error {
	s.state.SetServiceStatus("mqtt", "starting", false, "", time.Time{})

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	s.sync()

	for {
		select {
		case <-ctx.Done():
			s.disconnect()
			return nil
		case <-ticker.C:
			s.sync()
		}
	}
}

func (s *Service) sync() {
	cfg, fromHomeAssistant := s.withHomeAssistantBroker(s.provider.GetConfig())
	if strings.TrimSpace(cfg.MQTT.Broker) == "" {
		s.disconnect()
		detail := "mqtt broker is empty"
		if s.homeAssistantErr != "" {
			detail = "mqtt broker is empty and home assistant offers none: " + s.homeAssistantErr
		}
		s.state.SetServiceStatus("mqtt", "disabled", false, detail, time.Time{})
		return
	}

	client := s.ensureClient(cfg)
	if client == nil {
		if fromHomeAssistant {
			// The add-on may have new credentials.
			s.homeAssistant.Forget()
		}
		return
	}

	if !client.IsConnectionOpen() {
		stalledFor := s.markUnhealthy(time.Now().UTC())
		if stalledFor >= mqttClientResetAfter {
			s.resetClient(fmt.Sprintf("connection not open for %s", stalledFor.Round(time.Second)), client)
		}
		s.state.SetServiceStatus("mqtt", "connecting", false, "", time.Time{})
		return
	}

	if err := s.publishAvailability(cfg, "online"); err != nil {
		s.recordError("publish availability", err)
		return
	}
	if err := s.publishDeviceAvailability(cfg); err != nil {
		s.recordError("publish device availability", err)
		return
	}

	if s.rediscover.Swap(false) {
		s.mu.Lock()
		s.discoveryKey = ""
		s.lastPublished = make(map[string]string)
		s.mu.Unlock()
		log.Printf("mqtt republishing discovery: home assistant is online")
	}

	if key := s.discoveryKeyFor(cfg); s.discoveryKey != key {
		if err := s.publishDiscovery(cfg); err != nil {
			s.recordError("publish discovery", err)
			return
		}
		s.discoveryKey = key
	}

	if err := s.publishTelemetry(cfg); err != nil {
		s.recordError("publish telemetry", err)
		return
	}
	if err := s.publishStormCharge(cfg); err != nil {
		s.recordError("publish storm charge", err)
		return
	}
	if err := s.publishNotes(cfg, time.Now()); err != nil {
		s.recordError("publish notifications", err)
		return
	}

	s.markHealthy()
	s.state.SetServiceStatus("mqtt", "connected", true, "", time.Now().UTC())
}

func (s *Service) ensureClient(cfg config.Config) paho.Client {
	key := mqttKey(cfg)

	s.mu.Lock()
	if s.client != nil && s.key == key {
		client := s.client
		s.mu.Unlock()
		return client
	}

	oldClient := s.client
	s.client = nil
	s.key = ""
	s.discoveryKey = ""
	s.lastPublished = make(map[string]string)
	s.unhealthySince = time.Time{}
	s.mu.Unlock()

	if oldClient != nil {
		oldClient.Disconnect(250)
	}

	client := paho.NewClient(s.clientOptions(cfg))

	s.mu.Lock()
	s.client = client
	s.key = key
	s.discoveryKey = ""
	s.lastPublished = make(map[string]string)
	s.unhealthySince = time.Now().UTC()
	s.mu.Unlock()

	token := client.Connect()
	if ok := token.WaitTimeout(5 * time.Second); !ok {
		err := fmt.Errorf("mqtt connect timeout")
		s.state.SetServiceStatus("mqtt", "error", false, err.Error(), time.Time{})
		s.resetClient(err.Error(), client)
		return nil
	}
	if err := token.Error(); err != nil {
		s.state.SetServiceStatus("mqtt", "error", false, err.Error(), time.Time{})
		s.resetClient(fmt.Sprintf("connect failed: %v", err), client)
		return nil
	}

	return client
}

func (s *Service) clientOptions(cfg config.Config) *paho.ClientOptions {
	opts := paho.NewClientOptions().
		AddBroker(cfg.MQTT.Broker).
		SetClientID(cfg.MQTT.ClientID).
		SetAutoReconnect(true).
		SetConnectRetry(false).
		SetConnectTimeout(3*time.Second).
		SetConnectRetryInterval(5*time.Second).
		SetOrderMatters(false).
		SetKeepAlive(30*time.Second).
		SetPingTimeout(10*time.Second).
		SetCleanSession(true).
		// The broker says it for a HelioDash that is gone without a word, as
		// after a power cut; each sync says online again.
		SetWill(availabilityTopic(cfg), "offline", 0, true).
		SetDefaultPublishHandler(func(_ paho.Client, _ paho.Message) {})

	if cfg.MQTT.Username != "" {
		opts.SetUsername(cfg.MQTT.Username)
	}
	if cfg.MQTT.Password != "" {
		opts.SetPassword(cfg.MQTT.Password)
	}

	opts.OnConnect = func(client paho.Client) {
		if err := s.subscribeCommands(client, cfg); err != nil {
			log.Printf("mqtt subscribe failed: %v", err)
			s.state.SetServiceStatus("mqtt", "error", false, err.Error(), time.Time{})
			s.markUnhealthy(time.Now().UTC())
			go s.resetClient(fmt.Sprintf("subscribe failed: %v", err), client)
			return
		}
		s.markHealthy()
		s.state.SetServiceStatus("mqtt", "connected", true, "", time.Now().UTC())
	}
	opts.OnConnectionLost = func(_ paho.Client, err error) {
		s.markUnhealthy(time.Now().UTC())
		s.state.SetServiceStatus("mqtt", "error", false, err.Error(), time.Time{})
	}

	return opts
}

func (s *Service) publishAvailability(cfg config.Config, payload string) error {
	return s.publish(cfg, availabilityTopic(cfg), payload, true)
}

// publishDiscovery publishes the Home Assistant entities of every device and
// removes those of points and devices no longer configured.
func (s *Service) publishDiscovery(cfg config.Config) error {
	published := make(map[string]struct{})
	stormDevice := s.provider.StormDeviceID()
	for _, dev := range cfg.StationDevices() {
		drv := s.provider.DeviceDriver(dev.ID)
		if drv == nil {
			return fmt.Errorf("driver of device %q is not initialized", dev.ID)
		}
		if err := s.publishDeviceDiscovery(cfg, dev, drv, published); err != nil {
			return err
		}
		// Not published here, but cleared with the device.
		published[deviceAvailabilityTopic(cfg, dev)] = struct{}{}
		if err := s.publishClockSyncDiscovery(cfg, dev, drv, published); err != nil {
			return err
		}
		// The information mode offers no control: no storm charge either.
		if cfg.WritesAllowed() && dev.ID == stormDevice && driver.HasFeature(drv, driver.FeatureStormCharge) {
			if err := s.publishStormChargeDiscovery(cfg, dev, drv.Info(), published); err != nil {
				return err
			}
		} else if err := s.clearStormChargeDiscovery(cfg, dev.ID); err != nil {
			return err
		}
	}

	if err := s.publishSystemDiscovery(cfg, published); err != nil {
		return err
	}
	if err := s.publishNoteDiscovery(cfg, published); err != nil {
		return err
	}

	for topic := range s.discovered {
		if _, ok := published[topic]; ok {
			continue
		}
		if err := s.publish(cfg, topic, "", true); err != nil {
			return err
		}
	}
	s.discovered = published
	return nil
}

// publishDeviceDiscovery publishes the entities of one device's points and
// adds their topics to published.
func (s *Service) publishDeviceDiscovery(cfg config.Config, dev config.DeviceConfig, drv driver.Driver, published map[string]struct{}) error {
	deviceID := dev.ID
	prefix := cfg.DeviceTopicPrefix(dev)
	info := drv.Info()
	// The information mode publishes the canonical metrics only: no raw
	// register sensors and no controls. The entities it leaves out are
	// removed with the topics not published.
	full := cfg.WritesAllowed()
	snapshot, _ := s.provider.DeviceSnapshot(deviceID)

	for _, reg := range drv.Catalog() {
		if slices.Contains(snapshot.Absent, reg.ID) {
			continue
		}
		if !full && reg.Canonical == "" {
			continue
		}
		// A write-only point has no state, so it gets only its control.
		if !reg.WriteOnly {
			sensorConfigTopic := discoveryTopic(cfg, "sensor", deviceID, reg.ID)
			payload := map[string]any{
				"name":        reg.Name,
				"unique_id":   fmt.Sprintf("%s_%s", deviceID, reg.ID),
				"state_topic": stateTopic(prefix, reg.ID),
				"icon":        reg.Icon,
				"device":      discoveryDevice(dev, s.build, info),
			}
			setDeviceAvailability(payload, cfg, dev)

			if reg.Unit != "" {
				payload["unit_of_measurement"] = reg.Unit
			}
			if reg.DeviceClass != "" {
				payload["device_class"] = reg.DeviceClass
			}
			if reg.StateClass != "" {
				payload["state_class"] = reg.StateClass
			}
			// Home Assistant accepts only "diagnostic" on a sensor and drops
			// the entity otherwise; a setting's category belongs to its
			// control.
			if reg.EntityCategory == "diagnostic" {
				payload["entity_category"] = reg.EntityCategory
			}

			body, err := json.Marshal(payload)
			if err != nil {
				return err
			}

			if err := s.publish(cfg, sensorConfigTopic, string(body), true); err != nil {
				return err
			}
			published[sensorConfigTopic] = struct{}{}
		}

		if !reg.Writable || !full {
			continue
		}

		controlPayload, component := writableDiscoveryPayload(cfg, dev, s.build, info, reg)
		if reg.PanelOnly {
			// Clear a control an earlier version published.
			if err := s.publish(cfg, discoveryTopic(cfg, component, deviceID, controlObjectID(reg)), "", true); err != nil {
				return err
			}
			continue
		}
		body, err := json.Marshal(controlPayload)
		if err != nil {
			return err
		}

		controlTopic := discoveryTopic(cfg, component, deviceID, controlObjectID(reg))
		if err := s.publish(cfg, controlTopic, string(body), true); err != nil {
			return err
		}
		published[controlTopic] = struct{}{}
	}
	return nil
}

func (s *Service) publishStormChargeDiscovery(cfg config.Config, dev config.DeviceConfig, info driver.Info, published map[string]struct{}) error {
	deviceID := dev.ID
	prefix := cfg.DeviceTopicPrefix(dev)
	device := discoveryDevice(dev, s.build, info)
	entities := []struct {
		component string
		objectID  string
		payload   map[string]any
	}{
		{
			component: "switch",
			objectID:  "storm_charge",
			payload: map[string]any{
				"name": "Storm Charge", "icon": "mdi:weather-lightning",
				"state_topic": stateTopic(prefix, "storm_charge_active"), "command_topic": commandTopic(prefix, "storm_charge"),
				"payload_on": "ON", "payload_off": "OFF", "state_on": "ON", "state_off": "OFF",
				"entity_category": "config",
			},
		},
		{
			component: "number",
			objectID:  "storm_charge_target_soc",
			payload: map[string]any{
				"name": "Storm Charge Target SOC", "icon": "mdi:battery-charging-100",
				"state_topic": stateTopic(prefix, "storm_charge_target_soc"), "command_topic": commandTopic(prefix, "storm_charge_target_soc"),
				"min": 50, "max": 100, "step": 1, "mode": "box", "unit_of_measurement": "%",
				"entity_category": "config",
			},
		},
		{
			component: "number",
			objectID:  "storm_charge_max_current",
			payload: map[string]any{
				"name": "Storm Charge Maximum Current", "icon": "mdi:current-dc",
				"state_topic": stateTopic(prefix, "storm_charge_max_current"), "command_topic": commandTopic(prefix, "storm_charge_max_current"),
				"min": 1, "max": 120, "step": 1, "mode": "box", "unit_of_measurement": "A",
				"device_class": "current", "entity_category": "config",
			},
		},
		{
			component: "number",
			objectID:  "storm_charge_timeout_minutes",
			payload: map[string]any{
				"name": "Storm Charge Timeout", "icon": "mdi:timer-alert-outline",
				"state_topic": stateTopic(prefix, "storm_charge_timeout_minutes"), "command_topic": commandTopic(prefix, "storm_charge_timeout_minutes"),
				"min": 5, "max": 1440, "step": 5, "mode": "box", "unit_of_measurement": "min",
				"entity_category": "config",
			},
		},
		{
			component: "sensor",
			objectID:  "storm_charge_status",
			payload: map[string]any{
				"name": "Storm Charge Status", "icon": "mdi:weather-lightning-rainy", "state_topic": stateTopic(prefix, "storm_charge_status"),
			},
		},
		{
			component: "sensor",
			objectID:  "storm_charge_estimated_power",
			payload: map[string]any{
				"name": "Storm Charge Estimated Power", "icon": "mdi:flash",
				"state_topic": stateTopic(prefix, "storm_charge_estimated_power"), "unit_of_measurement": "W",
				"device_class": "power", "state_class": "measurement",
			},
		},
		{
			component: "sensor",
			objectID:  "storm_charge_deadline",
			payload: map[string]any{
				"name": "Storm Charge Deadline", "icon": "mdi:calendar-clock",
				"state_topic": stateTopic(prefix, "storm_charge_deadline"), "device_class": "timestamp",
			},
		},
		{
			component: "sensor",
			objectID:  "storm_charge_remaining",
			payload: map[string]any{
				"name": "Storm Charge Remaining", "icon": "mdi:timer-sand", "state_topic": stateTopic(prefix, "storm_charge_remaining"),
			},
		},
		{
			component: "sensor",
			objectID:  "storm_charge_reason",
			payload: map[string]any{
				"name": "Storm Charge Last Result", "icon": "mdi:information-outline",
				"state_topic": stateTopic(prefix, "storm_charge_reason"), "entity_category": "diagnostic",
			},
		},
	}

	night, outage := chargePlans(cfg)
	for _, plan := range planEntities {
		if (plan.night && night) || (!plan.night && outage) {
			entities = append(entities, struct {
				component string
				objectID  string
				payload   map[string]any
			}{plan.component, plan.objectID, plan.discovery(prefix)})
		}
	}

	for _, entity := range entities {
		entity.payload["unique_id"] = fmt.Sprintf("%s_%s", deviceID, entity.objectID)
		// HelioDash runs storm charge and knows its state and plans while the
		// inverter is silent, so these go by HelioDash alone.
		entity.payload["availability_topic"] = availabilityTopic(cfg)
		entity.payload["device"] = device
		body, err := json.Marshal(entity.payload)
		if err != nil {
			return err
		}
		topic := discoveryTopic(cfg, entity.component, deviceID, entity.objectID)
		if err := s.publish(cfg, topic, string(body), true); err != nil {
			return err
		}
		published[topic] = struct{}{}
	}
	return nil
}

// publishClockSyncDiscovery publishes the button that sets the clock of a
// device that has one, and clears it on a device that has not.
func (s *Service) publishClockSyncDiscovery(cfg config.Config, dev config.DeviceConfig, drv driver.Driver, published map[string]struct{}) error {
	topic := discoveryTopic(cfg, "button", dev.ID, syncClockObjectID)
	if !driver.HasFeature(drv, driver.FeatureClock) || !cfg.WritesAllowed() {
		return s.publish(cfg, topic, "", true)
	}
	payload := map[string]any{
		"name":            "Sync Inverter Clock",
		"unique_id":       fmt.Sprintf("%s_%s", dev.ID, syncClockObjectID),
		"command_topic":   commandTopic(cfg.DeviceTopicPrefix(dev), syncClockObjectID),
		"payload_press":   "PRESS",
		"icon":            "mdi:clock-check-outline",
		"entity_category": "config",
		"device":          discoveryDevice(dev, s.build, drv.Info()),
	}
	setDeviceAvailability(payload, cfg, dev)
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := s.publish(cfg, topic, string(body), true); err != nil {
		return err
	}
	published[topic] = struct{}{}
	return nil
}

func (s *Service) clearStormChargeDiscovery(cfg config.Config, deviceID string) error {
	for _, entity := range []struct {
		component string
		objectID  string
	}{
		{component: "switch", objectID: "storm_charge"},
		{component: "number", objectID: "storm_charge_target_soc"},
		{component: "number", objectID: "storm_charge_max_current"},
		{component: "number", objectID: "storm_charge_timeout_minutes"},
		{component: "sensor", objectID: "storm_charge_status"},
		{component: "sensor", objectID: "storm_charge_estimated_power"},
		{component: "sensor", objectID: "storm_charge_deadline"},
		{component: "sensor", objectID: "storm_charge_remaining"},
		{component: "sensor", objectID: "storm_charge_reason"},
	} {
		if err := s.publish(cfg, discoveryTopic(cfg, entity.component, deviceID, entity.objectID), "", true); err != nil {
			return err
		}
	}
	for _, plan := range planEntities {
		if err := s.publish(cfg, discoveryTopic(cfg, plan.component, deviceID, plan.objectID), "", true); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) publishTelemetry(cfg config.Config) error {
	for _, dev := range cfg.StationDevices() {
		if err := s.publishDeviceTelemetry(cfg, dev); err != nil {
			return err
		}
	}
	return s.publishSystemTelemetry(cfg)
}

func (s *Service) publishDeviceTelemetry(cfg config.Config, dev config.DeviceConfig) error {
	snapshot, ok := s.provider.DeviceSnapshot(dev.ID)
	if !ok {
		return nil
	}
	prefix := cfg.DeviceTopicPrefix(dev)
	for _, value := range snapshot.Telemetry {
		topic := stateTopic(prefix, value.ID)
		if last, ok := s.getLastPublished(topic); ok && last == value.Rendered {
			continue
		}

		if err := s.publish(cfg, topic, value.Rendered, cfg.MQTT.Retain); err != nil {
			return err
		}
		s.setLastPublished(topic, value.Rendered)
	}

	return nil
}

func (s *Service) publishStormCharge(cfg config.Config) error {
	dev, ok := cfg.Device(s.provider.StormDeviceID())
	if !ok || !driver.HasFeature(s.provider.DeviceDriver(dev.ID), driver.FeatureStormCharge) {
		return nil
	}
	prefix := cfg.DeviceTopicPrefix(dev)
	status := s.provider.GetStormChargeStatus()
	values := map[string]string{
		"storm_charge_active":          map[bool]string{true: "ON", false: "OFF"}[status.Active],
		"storm_charge_status":          status.Phase,
		"storm_charge_target_soc":      strconv.Itoa(status.Settings.TargetSOC),
		"storm_charge_max_current":     strconv.FormatFloat(status.Settings.MaxCurrentA, 'f', 1, 64),
		"storm_charge_timeout_minutes": strconv.FormatFloat(status.Settings.Timeout.Duration.Minutes(), 'f', 0, 64),
		"storm_charge_estimated_power": strconv.Itoa(status.EstimatedPowerWatts),
		"storm_charge_remaining":       status.Remaining,
		"storm_charge_reason":          status.Reason,
	}
	if status.Deadline != nil {
		values["storm_charge_deadline"] = status.Deadline.UTC().Format(time.RFC3339)
	} else {
		values["storm_charge_deadline"] = ""
	}
	night, outage := chargePlans(cfg)
	for _, plan := range planEntities {
		if (plan.night && night) || (!plan.night && outage) {
			values[plan.objectID] = plan.state(cfg.StormCharge)
		}
	}

	for id, payload := range values {
		topic := stateTopic(prefix, id)
		if last, ok := s.getLastPublished(topic); ok && last == payload {
			continue
		}
		if err := s.publish(cfg, topic, payload, cfg.MQTT.Retain); err != nil {
			return err
		}
		s.setLastPublished(topic, payload)
	}
	return nil
}

func (s *Service) publish(cfg config.Config, topic, payload string, retained bool) error {
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()

	if client == nil {
		return fmt.Errorf("mqtt client is not initialized")
	}

	token := client.Publish(topic, 0, retained, payload)
	if ok := token.WaitTimeout(10 * time.Second); !ok {
		return fmt.Errorf("mqtt publish timeout for %s", topic)
	}
	return token.Error()
}

// command is the target of a command topic: a point of a device.
type command struct {
	deviceID string
	reg      registers.Register
}

func (s *Service) subscribeCommands(client paho.Client, cfg config.Config) error {
	subscriptions := make(map[string]byte)
	routes := make(map[string]command)
	clockRoutes := make(map[string]string)

	// Home Assistant announces itself on its status topic when it starts or
	// reloads the MQTT integration, after which it needs discovery again: a
	// device deleted in Home Assistant loses its retained discovery topics.
	birth := statusTopic(cfg)
	subscriptions[birth] = 0

	stormDevice := s.provider.StormDeviceID()
	stormPrefix := ""
	for _, dev := range cfg.StationDevices() {
		drv := s.provider.DeviceDriver(dev.ID)
		if drv == nil {
			return fmt.Errorf("driver of device %q is not initialized", dev.ID)
		}
		prefix := cfg.DeviceTopicPrefix(dev)
		for _, reg := range drv.Catalog() {
			if !reg.Writable || reg.PanelOnly {
				continue
			}
			topic := commandTopic(prefix, reg.ID)
			subscriptions[topic] = 0
			routes[topic] = command{deviceID: dev.ID, reg: reg}
		}
		if driver.HasFeature(drv, driver.FeatureClock) {
			topic := commandTopic(prefix, syncClockObjectID)
			subscriptions[topic] = 0
			clockRoutes[topic] = dev.ID
		}
		if dev.ID == stormDevice && driver.HasFeature(drv, driver.FeatureStormCharge) {
			stormPrefix = prefix
			for _, id := range []string{
				"storm_charge",
				"storm_charge_target_soc",
				"storm_charge_max_current",
				"storm_charge_timeout_minutes",
			} {
				subscriptions[commandTopic(prefix, id)] = 0
			}
			for _, plan := range planEntities {
				subscriptions[commandTopic(prefix, plan.objectID)] = 0
			}
		}
	}

	token := client.SubscribeMultiple(subscriptions, func(_ paho.Client, msg paho.Message) {
		if msg.Topic() == birth {
			if strings.TrimSpace(string(msg.Payload())) == "online" {
				s.rediscover.Store(true)
			}
			return
		}
		target, ok := routes[msg.Topic()]
		if ok {
			s.handleCommand(target)(client, msg)
			return
		}
		if deviceID, ok := clockRoutes[msg.Topic()]; ok {
			s.handleClockSync(deviceID)
			return
		}
		if stormPrefix != "" && s.handleStormChargeCommand(stormPrefix, msg) {
			return
		}
		log.Printf("mqtt command ignored topic=%s reason=unknown-topic", msg.Topic())
	})
	if ok := token.WaitTimeout(10 * time.Second); !ok {
		return fmt.Errorf("mqtt subscribe timeout for command topics")
	}
	if err := token.Error(); err != nil {
		return fmt.Errorf("mqtt subscribe command topics: %w", err)
	}

	return nil
}

// handleClockSync sets a device's clock when its button is pressed. The
// drift sensor shows the result at the next read of the clock.
func (s *Service) handleClockSync(deviceID string) {
	if _, err := s.provider.SyncInverterClock(deviceID); err != nil {
		log.Printf("mqtt clock sync failed device=%s err=%v", deviceID, err)
	}
}

func (s *Service) handleStormChargeCommand(prefix string, msg paho.Message) bool {
	payload := strings.TrimSpace(string(msg.Payload()))
	if payload == "" {
		return true
	}
	// The information mode takes no storm charge or plan command; their
	// entities are not offered then either.
	if !s.provider.GetConfig().WritesAllowed() {
		if msg.Topic() == commandTopic(prefix, "storm_charge") || strings.HasPrefix(msg.Topic(), commandTopic(prefix, "storm_charge_")) {
			log.Printf("mqtt command refused topic=%s: %v", msg.Topic(), errors.New("information mode"))
			return true
		}
		if _, ok := planEntityFor(prefix, msg.Topic()); ok {
			log.Printf("mqtt command refused topic=%s: %v", msg.Topic(), errors.New("information mode"))
			return true
		}
	}

	var err error
	switch msg.Topic() {
	case commandTopic(prefix, "storm_charge"):
		switch strings.ToUpper(payload) {
		case "ON":
			err = s.provider.StartStormCharge(s.provider.GetStormChargeStatus().Settings)
		case "OFF":
			err = s.provider.CancelStormCharge()
		default:
			err = fmt.Errorf("storm_charge accepts ON or OFF")
		}
	case commandTopic(prefix, "storm_charge_target_soc"):
		settings := s.provider.GetStormChargeStatus().Settings
		value, parseErr := strconv.Atoi(payload)
		if parseErr != nil {
			err = fmt.Errorf("invalid target SOC %q", payload)
		} else {
			settings.TargetSOC = value
			err = s.provider.UpdateStormChargeSettings(settings)
		}
	case commandTopic(prefix, "storm_charge_max_current"):
		settings := s.provider.GetStormChargeStatus().Settings
		value, parseErr := strconv.ParseFloat(payload, 64)
		if parseErr != nil {
			err = fmt.Errorf("invalid maximum current %q", payload)
		} else {
			settings.MaxCurrentA = value
			err = s.provider.UpdateStormChargeSettings(settings)
		}
	case commandTopic(prefix, "storm_charge_timeout_minutes"):
		settings := s.provider.GetStormChargeStatus().Settings
		value, parseErr := strconv.ParseFloat(payload, 64)
		if parseErr != nil {
			err = fmt.Errorf("invalid timeout %q", payload)
		} else {
			settings.Timeout = config.Duration{Duration: time.Duration(value * float64(time.Minute))}
			err = s.provider.UpdateStormChargeSettings(settings)
		}
	default:
		plan, ok := planEntityFor(prefix, msg.Topic())
		if !ok {
			return false
		}
		var update func(*config.StormChargeConfig)
		if update, err = plan.parse(payload); err == nil {
			err = s.provider.UpdateChargePlans(update)
		}
	}

	if err != nil {
		log.Printf("mqtt storm charge command failed topic=%s payload=%q err=%v", msg.Topic(), payload, err)
		return true
	}
	if publishErr := s.publishStormCharge(s.provider.GetConfig()); publishErr != nil {
		log.Printf("mqtt storm charge state publish failed: %v", publishErr)
	}
	return true
}

func (s *Service) handleCommand(target command) paho.MessageHandler {
	reg := target.reg
	return func(_ paho.Client, msg paho.Message) {
		payload := strings.TrimSpace(string(msg.Payload()))
		if payload == "" {
			log.Printf("mqtt command ignored device=%s id=%s reason=empty-payload", target.deviceID, reg.ID)
			return
		}

		log.Printf("mqtt command received device=%s id=%s payload=%q", target.deviceID, reg.ID, payload)
		if err := s.provider.WriteRegister(target.deviceID, reg.ID, payload); err != nil {
			log.Printf("mqtt command failed device=%s id=%s payload=%q err=%v", target.deviceID, reg.ID, payload, err)
			return
		}

		cfg := s.provider.GetConfig()
		if err := s.publishCommandState(cfg, target.deviceID, reg, payload); err != nil {
			log.Printf("mqtt state publish after command failed device=%s id=%s err=%v", target.deviceID, reg.ID, err)
			return
		}

		log.Printf("mqtt command applied device=%s id=%s payload=%q", target.deviceID, reg.ID, payload)
	}
}

func (s *Service) publishCommandState(cfg config.Config, deviceID string, reg registers.Register, payload string) error {
	if reg.WriteOnly {
		return nil
	}
	dev, ok := cfg.Device(deviceID)
	if !ok {
		return nil
	}
	prefix := cfg.DeviceTopicPrefix(dev)

	encoded, err := reg.EncodeWrite(payload)
	if err == nil && reg.Count == 1 {
		decoded, decodeErr := reg.Decode([]uint16{encoded}, time.Now().UTC())
		if decodeErr == nil {
			topic := stateTopic(prefix, reg.ID)
			if err := s.publish(cfg, topic, decoded.Rendered, cfg.MQTT.Retain); err != nil {
				return err
			}
			s.setLastPublished(topic, decoded.Rendered)
			return nil
		}
	}

	snapshot, ok := s.provider.DeviceSnapshot(deviceID)
	if !ok {
		return nil
	}
	if value, ok := snapshot.Value(reg.ID); ok {
		topic := stateTopic(prefix, value.ID)
		if err := s.publish(cfg, topic, value.Rendered, cfg.MQTT.Retain); err != nil {
			return err
		}
		s.setLastPublished(topic, value.Rendered)
	}
	return nil
}

func (s *Service) disconnect() {
	cfg := s.provider.GetConfig()

	s.mu.Lock()
	client := s.client
	s.client = nil
	s.key = ""
	s.discoveryKey = ""
	s.lastPublished = make(map[string]string)
	s.unhealthySince = time.Time{}
	s.mu.Unlock()

	if client != nil && client.IsConnectionOpen() {
		token := client.Publish(availabilityTopic(cfg), 0, true, "offline")
		token.WaitTimeout(3 * time.Second)
		client.Disconnect(250)
	}
}

// Leave ends the session before a restart that takes seconds: a session
// ended in order makes the broker drop the will, so the entities stay
// available. The client is kept, so that a sync until the exit does not
// connect again.
func (s *Service) Leave() {
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()
	if client != nil {
		client.Disconnect(250)
	}
}

func (s *Service) recordError(context string, err error) {
	stalledFor := s.markUnhealthy(time.Now().UTC())
	s.state.SetServiceStatus("mqtt", "error", false, err.Error(), time.Time{})
	if stalledFor < mqttClientResetAfter {
		return
	}

	s.resetClient(fmt.Sprintf("%s failed for %s: %v", context, stalledFor.Round(time.Second), err), nil)
}

func (s *Service) markHealthy() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unhealthySince = time.Time{}
}

func (s *Service) markUnhealthy(now time.Time) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.unhealthySince.IsZero() {
		s.unhealthySince = now
		return 0
	}

	return now.Sub(s.unhealthySince)
}

func (s *Service) resetClient(reason string, expected paho.Client) {
	s.mu.Lock()
	client := s.client
	if expected != nil && client != expected {
		s.mu.Unlock()
		expected.Disconnect(250)
		return
	}

	s.client = nil
	s.key = ""
	s.discoveryKey = ""
	s.lastPublished = make(map[string]string)
	s.unhealthySince = time.Now().UTC()
	s.mu.Unlock()

	if client != nil {
		client.Disconnect(250)
	}
	log.Printf("mqtt client reset reason=%q", reason)
}

// mqttKey changes whenever the MQTT session must be rebuilt: on a change of
// broker settings, or of the devices, which sets the command subscriptions.
func mqttKey(cfg config.Config) string {
	var key strings.Builder
	fmt.Fprintf(&key, "%s|%s|%s|%s|%s|%t",
		cfg.MQTT.Broker,
		cfg.MQTT.ClientID,
		cfg.MQTT.Username,
		cfg.MQTT.TopicPrefix,
		cfg.MQTT.DiscoveryPrefix,
		cfg.MQTT.Retain,
	)
	for _, dev := range cfg.StationDevices() {
		fmt.Fprintf(&key, "|%s/%s/%s/%s", dev.ID, dev.Name, dev.Profile, cfg.DeviceTopicPrefix(dev))
	}
	return key.String()
}

// discoveryKeyFor changes whenever the published entity set must be rebuilt:
// on a change of the session, the drivers' catalogs or the storm charge
// device.
func (s *Service) discoveryKeyFor(cfg config.Config) string {
	var key strings.Builder
	night, outage := chargePlans(cfg)
	fmt.Fprintf(&key, "%s|mode=%s|storm=%s|system=%s|plans=%t,%t", mqttKey(cfg), cfg.ModeOrDefault(), s.provider.StormDeviceID(), s.systemDiscoveryKey(cfg), night, outage)
	for _, dev := range cfg.StationDevices() {
		if drv := s.provider.DeviceDriver(dev.ID); drv != nil {
			// A profile of the user's own may change under its name, in any
			// field of a point.
			catalog := fnv.New64a()
			fmt.Fprintf(catalog, "%+v|%+v", drv.Info(), drv.Catalog())
			snapshot, _ := s.provider.DeviceSnapshot(dev.ID)
			fmt.Fprintf(&key, "|%s=%s/%s/%x/%v", dev.ID, drv.Name(), drv.Profile(), catalog.Sum64(), snapshot.Absent)
		}
	}
	return key.String()
}

// discoveryDevice builds the Home Assistant device registry entry shared by
// every entity of the device.
func discoveryDevice(dev config.DeviceConfig, build buildinfo.Info, info driver.Info) map[string]any {
	return map[string]any{
		"identifiers":  []string{dev.ID},
		"name":         dev.Name,
		"manufacturer": info.Manufacturer,
		"model":        info.Model,
		"sw_version":   build.Version,
	}
}

func availabilityTopic(cfg config.Config) string {
	return fmt.Sprintf("%s/availability", strings.TrimSuffix(cfg.MQTT.TopicPrefix, "/"))
}

// stateTopic returns the state topic of a device entity; prefix is the
// device's topic prefix.
func stateTopic(prefix, entityID string) string {
	return fmt.Sprintf("%s/state/%s", strings.TrimSuffix(prefix, "/"), entityID)
}

// commandTopic returns the command topic of a device entity; prefix is the
// device's topic prefix.
func commandTopic(prefix, entityID string) string {
	return fmt.Sprintf("%s/command/%s", strings.TrimSuffix(prefix, "/"), entityID)
}

// statusTopic is where Home Assistant publishes its birth and last will
// messages, under the discovery prefix.
func statusTopic(cfg config.Config) string {
	return strings.TrimSuffix(cfg.MQTT.DiscoveryPrefix, "/") + "/status"
}

func discoveryTopic(cfg config.Config, component, deviceID, objectID string) string {
	return fmt.Sprintf("%s/%s/%s/%s/config", cfg.MQTT.DiscoveryPrefix, component, deviceID, objectID)
}

func (s *Service) getLastPublished(topic string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.lastPublished[topic]
	return value, ok
}

func (s *Service) setLastPublished(topic, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastPublished[topic] = value
}

func controlObjectID(reg registers.Register) string {
	return reg.ID + "_control"
}

func writableDiscoveryPayload(cfg config.Config, dev config.DeviceConfig, build buildinfo.Info, info driver.Info, reg registers.Register) (map[string]any, string) {
	prefix := cfg.DeviceTopicPrefix(dev)
	payload := map[string]any{
		"name":          reg.Name,
		"unique_id":     fmt.Sprintf("%s_%s_control", dev.ID, reg.ID),
		"command_topic": commandTopic(prefix, reg.ID),
		"icon":          reg.Icon,
		"device":        discoveryDevice(dev, build, info),
	}
	setDeviceAvailability(payload, cfg, dev)

	if reg.EntityCategory != "" {
		payload["entity_category"] = reg.EntityCategory
	} else if reg.Entity == "config" {
		payload["entity_category"] = "config"
	}

	if reg.WriteOnly && len(reg.Enum) == 1 {
		if raw, ok := singleEnumRaw(reg.Enum); ok {
			payload["payload_press"] = strconv.FormatInt(raw, 10)
		}
		if reg.ButtonClass != "" {
			payload["device_class"] = reg.ButtonClass
		}
		return payload, "button"
	}

	payload["state_topic"] = stateTopic(prefix, reg.ID)

	if len(reg.Enum) > 0 {
		payload["options"] = sortedEnumOptions(reg.Enum)
		return payload, "select"
	}

	if reg.Type == registers.TypePackedTime {
		payload["pattern"] = packedTimePattern
		payload["min"] = 4
		payload["max"] = 5
		payload["mode"] = "text"
		return payload, "text"
	}

	if reg.Unit != "" {
		payload["unit_of_measurement"] = reg.Unit
	}
	if reg.DeviceClass != "" {
		payload["device_class"] = reg.DeviceClass
	}
	payload["min"] = reg.WriteMin
	payload["max"] = reg.WriteMax
	payload["step"] = reg.InputStep
	if reg.InputStep <= 0 {
		payload["step"] = reg.WriteStep
	}
	payload["mode"] = "box"
	return payload, "number"
}

// packedTimePattern accepts the times a packed_time point can hold, 00:00 to
// 23:59, with an optional leading zero on the hour.
const packedTimePattern = `^([01]?[0-9]|2[0-3]):[0-5][0-9]$`

func singleEnumRaw(mapping map[int64]string) (int64, bool) {
	if len(mapping) != 1 {
		return 0, false
	}
	for raw := range mapping {
		return raw, true
	}
	return 0, false
}

func sortedEnumOptions(mapping map[int64]string) []string {
	keys := make([]int64, 0, len(mapping))
	for key := range mapping {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	labels := make([]string, 0, len(keys))
	for _, key := range keys {
		labels = append(labels, mapping[key])
	}
	return labels
}
