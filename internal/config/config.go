// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/esphome"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/outages"
	"github.com/gorbyo/heliodash/internal/tariff"
)

type Duration struct {
	time.Duration
}

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.ScalarNode {
		return fmt.Errorf("duration must be a scalar value")
	}

	parsed, err := time.ParseDuration(strings.TrimSpace(value.Value))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", value.Value, err)
	}

	d.Duration = parsed
	return nil
}

func (d Duration) MarshalYAML() (any, error) {
	return d.String(), nil
}

func (d *Duration) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("duration must be a JSON string: %w", err)
	}

	parsed, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", raw, err)
	}

	d.Duration = parsed
	return nil
}

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

type Config struct {
	// Mode is ModeInformation, which shows what the installation does and
	// writes nothing to the devices, or ModeFull. A configuration without
	// it, from before the modes, is full, so an update takes nothing away;
	// a new one is written with information.
	Mode string `yaml:"mode,omitempty" json:"mode,omitempty"`
	// Buses lists the connections to devices: serial ports or TCP gateways.
	// Devices on the same bus share one connection.
	Buses []BusConfig `yaml:"buses" json:"buses"`
	// Devices lists the polled devices.
	Devices     []DeviceConfig    `yaml:"devices" json:"devices"`
	System      SystemConfig      `yaml:"system" json:"system"`
	Polling     PollingConfig     `yaml:"polling" json:"polling"`
	MQTT        MQTTConfig        `yaml:"mqtt" json:"mqtt"`
	HTTP        HTTPConfig        `yaml:"http" json:"http"`
	Logging     LoggingConfig     `yaml:"logging" json:"logging"`
	StormCharge StormChargeConfig `yaml:"storm_charge" json:"stormCharge"`
	ClockSync   ClockSyncConfig   `yaml:"clock_sync,omitempty" json:"clockSync"`
	Tariff      TariffConfig      `yaml:"tariff,omitempty" json:"tariff"`
	Outages     OutagesConfig     `yaml:"outages,omitempty" json:"outages"`
	Site        SiteConfig        `yaml:"site,omitempty" json:"site"`
	History     HistoryConfig     `yaml:"history,omitempty" json:"history"`
	// Notifications sets where messages of outages, faults and the like go.
	Notifications notify.Config `yaml:"notifications,omitempty" json:"notifications"`
}

// The modes of HelioDash.
const (
	ModeInformation = "information"
	ModeFull        = "full"
)

// ModeOrDefault returns the mode, ModeFull when none is set.
func (c Config) ModeOrDefault() string {
	if c.Mode == "" {
		return ModeFull
	}
	return c.Mode
}

// WritesAllowed reports whether HelioDash may write to the devices: in the
// full mode only.
func (c Config) WritesAllowed() bool {
	return c.ModeOrDefault() == ModeFull
}

// BusConfig is one connection that devices are reached through.
type BusConfig struct {
	ID           string `yaml:"id" json:"id"`
	SerialConfig `yaml:",inline"`
}

// UnmarshalYAML fills the connection settings a bus leaves out with the
// defaults of DefaultSerial.
func (b *BusConfig) UnmarshalYAML(node *yaml.Node) error {
	type plain BusConfig
	value := plain{SerialConfig: DefaultSerial()}
	if err := node.Decode(&value); err != nil {
		return err
	}
	*b = BusConfig(value)
	return nil
}

// DeviceConfig is one polled device.
type DeviceConfig struct {
	// ID identifies the device in the API, in MQTT topics and as the Home
	// Assistant device identifier. Changing it creates a new device in
	// Home Assistant.
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	// Bus is the ID of the bus the device is reached through, empty for a
	// computed battery group.
	Bus     string `yaml:"bus,omitempty" json:"bus"`
	SlaveID uint8  `yaml:"slave_id" json:"slaveId"`
	// Profile names the device's profile, vendor/model, such as srne/asp.
	Profile string `yaml:"profile" json:"profile"`
	// LegacyDriver holds the driver key of configurations from before
	// v0.7.0, only so that such a configuration is refused with the
	// profile that replaces it. It is never written.
	LegacyDriver string `yaml:"driver,omitempty" json:"-"`
	// TopicPrefix is the MQTT prefix of the device's state and command
	// topics. Empty means mqtt.topic_prefix followed by the device ID.
	TopicPrefix string `yaml:"topic_prefix,omitempty" json:"topicPrefix,omitempty"`
	// PartOf is the ID of the battery group this battery belongs to, when
	// the group is a device too. The battery is then shown inside its group,
	// and the system view and MQTT leave it out. It is read once a minute,
	// unless the group is computed from its batteries.
	PartOf string `yaml:"part_of,omitempty" json:"partOf,omitempty"`
}

// SystemConfig chooses which devices make up the system view. Each list
// names the devices whose canonical metrics of that part are combined; an
// empty list means every device that reports them. Name a grid meter under
// grid, for example, so the grid values of an inverter are not counted twice.
type SystemConfig struct {
	// BatteryMode says where the system view takes the battery from when
	// the battery list is empty: BatteryModeStandard (the default) from the
	// inverters, which talk to the BMS and report it; BatteryModeCustom from
	// the battery devices, each BMS read on its own, for inverters that
	// only see the battery voltage; BatteryModeCounter from the inverters,
	// with the state of charge counted in ampere-hours, for a battery
	// without a BMS link.
	BatteryMode string   `yaml:"battery_mode,omitempty" json:"batteryMode,omitempty"`
	Grid        []string `yaml:"grid,omitempty" json:"grid,omitempty"`
	PV          []string `yaml:"pv,omitempty" json:"pv,omitempty"`
	Battery     []string `yaml:"battery,omitempty" json:"battery,omitempty"`
	Load        []string `yaml:"load,omitempty" json:"load,omitempty"`
	// BatteryReserveSOC is the state of charge the battery runtime counts
	// down to; nil means DefaultBatteryReserveSOC.
	BatteryReserveSOC *int `yaml:"battery_reserve_soc,omitempty" json:"batteryReserveSoc,omitempty"`
	// BatteryCapacityAh is the system battery's capacity, for the battery
	// runtime when no BMS reports one; zero means unknown.
	BatteryCapacityAh float64 `yaml:"battery_capacity_ah,omitempty" json:"batteryCapacityAh,omitempty"`
	// BatteryCounter is the counter mode as set before it was one, kept so
	// that such a configuration still reads: true is BatteryModeCounter.
	BatteryCounter bool `yaml:"battery_counter,omitempty" json:"batteryCounter,omitempty"`
	// BatteryFullVoltage, BatteryFullCurrentA and BatteryFullMinutes tell
	// the counter the battery is full: at least the voltage, with at most
	// the current either way, for the minutes. Without a voltage the
	// counter takes the inverters' charge stage.
	BatteryFullVoltage  float64 `yaml:"battery_full_voltage,omitempty" json:"batteryFullVoltage,omitempty"`
	BatteryFullCurrentA float64 `yaml:"battery_full_current_a,omitempty" json:"batteryFullCurrentA,omitempty"`
	BatteryFullMinutes  int     `yaml:"battery_full_minutes,omitempty" json:"batteryFullMinutes,omitempty"`
}

// DefaultBatteryFullMinutes is how long the full condition must hold when
// none is set, and DefaultTailCurrentShare the full current as a share of
// the capacity.
const (
	DefaultBatteryFullMinutes = 5
	DefaultTailCurrentShare   = 0.02
)

// CounterEnabled reports whether the state of charge is counted.
func (s SystemConfig) CounterEnabled() bool {
	return s.BatteryModeOrDefault() == BatteryModeCounter
}

// FullCondition returns the counter's full condition: the voltage, the
// current and the time; ok is false without a voltage.
func (s SystemConfig) FullCondition() (voltage, currentA float64, hold time.Duration, ok bool) {
	if s.BatteryFullVoltage <= 0 {
		return 0, 0, 0, false
	}
	currentA = s.BatteryFullCurrentA
	if currentA <= 0 {
		currentA = s.BatteryCapacityAh * DefaultTailCurrentShare
	}
	minutes := s.BatteryFullMinutes
	if minutes <= 0 {
		minutes = DefaultBatteryFullMinutes
	}
	return s.BatteryFullVoltage, currentA, time.Duration(minutes) * time.Minute, true
}

// DefaultBatteryReserveSOC is the battery reserve when none is set.
const DefaultBatteryReserveSOC = 10

// ReserveSOC returns the state of charge the battery runtime counts down to.
func (s SystemConfig) ReserveSOC() int {
	if s.BatteryReserveSOC == nil {
		return DefaultBatteryReserveSOC
	}
	return *s.BatteryReserveSOC
}

// Battery modes of the system view.
const (
	BatteryModeStandard = "standard"
	BatteryModeCustom   = "custom"
	BatteryModeCounter  = "counter"
)

// BatteryModeOrDefault returns the battery mode, BatteryModeStandard when
// it is not set.
func (s SystemConfig) BatteryModeOrDefault() string {
	if s.BatteryCounter && (s.BatteryMode == "" || s.BatteryMode == BatteryModeStandard) {
		return BatteryModeCounter
	}
	if s.BatteryMode == "" {
		return BatteryModeStandard
	}
	return s.BatteryMode
}

type SerialConfig struct {
	Port            string   `yaml:"port" json:"port"`
	NetworkProtocol string   `yaml:"network_protocol" json:"networkProtocol"`
	BaudRate        int      `yaml:"baud_rate" json:"baudRate"`
	DataBits        int      `yaml:"data_bits" json:"dataBits"`
	Parity          string   `yaml:"parity" json:"parity"`
	StopBits        int      `yaml:"stop_bits" json:"stopBits"`
	Timeout         Duration `yaml:"timeout" json:"timeout"`

	// The settings of network_protocol esphome_ble, a BLE device reached
	// through an ESPHome Bluetooth proxy whose API address is the port,
	// esphome://host[:port].
	//
	// APIKey is the proxy's API encryption key in base64; empty connects
	// unencrypted.
	APIKey string `yaml:"api_key,omitempty" json:"apiKey,omitempty"`
	// BLEAddress is the Bluetooth address of the device, AA:BB:CC:DD:EE:FF.
	BLEAddress string `yaml:"ble_address,omitempty" json:"bleAddress,omitempty"`
	// BLENotifyUUID and BLEWriteUUID are the characteristics the device
	// answers on and takes requests on; empty means fff1 and fff2,
	// or what the protocol of the device on the bus uses.
	BLENotifyUUID string `yaml:"ble_notify_uuid,omitempty" json:"bleNotifyUuid,omitempty"`
	BLEWriteUUID  string `yaml:"ble_write_uuid,omitempty" json:"bleWriteUuid,omitempty"`

	// LoggerSerial is the serial number of the Solarman data logger of
	// network_protocol solarman_v5, printed on its label; the logger
	// answers only requests that carry it.
	LoggerSerial uint32 `yaml:"logger_serial,omitempty" json:"loggerSerial,omitempty"`
}

// Default BLE characteristics of network_protocol esphome_ble.
const (
	DefaultBLENotifyUUID = "fff1"
	DefaultBLEWriteUUID  = "fff2"
)

// BLENotifyUUIDOrDefault returns the notify characteristic of the bus.
func (c SerialConfig) BLENotifyUUIDOrDefault() string {
	if strings.TrimSpace(c.BLENotifyUUID) == "" {
		return DefaultBLENotifyUUID
	}
	return strings.TrimSpace(c.BLENotifyUUID)
}

// BLEWriteUUIDOrDefault returns the write characteristic of the bus.
func (c SerialConfig) BLEWriteUUIDOrDefault() string {
	if strings.TrimSpace(c.BLEWriteUUID) == "" {
		return DefaultBLEWriteUUID
	}
	return strings.TrimSpace(c.BLEWriteUUID)
}

type PollingConfig struct {
	FastInterval   Duration `yaml:"fast_interval" json:"fastInterval"`
	SlowInterval   Duration `yaml:"slow_interval" json:"slowInterval"`
	ReconnectDelay Duration `yaml:"reconnect_delay" json:"reconnectDelay"`
}

type MQTTConfig struct {
	Broker   string `yaml:"broker" json:"broker"`
	Username string `yaml:"username" json:"username"`
	Password string `yaml:"password" json:"password"`
	ClientID string `yaml:"client_id" json:"clientId"`
	// TopicPrefix carries the bridge availability topic and is the base of
	// device topic prefixes that are not set explicitly.
	TopicPrefix     string `yaml:"topic_prefix" json:"topicPrefix"`
	DiscoveryPrefix string `yaml:"discovery_prefix" json:"discoveryPrefix"`
	Retain          bool   `yaml:"retain" json:"retain"`
}

type HTTPConfig struct {
	Listen string `yaml:"listen" json:"listen"`
}

type LoggingConfig struct {
	Level string `yaml:"level" json:"level"`
}

type StormChargeConfig struct {
	// Device names the device storm charge runs on. Empty picks one: the
	// first device that offers storm charge, else the first that can charge
	// from the grid. Naming it keeps the choice when devices are reordered.
	Device      string   `yaml:"device,omitempty" json:"device,omitempty"`
	TargetSOC   int      `yaml:"target_soc" json:"targetSoc"`
	MaxCurrentA float64  `yaml:"max_current_a" json:"maxCurrentA"`
	Timeout     Duration `yaml:"timeout" json:"timeout"`
	// Night charges the battery in the tariff's night zone. Off by default:
	// an inverter that charges at night by its own time slots needs none.
	Night NightChargeConfig `yaml:"night,omitempty" json:"night"`
	// BeforeOutage charges the battery before the next planned outage. Off
	// by default, like Night.
	BeforeOutage OutageChargeConfig `yaml:"before_outage,omitempty" json:"beforeOutage"`
}

// OutageChargeConfig is a storm charge session before a planned outage. A
// zero target or current takes the storm charge's own.
type OutageChargeConfig struct {
	Enabled     bool    `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	TargetSOC   int     `yaml:"target_soc,omitempty" json:"targetSoc,omitempty"`
	MaxCurrentA float64 `yaml:"max_current_a,omitempty" json:"maxCurrentA,omitempty"`
	// FinishBeforeMinutes is how long before the outage the charge is meant
	// to be done; 0 means DefaultFinishBeforeMinutes. A schedule's times are
	// approximate, so a larger one leaves room for an early outage.
	FinishBeforeMinutes int `yaml:"finish_before_minutes,omitempty" json:"finishBeforeMinutes,omitempty"`
}

// DefaultFinishBeforeMinutes is how long before an outage the charge is
// meant to be done when none is set.
const DefaultFinishBeforeMinutes = 15

// FinishBefore returns how long before an outage the charge is meant to be
// done.
func (o OutageChargeConfig) FinishBefore() time.Duration {
	if o.FinishBeforeMinutes <= 0 {
		return DefaultFinishBeforeMinutes * time.Minute
	}
	return time.Duration(o.FinishBeforeMinutes) * time.Minute
}

// BeforeOutageTarget returns the target SOC and current before an outage,
// the storm charge's own where it sets none.
func (s StormChargeConfig) BeforeOutageTarget() (int, float64) {
	target, current := s.BeforeOutage.TargetSOC, s.BeforeOutage.MaxCurrentA
	if target == 0 {
		target = s.TargetSOC
	}
	if current == 0 {
		current = s.MaxCurrentA
	}
	return target, current
}

// OutagesConfig lists the sources of events that may cut the grid off:
// planned outages and weather warnings.
type OutagesConfig struct {
	Sources []outages.SourceConfig `yaml:"sources,omitempty" json:"sources,omitempty"`
}

// Enabled reports whether any source is read.
func (o OutagesConfig) Enabled() bool { return len(o.Sources) > 0 }

// SiteConfig is where the installation is.
type SiteConfig struct {
	// Country is the country code (ISO 3166-1 alpha-2), such as UA: it
	// picks the outage sources that serve the site.
	Country   string  `yaml:"country,omitempty" json:"country,omitempty"`
	Latitude  float64 `yaml:"latitude,omitempty" json:"latitude,omitempty"`
	Longitude float64 `yaml:"longitude,omitempty" json:"longitude,omitempty"`
}

// Site returns the site for the outage sources.
func (s SiteConfig) Site() outages.Site {
	return outages.Site{Country: s.Country, Latitude: s.Latitude, Longitude: s.Longitude}
}

// NightChargeConfig is a storm charge session in the tariff's night zone.
// A zero target or current takes the storm charge's own.
type NightChargeConfig struct {
	Enabled     bool    `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	TargetSOC   int     `yaml:"target_soc,omitempty" json:"targetSoc,omitempty"`
	MaxCurrentA float64 `yaml:"max_current_a,omitempty" json:"maxCurrentA,omitempty"`
	// FullBeforeOutage charges to 100% when the outage schedule shows an
	// outage within a day of the night's end.
	FullBeforeOutage bool `yaml:"full_before_outage,omitempty" json:"fullBeforeOutage,omitempty"`
}

// NightTarget returns the night target SOC and current, the storm charge's
// own where the night sets none.
func (s StormChargeConfig) NightTarget() (int, float64) {
	target, current := s.Night.TargetSOC, s.Night.MaxCurrentA
	if target == 0 {
		target = s.TargetSOC
	}
	if current == 0 {
		current = s.MaxCurrentA
	}
	return target, current
}

// TariffConfig is the price of grid energy: one price, or a day and a night
// zone. Its zero value means no tariff.
type TariffConfig struct {
	// Currency is shown next to the costs, such as UAH.
	Currency string `yaml:"currency,omitempty" json:"currency,omitempty"`
	// DayPrice is the price of a kWh, in the day zone when there is a night
	// zone; zero means no tariff.
	DayPrice   float64 `yaml:"day_price,omitempty" json:"dayPrice,omitempty"`
	NightPrice float64 `yaml:"night_price,omitempty" json:"nightPrice,omitempty"`
	// NightStart and NightEnd are whole local hours such as "23:00" and
	// "07:00"; both empty for one price.
	NightStart string `yaml:"night_start,omitempty" json:"nightStart,omitempty"`
	NightEnd   string `yaml:"night_end,omitempty" json:"nightEnd,omitempty"`
}

// Enabled reports whether a tariff is set.
func (t TariffConfig) Enabled() bool { return t.DayPrice > 0 }

// ClockSyncConfig turns on the automatic correction of device clocks. Its
// zero value is the default: off, with a drift limit of
// DefaultClockMaxDrift.
type ClockSyncConfig struct {
	// Auto syncs the clock of each device with the clock feature when it
	// drifts further than MaxDrift, while the host clock is synchronised.
	Auto bool `yaml:"auto,omitempty" json:"auto,omitempty"`
	// MaxDrift is the drift that starts a sync; zero means the default.
	MaxDrift Duration `yaml:"max_drift,omitempty" json:"maxDrift,omitempty"`
}

// DefaultClockMaxDrift is the drift limit when none is set.
const DefaultClockMaxDrift = 30 * time.Second

// Bounds of clock_sync.max_drift. The drift is read to a second or two, and
// a sync never corrects more than the profile's max_sync_offset (15 minutes
// by default).
const (
	MinClockMaxDrift = 10 * time.Second
	MaxClockMaxDrift = 10 * time.Minute
)

// MaxDriftOrDefault returns the drift limit.
func (c ClockSyncConfig) MaxDriftOrDefault() time.Duration {
	if c.MaxDrift.Duration == 0 {
		return DefaultClockMaxDrift
	}
	return c.MaxDrift.Duration
}

// HistoryConfig sets where and how long HelioDash keeps the history of the
// canonical metrics. Its zero value is the default: history on, in
// history.db next to the configuration file, minute averages for 30 days and
// hourly averages for good.
type HistoryConfig struct {
	Disabled bool `yaml:"disabled,omitempty" json:"disabled,omitempty"`
	// Path is the SQLite database file.
	Path string `yaml:"path,omitempty" json:"path,omitempty"`
	// MinuteRetentionDays is how many days minute averages are kept.
	MinuteRetentionDays int `yaml:"minute_retention_days,omitempty" json:"minuteRetentionDays,omitempty"`
}

// DefaultMinuteRetentionDays is the minute retention when none is set.
const DefaultMinuteRetentionDays = 30

// PathFor returns the history database of a configuration file.
func (h HistoryConfig) PathFor(configPath string) string {
	if h.Path != "" {
		return h.Path
	}
	return filepath.Join(filepath.Dir(configPath), "history.db")
}

// MinuteRetention returns how long minute averages are kept.
func (h HistoryConfig) MinuteRetention() time.Duration {
	days := h.MinuteRetentionDays
	if days == 0 {
		days = DefaultMinuteRetentionDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// DefaultSerial returns the default settings of a bus: 9600 baud, 8N1.
func DefaultSerial() SerialConfig {
	return SerialConfig{
		Port:            "/dev/ttyUSB0",
		NetworkProtocol: "rtu",
		BaudRate:        9600,
		DataBits:        8,
		Parity:          "N",
		StopBits:        1,
		Timeout:         Duration{Duration: 3 * time.Second},
	}
}

func Default() Config {
	return Config{
		Buses: []BusConfig{{ID: "main", SerialConfig: DefaultSerial()}},
		Devices: []DeviceConfig{{
			ID:      "inverter",
			Name:    "SRNE inverter",
			Bus:     "main",
			SlaveID: 1,
			Profile: "srne/asp",
		}},
		Polling: PollingConfig{
			FastInterval:   Duration{Duration: 15 * time.Second},
			SlowInterval:   Duration{Duration: 60 * time.Second},
			ReconnectDelay: Duration{Duration: 5 * time.Second},
		},
		// TopicPrefix keeps solargo, the project's former name: a
		// configuration without topic_prefix would otherwise move every topic
		// and Home Assistant entity. LoadOrCreate gives new ones heliodash.
		MQTT: MQTTConfig{
			Broker:          "tcp://127.0.0.1:1883",
			ClientID:        "heliodash",
			TopicPrefix:     "solargo",
			DiscoveryPrefix: "homeassistant",
			Retain:          true,
		},
		HTTP: HTTPConfig{
			Listen: "127.0.0.1:8080",
		},
		Logging: LoggingConfig{
			Level: "info",
		},
		StormCharge: StormChargeConfig{
			TargetSOC:   95,
			MaxCurrentA: 50,
			Timeout:     Duration{Duration: 4 * time.Hour},
		},
	}
}

// Bus returns the bus with the given ID.
func (c Config) Bus(id string) (BusConfig, bool) {
	for _, bus := range c.Buses {
		if bus.ID == id {
			return bus, true
		}
	}
	return BusConfig{}, false
}

// Device returns the device with the given ID.
func (c Config) Device(id string) (DeviceConfig, bool) {
	for _, device := range c.Devices {
		if device.ID == id {
			return device, true
		}
	}
	return DeviceConfig{}, false
}

// SystemDeviceID identifies the Home Assistant device that carries the
// system view; no configured device may use it.
const SystemDeviceID = "solargo_system"

// SystemTopicPrefix returns the MQTT prefix of the system view's topics.
func (c Config) SystemTopicPrefix() string {
	return strings.TrimSuffix(strings.TrimSpace(c.MQTT.TopicPrefix), "/") + "/system"
}

// DeviceTopicPrefix returns the MQTT prefix of a device's topics.
func (c Config) DeviceTopicPrefix(device DeviceConfig) string {
	if prefix := strings.TrimSuffix(strings.TrimSpace(device.TopicPrefix), "/"); prefix != "" {
		return prefix
	}
	return strings.TrimSuffix(c.MQTT.TopicPrefix, "/") + "/" + device.ID
}

// fileLists tells which top-level sections a configuration file sets.
type fileLists struct {
	Devices yaml.Node `yaml:"devices"`
	Buses   yaml.Node `yaml:"buses"`
	Device  yaml.Node `yaml:"device"`
	Serial  yaml.Node `yaml:"serial"`
}

// ErrSingleDeviceLayout is returned for a file in the single-device layout
// of srne-inverter-to-mqtt, which HelioDash does not read.
var ErrSingleDeviceLayout = errors.New("the config uses the single-device layout (device and serial sections) of srne-inverter-to-mqtt; " +
	"rewrite it with buses and devices, see docs/DEVICES.md")

// Parse reads a configuration file.
func Parse(data []byte) (Config, error) {
	cfg := Default()
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}

	var lists fileLists
	if err := yaml.Unmarshal(data, &lists); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	hasDevices, hasBuses := lists.Devices.Kind != 0, lists.Buses.Kind != 0
	if !hasDevices && !hasBuses && (lists.Device.Kind != 0 || lists.Serial.Kind != 0) {
		return Config{}, ErrSingleDeviceLayout
	}
	// The defaults apply only to a file that sets neither list.
	if hasDevices || hasBuses {
		if !hasDevices {
			cfg.Devices = nil
		}
		if !hasBuses {
			cfg.Buses = nil
		}
	}
	return cfg, nil
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	cfg, err := Parse(data)
	if err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// LoadOrCreate loads the configuration, writing the default one if the file
// does not exist.
func LoadOrCreate(path string) (Config, bool, error) {
	cfg, err := Load(path)
	if err == nil {
		return cfg, false, nil
	}

	if !errors.Is(err, os.ErrNotExist) {
		return Config{}, false, err
	}

	cfg = Default()
	// A new installation starts in information mode: nothing is written to
	// the devices until the owner chooses the full mode.
	cfg.Mode = ModeInformation
	// Default keeps the former name for files without topic_prefix.
	cfg.MQTT.TopicPrefix = "heliodash"
	if err := Save(path, cfg); err != nil {
		return Config{}, false, err
	}

	return cfg, true, nil
}

func Save(path string, cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	data, err := yaml.Marshal(&cfg)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}

	return nil
}

// validID accepts lower-case letters, digits and underscores.
func validID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// Validate checks the settings that do not depend on profiles. Profile names
// are checked when the devices' profiles are opened.
func (c Config) Validate() error {
	if mode := c.ModeOrDefault(); mode != ModeInformation && mode != ModeFull {
		return fmt.Errorf("mode must be %s or %s, got %q", ModeInformation, ModeFull, c.Mode)
	}
	if err := c.Notifications.Validate(); err != nil {
		return fmt.Errorf("notifications: %w", err)
	}
	if len(c.Buses) == 0 {
		return errors.New("at least one bus is required")
	}
	buses := make(map[string]struct{}, len(c.Buses))
	for _, bus := range c.Buses {
		if !validID(bus.ID) {
			return fmt.Errorf("bus id %q must use only a-z, 0-9 and _", bus.ID)
		}
		if _, dup := buses[bus.ID]; dup {
			return fmt.Errorf("bus id %q is used twice", bus.ID)
		}
		buses[bus.ID] = struct{}{}
		if err := bus.SerialConfig.Validate(); err != nil {
			return fmt.Errorf("bus %s: %w", bus.ID, err)
		}
	}

	if len(c.Devices) == 0 {
		return errors.New("at least one device is required")
	}
	devices := make(map[string]struct{}, len(c.Devices))
	addresses := make(map[string]string, len(c.Devices))
	prefixes := make(map[string]string, len(c.Devices))
	for _, device := range c.Devices {
		if !validID(device.ID) {
			return fmt.Errorf("device id %q must use only a-z, 0-9 and _", device.ID)
		}
		if _, dup := devices[device.ID]; dup {
			return fmt.Errorf("device id %q is used twice", device.ID)
		}
		if device.ID == SystemDeviceID {
			return fmt.Errorf("device id %q is reserved for the system view", device.ID)
		}
		devices[device.ID] = struct{}{}
		if strings.TrimSpace(device.Name) == "" {
			return fmt.Errorf("device %s: name is required", device.ID)
		}
		if device.ComputedGroup() {
			if device.Bus != "" || device.SlaveID != 0 {
				return fmt.Errorf("device %s: a group computed from its batteries has no bus and no slave_id", device.ID)
			}
			if n := len(c.Batteries(device.ID)); n < 2 {
				return fmt.Errorf("device %s: a battery group needs at least two batteries with part_of: %s, and has %d", device.ID, device.ID, n)
			}
		} else if _, ok := buses[device.Bus]; !ok {
			return fmt.Errorf("device %s: bus %q does not exist", device.ID, device.Bus)
		}
		if device.SlaveID > 247 {
			return fmt.Errorf("device %s: slave_id must be between 1 and 247", device.ID)
		}
		if device.SlaveID == 0 && !device.ComputedGroup() && !c.busAllowsAddressZero(device.Bus) {
			return fmt.Errorf("device %s: slave_id must be between 1 and 247; 0 is only for a Bluetooth bus and for listening to JK batteries", device.ID)
		}
		address := fmt.Sprintf("%s/%d", device.Bus, device.SlaveID)
		if other, dup := addresses[address]; dup && !device.ComputedGroup() {
			return fmt.Errorf("devices %s and %s both use slave_id %d on bus %s", other, device.ID, device.SlaveID, device.Bus)
		}
		addresses[address] = device.ID
		prefix := c.DeviceTopicPrefix(device)
		if other, dup := prefixes[prefix]; dup {
			return fmt.Errorf("devices %s and %s both use MQTT topic prefix %q", other, device.ID, prefix)
		}
		prefixes[prefix] = device.ID
		if prefix == c.SystemTopicPrefix() {
			return fmt.Errorf("device %s: MQTT topic prefix %q is reserved for the system view; choose another device id or topic_prefix", device.ID, prefix)
		}
	}

	if err := c.validateGroups(); err != nil {
		return err
	}

	if mode := c.System.BatteryModeOrDefault(); mode != BatteryModeStandard && mode != BatteryModeCustom && mode != BatteryModeCounter {
		return fmt.Errorf("system.battery_mode must be %s, %s or %s, got %q", BatteryModeStandard, BatteryModeCustom, BatteryModeCounter, c.System.BatteryMode)
	}
	if c.System.BatteryCounter && c.System.BatteryMode == BatteryModeCustom {
		return errors.New("system.battery_counter is battery_mode: counter, which the custom mode excludes; drop one")
	}
	if v := c.System.BatteryFullVoltage; v < 0 || v > 1000 {
		return errors.New("system.battery_full_voltage must be between 0 and 1000")
	}
	if c.System.BatteryFullCurrentA < 0 || c.System.BatteryFullMinutes < 0 || c.System.BatteryFullMinutes > 240 {
		return errors.New("system.battery_full_current_a must not be negative and battery_full_minutes must be at most 240")
	}
	for part, ids := range map[string][]string{
		"grid": c.System.Grid, "pv": c.System.PV, "battery": c.System.Battery, "load": c.System.Load,
	} {
		for _, id := range ids {
			if _, ok := devices[id]; !ok {
				return fmt.Errorf("system.%s names device %q, which does not exist", part, id)
			}
		}
	}

	if c.Polling.FastInterval.Duration <= 0 {
		return errors.New("polling.fast_interval must be greater than 0")
	}

	if c.Polling.SlowInterval.Duration <= 0 {
		return errors.New("polling.slow_interval must be greater than 0")
	}

	if c.Polling.ReconnectDelay.Duration <= 0 {
		return errors.New("polling.reconnect_delay must be greater than 0")
	}

	if strings.TrimSpace(c.MQTT.TopicPrefix) == "" {
		return errors.New("mqtt.topic_prefix is required")
	}

	if strings.TrimSpace(c.HTTP.Listen) == "" {
		return errors.New("http.listen is required")
	}

	if level := strings.ToLower(strings.TrimSpace(c.Logging.Level)); level == "" {
		return errors.New("logging.level is required")
	}

	if id := c.StormCharge.Device; id != "" {
		if _, ok := devices[id]; !ok {
			return fmt.Errorf("storm_charge.device names device %q, which does not exist", id)
		}
	}
	if c.StormCharge.TargetSOC < 50 || c.StormCharge.TargetSOC > 100 {
		return errors.New("storm_charge.target_soc must be between 50 and 100")
	}
	if c.StormCharge.MaxCurrentA <= 0 || c.StormCharge.MaxCurrentA > 120 {
		return errors.New("storm_charge.max_current_a must be greater than 0 and at most 120")
	}
	if c.StormCharge.Timeout.Duration < 5*time.Minute || c.StormCharge.Timeout.Duration > 24*time.Hour {
		return errors.New("storm_charge.timeout must be between 5m and 24h")
	}

	if reserve := c.System.ReserveSOC(); reserve < 0 || reserve > 50 {
		return errors.New("system.battery_reserve_soc must be between 0 and 50")
	}
	if c.System.BatteryCapacityAh < 0 || c.System.BatteryCapacityAh > 100000 {
		return errors.New("system.battery_capacity_ah must be between 0 and 100000")
	}
	if c.System.CounterEnabled() && c.System.BatteryCapacityAh == 0 {
		return errors.New("system.battery_mode counter needs system.battery_capacity_ah")
	}

	if err := c.Tariff.validate(); err != nil {
		return err
	}
	if site := c.Site; (site.Latitude != 0 || site.Longitude != 0) && !site.Site().Valid() {
		return errors.New("site: latitude must be within ±90 and longitude within ±180")
	}
	if country := c.Site.Country; country != "" && (len(country) != 2 || strings.ToUpper(country) != country) {
		return fmt.Errorf("site.country %q must be a two-letter country code, such as UA", country)
	}
	for i, source := range c.Outages.Sources {
		if err := source.Validate(c.Site.Site()); err != nil {
			return fmt.Errorf("outages.sources[%d]: %w", i, err)
		}
	}
	if c.StormCharge.Night.FullBeforeOutage && !c.Outages.Enabled() {
		return errors.New("storm_charge.night.full_before_outage needs an outage source (outages.sources)")
	}
	if before := c.StormCharge.BeforeOutage; before != (OutageChargeConfig{}) {
		if before.TargetSOC != 0 && (before.TargetSOC < 50 || before.TargetSOC > 100) {
			return errors.New("storm_charge.before_outage.target_soc must be between 50 and 100, or 0 for storm_charge.target_soc")
		}
		if before.MaxCurrentA < 0 || before.MaxCurrentA > 120 {
			return errors.New("storm_charge.before_outage.max_current_a must be at most 120, or 0 for storm_charge.max_current_a")
		}
		if before.Enabled && !c.Outages.Enabled() {
			return errors.New("storm_charge.before_outage needs an outage source (outages.sources)")
		}
		if before.FinishBeforeMinutes < 0 || before.FinishBeforeMinutes > 360 {
			return errors.New("storm_charge.before_outage.finish_before_minutes must be between 0 and 360")
		}
	}
	if night := c.StormCharge.Night; night != (NightChargeConfig{}) {
		if night.TargetSOC != 0 && (night.TargetSOC < 50 || night.TargetSOC > 100) {
			return errors.New("storm_charge.night.target_soc must be between 50 and 100, or 0 for storm_charge.target_soc")
		}
		if night.MaxCurrentA < 0 || night.MaxCurrentA > 120 {
			return errors.New("storm_charge.night.max_current_a must be at most 120, or 0 for storm_charge.max_current_a")
		}
		if tr, ok := c.Tariff.Tariff(); night.Enabled && (!ok || !tr.HasNight) {
			return errors.New("storm_charge.night needs a tariff with a night zone (tariff.night_start and night_end)")
		}
	}

	if d := c.ClockSync.MaxDrift.Duration; d != 0 && (d < MinClockMaxDrift || d > MaxClockMaxDrift) {
		return fmt.Errorf("clock_sync.max_drift must be between %s and %s, or empty for %s", MinClockMaxDrift, MaxClockMaxDrift, DefaultClockMaxDrift)
	}

	if c.History.MinuteRetentionDays < 0 || c.History.MinuteRetentionDays > 3650 {
		return errors.New("history.minute_retention_days must be between 1 and 3650, or 0 for the default")
	}

	return nil
}

// Validate checks the settings of one connection.
func (c SerialConfig) Validate() error {
	if strings.TrimSpace(c.Port) == "" {
		return errors.New("port is required")
	}
	if c.BaudRate <= 0 {
		return errors.New("baud_rate must be greater than 0")
	}
	if c.DataBits < 5 || c.DataBits > 8 {
		return errors.New("data_bits must be between 5 and 8")
	}
	if c.StopBits < 1 || c.StopBits > 2 {
		return errors.New("stop_bits must be 1 or 2")
	}
	mode, err := c.ConnectionMode()
	if err != nil {
		return err
	}
	if mode.IsBluetooth() {
		if err := c.validateBLE(mode); err != nil {
			return err
		}
	}
	if mode == ConnectionModeSolarmanV5 && c.LoggerSerial == 0 {
		return errors.New("logger_serial is required for network_protocol solarman_v5")
	}
	if parity := strings.ToUpper(strings.TrimSpace(c.Parity)); parity != "N" && parity != "E" && parity != "O" {
		return errors.New("parity must be N, E, or O")
	}
	if c.Timeout.Duration <= 0 {
		return errors.New("timeout must be greater than 0")
	}
	return nil
}

func (c SerialConfig) validateBLE(mode ConnectionMode) error {
	if strings.TrimSpace(c.BLEAddress) == "" {
		return fmt.Errorf("ble_address is required for network_protocol %s", mode)
	}
	if _, err := esphome.ParseMAC(c.BLEAddress); err != nil {
		return fmt.Errorf("ble_address: %w", err)
	}
	if c.APIKey != "" && mode == ConnectionModeESPHomeBLE {
		if _, err := esphome.DecodeKey(c.APIKey); err != nil {
			return fmt.Errorf("api_key: %w", err)
		}
	}
	if _, err := esphome.ParseUUID(c.BLENotifyUUIDOrDefault()); err != nil {
		return fmt.Errorf("ble_notify_uuid: %w", err)
	}
	if _, err := esphome.ParseUUID(c.BLEWriteUUIDOrDefault()); err != nil {
		return fmt.Errorf("ble_write_uuid: %w", err)
	}
	return nil
}

type ConnectionMode string

const (
	ConnectionModeRTU        ConnectionMode = "rtu"
	ConnectionModeRTUOverTCP ConnectionMode = "rtu_over_tcp"
	ConnectionModeModbusTCP  ConnectionMode = "modbus_tcp"
	// ConnectionModeESPHomeBLE sends Modbus RTU frames to a BLE device
	// through an ESPHome Bluetooth proxy.
	ConnectionModeESPHomeBLE ConnectionMode = "esphome_ble"
	// ConnectionModeSolarmanV5 sends Modbus RTU frames wrapped in the
	// Solarman V5 protocol to a Solarman WiFi data logger.
	ConnectionModeSolarmanV5 ConnectionMode = "solarman_v5"
	// ConnectionModeBlueZBLE sends Modbus RTU frames to a BLE device
	// through the host's own Bluetooth adapter and BlueZ.
	ConnectionModeBlueZBLE ConnectionMode = "bluez_ble"
)

// IsBluetooth reports whether the mode reaches a BLE device, which answers
// slave ID 0 and whose link fails for reasons outside the process.
func (m ConnectionMode) IsBluetooth() bool {
	return m == ConnectionModeESPHomeBLE || m == ConnectionModeBlueZBLE
}

// BlueZAdapter returns the adapter name of a bluez_ble port, such as hci0.
func BlueZAdapter(port string) (string, bool) {
	name := strings.TrimSpace(port)
	if len(name) < 4 || !strings.HasPrefix(name, "hci") {
		return "", false
	}
	for _, r := range name[3:] {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	return name, true
}

// busAllowsAddressZero reports whether devices on the bus may use slave ID 0
// at all. Over BLE a device answers it, a Seplos BMS V3 with its system data.
// In Modbus on a wire it is the broadcast address, but another protocol may
// have a device there: the app checks that against the profile.
func (c Config) busAllowsAddressZero(id string) bool {
	bus, ok := c.Bus(id)
	if !ok {
		return false
	}
	mode, err := bus.ConnectionMode()
	return err == nil && (mode.IsBluetooth() || mode == ConnectionModeRTU || mode == ConnectionModeRTUOverTCP)
}

// ESPHomeAddress returns host:port of an esphome:// port.
func ESPHomeAddress(port string) (string, bool) {
	port = strings.TrimSpace(port)
	if !strings.HasPrefix(port, "esphome://") {
		return "", false
	}
	address := strings.TrimSpace(strings.TrimPrefix(port, "esphome://"))
	return address, address != ""
}

func (c SerialConfig) ConnectionMode() (ConnectionMode, error) {
	protocol := strings.ToLower(strings.TrimSpace(c.NetworkProtocol))
	if _, ok := ESPHomeAddress(c.Port); ok && (protocol == "" || protocol == "rtu") {
		protocol = string(ConnectionModeESPHomeBLE)
	}
	switch protocol {
	case "esphome_ble", "esphome-ble":
		if _, ok := ESPHomeAddress(c.Port); !ok {
			return "", errors.New("network_protocol esphome_ble requires a port such as esphome://proxy.local:6053")
		}
		return ConnectionModeESPHomeBLE, nil
	case "", "rtu":
		if _, ok := TCPAddress(c.Port); ok {
			return ConnectionModeRTUOverTCP, nil
		}
		if isTCPPort(c.Port) {
			return "", errors.New("port: tcp endpoint must include host:port")
		}
		return ConnectionModeRTU, nil
	case "rtu_over_tcp", "rtu-over-tcp":
		if _, ok := TCPAddress(c.Port); !ok {
			return "", errors.New("network_protocol rtu_over_tcp requires a port starting with tcp://")
		}
		return ConnectionModeRTUOverTCP, nil
	case "modbus_tcp", "modbus-tcp", "tcp":
		if _, ok := TCPAddress(c.Port); !ok {
			return "", errors.New("network_protocol modbus_tcp requires a port starting with tcp://")
		}
		return ConnectionModeModbusTCP, nil
	case "solarman_v5", "solarman-v5", "solarman":
		if _, ok := TCPAddress(c.Port); !ok {
			return "", errors.New("network_protocol solarman_v5 requires a port such as tcp://192.168.1.50:8899")
		}
		return ConnectionModeSolarmanV5, nil
	case "bluez_ble", "bluez-ble":
		if _, ok := BlueZAdapter(c.Port); !ok {
			return "", errors.New("network_protocol bluez_ble requires the Bluetooth adapter as the port, such as hci0")
		}
		return ConnectionModeBlueZBLE, nil
	default:
		return "", errors.New("network_protocol must be rtu, rtu_over_tcp, modbus_tcp, solarman_v5, esphome_ble, or bluez_ble")
	}
}

func TCPAddress(port string) (string, bool) {
	port = strings.TrimSpace(port)
	switch {
	case strings.HasPrefix(port, "tcp://"):
		address := strings.TrimSpace(strings.TrimPrefix(port, "tcp://"))
		return address, address != ""
	case strings.HasPrefix(port, "tcp:"):
		address := strings.TrimSpace(strings.TrimPrefix(port, "tcp:"))
		return address, address != ""
	default:
		return "", false
	}
}

func isTCPPort(port string) bool {
	port = strings.TrimSpace(port)
	return strings.HasPrefix(port, "tcp://") || strings.HasPrefix(port, "tcp:")
}

func (t TariffConfig) validate() error {
	if t == (TariffConfig{}) {
		return nil
	}
	if t.DayPrice <= 0 || t.DayPrice > 1000 || t.NightPrice < 0 || t.NightPrice > 1000 {
		return errors.New("tariff: day_price must be greater than 0, and the prices at most 1000")
	}
	if len(t.Currency) > 8 {
		return errors.New("tariff.currency must be at most 8 characters, such as UAH")
	}
	start, hasStart, err := tariff.ParseHour(t.NightStart)
	if err != nil {
		return fmt.Errorf("tariff.night_start: %w", err)
	}
	end, hasEnd, err := tariff.ParseHour(t.NightEnd)
	if err != nil {
		return fmt.Errorf("tariff.night_end: %w", err)
	}
	if hasStart != hasEnd {
		return errors.New("tariff: set both night_start and night_end, or neither")
	}
	if hasStart && start == end {
		return errors.New("tariff: night_start and night_end must differ")
	}
	if !hasStart && t.NightPrice != 0 {
		return errors.New("tariff.night_price needs night_start and night_end")
	}
	return nil
}

// Tariff returns the configured tariff; ok is false when none is set.
func (t TariffConfig) Tariff() (tariff.Tariff, bool) {
	if !t.Enabled() {
		return tariff.Tariff{}, false
	}
	start, hasNight, _ := tariff.ParseHour(t.NightStart)
	end, _, _ := tariff.ParseHour(t.NightEnd)
	return tariff.Tariff{
		Currency: t.Currency, DayPrice: t.DayPrice, NightPrice: t.NightPrice,
		NightStart: start, NightEnd: end, HasNight: hasNight,
	}, true
}
