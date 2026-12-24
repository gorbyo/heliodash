// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package config

import (
	"errors"
	"github.com/gorbyo/heliodash/internal/outages"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSaveAndLoadRoundTrip(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := Default()
	cfg.Buses = append(cfg.Buses, BusConfig{ID: "gateway", SerialConfig: DefaultSerial()})
	cfg.Buses[1].Port = "tcp://192.168.6.50:502"
	cfg.Buses[1].NetworkProtocol = "modbus_tcp"
	cfg.Devices = append(cfg.Devices, DeviceConfig{
		ID: "meter", Name: "Grid meter", Bus: "gateway", SlaveID: 2,
		Profile: "eastron/sdm120", TopicPrefix: "meters/grid",
	})
	cfg.System.Grid = []string{"meter"}
	cfg.Polling.FastInterval = Duration{Duration: 20 * time.Second}

	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if len(loaded.Buses) != 2 || loaded.Buses[1] != cfg.Buses[1] {
		t.Fatalf("buses = %+v, want %+v", loaded.Buses, cfg.Buses)
	}
	if len(loaded.Devices) != 2 || loaded.Devices[1] != cfg.Devices[1] {
		t.Fatalf("devices = %+v, want %+v", loaded.Devices, cfg.Devices)
	}
	if len(loaded.System.Grid) != 1 || loaded.System.Grid[0] != "meter" {
		t.Fatalf("system = %+v", loaded.System)
	}
	if loaded.Polling.FastInterval.Duration != cfg.Polling.FastInterval.Duration || loaded.StormCharge != cfg.StormCharge {
		t.Fatalf("polling or storm charge mismatch: %+v", loaded)
	}
}

func TestParseRejectsSingleDeviceLayout(t *testing.T) {
	t.Parallel()

	for _, data := range []string{
		"device:\n  name: srne-main\n  inverter_type: asp\nserial:\n  port: /dev/ttyUSB0\n",
		"serial:\n  port: /dev/ttyUSB0\n",
	} {
		if _, err := Parse([]byte(data)); !errors.Is(err, ErrSingleDeviceLayout) {
			t.Errorf("Parse(%q) error = %v, want ErrSingleDeviceLayout", data, err)
		}
	}
}

func TestParseKeepsDefaultsOnlyForFilesWithoutLists(t *testing.T) {
	t.Parallel()

	cfg, err := Parse([]byte("mqtt:\n  broker: tcp://broker:1883\n"))
	if err != nil || len(cfg.Devices) != 1 || len(cfg.Buses) != 1 {
		t.Fatalf("file without lists: %+v, %v", cfg, err)
	}

	cfg, err = Parse([]byte("buses:\n  - id: other\n    port: /dev/ttyUSB1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Devices) != 0 {
		t.Fatalf("default device kept next to a buses list: %+v", cfg.Devices)
	}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "device") {
		t.Fatalf("Validate() = %v, want a missing-device error", err)
	}
}

func TestValidateDevicesAndBuses(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*Config){
		"no buses":         func(c *Config) { c.Buses = nil },
		"no devices":       func(c *Config) { c.Devices = nil },
		"bad bus id":       func(c *Config) { c.Buses[0].ID = "Main" },
		"duplicate bus":    func(c *Config) { c.Buses = append(c.Buses, c.Buses[0]) },
		"bad parity":       func(c *Config) { c.Buses[0].Parity = "X" },
		"tcp on local":     func(c *Config) { c.Buses[0].NetworkProtocol = "modbus_tcp" },
		"empty tcp":        func(c *Config) { c.Buses[0].Port = "tcp://" },
		"bad device id":    func(c *Config) { c.Devices[0].ID = "my inverter" },
		"no name":          func(c *Config) { c.Devices[0].Name = " " },
		"unknown bus":      func(c *Config) { c.Devices[0].Bus = "other" },
		"slave zero":       func(c *Config) { c.Devices[0].SlaveID = 0 },
		"slave too high":   func(c *Config) { c.Devices[0].SlaveID = 248 },
		"duplicate device": func(c *Config) { c.Devices = append(c.Devices, c.Devices[0]) },
		"same address": func(c *Config) {
			c.Devices = append(c.Devices, DeviceConfig{ID: "meter", Name: "m", Bus: "main", SlaveID: 1})
		},
		"same topics": func(c *Config) {
			c.Devices = append(c.Devices, DeviceConfig{ID: "meter", Name: "m", Bus: "main", SlaveID: 2, TopicPrefix: "solargo/inverter"})
		},
		"unknown system device": func(c *Config) { c.System.Grid = []string{"meter"} },
		"storm current":         func(c *Config) { c.StormCharge.MaxCurrentA = 121 },
	}
	for name, change := range cases {
		cfg := Default()
		change(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: Validate() accepted %+v", name, cfg)
		}
	}
	if err := Default().Validate(); err != nil {
		t.Fatalf("default config is invalid: %v", err)
	}
}

func TestStormChargeDefaults(t *testing.T) {
	t.Parallel()

	cfg := Default()
	if cfg.StormCharge.TargetSOC != 95 || cfg.StormCharge.MaxCurrentA != 50 || cfg.StormCharge.Timeout.Duration != 4*time.Hour {
		t.Fatalf("unexpected storm charge defaults: %#v", cfg.StormCharge)
	}
}

func TestConnectionModes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		port, protocol string
		want           ConnectionMode
	}{
		{"tcp://192.168.6.50:502", "rtu", ConnectionModeRTUOverTCP},
		{"tcp://192.168.6.50:502", "modbus_tcp", ConnectionModeModbusTCP},
		{"/dev/ttyUSB0", "", ConnectionModeRTU},
	}
	for _, tc := range cases {
		serial := DefaultSerial()
		serial.Port, serial.NetworkProtocol = tc.port, tc.protocol
		if mode, err := serial.ConnectionMode(); err != nil || mode != tc.want {
			t.Errorf("%s/%s: ConnectionMode() = %q, %v; want %q", tc.port, tc.protocol, mode, err, tc.want)
		}
	}
}

func TestDeviceTopicPrefix(t *testing.T) {
	t.Parallel()

	cfg := Default()
	cfg.MQTT.TopicPrefix = "solar/"
	if got := cfg.DeviceTopicPrefix(DeviceConfig{ID: "meter"}); got != "solar/meter" {
		t.Fatalf("default prefix = %q", got)
	}
	if got := cfg.DeviceTopicPrefix(DeviceConfig{ID: "meter", TopicPrefix: "grid/meter/"}); got != "grid/meter" {
		t.Fatalf("explicit prefix = %q", got)
	}
}

// TestShippedConfigsLoad keeps the example configurations in the current
// layout and valid.
func TestShippedConfigsLoad(t *testing.T) {
	for _, path := range []string{
		"../../configs/config.example.yaml",
		"../../deploy/docker/config.yaml",
	} {
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(cfg.Devices) != 1 || cfg.Devices[0].Profile != "srne/asp" || cfg.Devices[0].LegacyDriver != "" {
			t.Fatalf("%s devices = %#v", path, cfg.Devices)
		}
	}
}

func TestValidateBatteryMode(t *testing.T) {
	for mode, ok := range map[string]bool{"": true, "standard": true, "custom": true, "bms": false} {
		cfg := Default()
		cfg.System.BatteryMode = mode
		if err := cfg.Validate(); (err == nil) != ok {
			t.Errorf("battery_mode %q: error = %v, want ok %v", mode, err, ok)
		}
	}
}

func TestValidateReservesSystemTopics(t *testing.T) {
	cases := map[string]func(*DeviceConfig){
		"reserved id":     func(d *DeviceConfig) { d.ID = SystemDeviceID },
		"device system":   func(d *DeviceConfig) { d.ID = "system" },
		"explicit prefix": func(d *DeviceConfig) { d.TopicPrefix = "heliodash/system/" },
	}
	for name, edit := range cases {
		cfg := Default()
		cfg.MQTT.TopicPrefix = "heliodash"
		edit(&cfg.Devices[0])
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want an error", name)
		}
	}
}

func TestValidateStormChargeDevice(t *testing.T) {
	cfg := Default()
	cfg.StormCharge.Device = "inverter"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() with an existing device = %v", err)
	}
	cfg.StormCharge.Device = "missing"
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() accepted a storm charge device that does not exist")
	}
}

func TestValidateSolarmanV5(t *testing.T) {
	cases := map[string]struct {
		port   string
		serial uint32
		ok     bool
	}{
		"logger":         {"tcp://192.168.1.50:8899", 2712345678, true},
		"no serial":      {"tcp://192.168.1.50:8899", 0, false},
		"serial port":    {"/dev/ttyUSB0", 2712345678, false},
		"no port number": {"tcp://192.168.1.50", 2712345678, true},
		"empty tcp":      {"tcp://", 2712345678, false},
	}
	for name, tc := range cases {
		serial := DefaultSerial()
		serial.Port = tc.port
		serial.NetworkProtocol = "solarman_v5"
		serial.LoggerSerial = tc.serial
		err := serial.Validate()
		if (err == nil) != tc.ok {
			t.Errorf("%s: error = %v, want ok %v", name, err, tc.ok)
		}
		if err == nil {
			if mode, _ := serial.ConnectionMode(); mode != ConnectionModeSolarmanV5 {
				t.Errorf("%s: mode = %q, want %q", name, mode, ConnectionModeSolarmanV5)
			}
		}
	}
}

func TestValidateESPHomeBLE(t *testing.T) {
	ble := func(edit func(*BusConfig, *DeviceConfig)) Config {
		cfg := Default()
		bus := BusConfig{ID: "seplos", SerialConfig: DefaultSerial()}
		bus.Port = "esphome://bt-proxy.local:6053"
		bus.BLEAddress = "C8:47:80:12:34:56"
		device := DeviceConfig{ID: "seplos", Name: "Seplos", Bus: "seplos", SlaveID: 0,
			Profile: "seplos/bms_v3_system"}
		edit(&bus, &device)
		cfg.Buses = append(cfg.Buses, bus)
		cfg.Devices = append(cfg.Devices, device)
		return cfg
	}
	cases := map[string]struct {
		edit func(*BusConfig, *DeviceConfig)
		ok   bool
	}{
		"port implies the protocol, slave 0": {func(*BusConfig, *DeviceConfig) {}, true},
		"explicit protocol and key": {func(b *BusConfig, _ *DeviceConfig) {
			b.NetworkProtocol = "esphome_ble"
			b.APIKey = "dGhpcyBpcyBhIDMyIGJ5dGUga2V5IGZvciB0ZXN0cyE="
		}, true},
		"missing address":       {func(b *BusConfig, _ *DeviceConfig) { b.BLEAddress = "" }, false},
		"bad address":           {func(b *BusConfig, _ *DeviceConfig) { b.BLEAddress = "C8:47:80" }, false},
		"short key":             {func(b *BusConfig, _ *DeviceConfig) { b.APIKey = "c2hvcnQ=" }, false},
		"bad uuid":              {func(b *BusConfig, _ *DeviceConfig) { b.BLEWriteUUID = "xyz" }, false},
		"tcp port":              {func(b *BusConfig, _ *DeviceConfig) { b.NetworkProtocol = "esphome_ble"; b.Port = "tcp://1.2.3.4:6053" }, false},
		"slave 0 on a wire":     {func(b *BusConfig, _ *DeviceConfig) { b.Port = "tcp://1.2.3.4:502"; b.BLEAddress = "" }, false},
		"host adapter, slave 0": {func(b *BusConfig, _ *DeviceConfig) { b.NetworkProtocol = "bluez_ble"; b.Port = "hci0" }, true},
		"host adapter, no address": {func(b *BusConfig, _ *DeviceConfig) {
			b.NetworkProtocol = "bluez_ble"
			b.Port = "hci1"
			b.BLEAddress = ""
		}, false},
		"host adapter, bad name": {func(b *BusConfig, _ *DeviceConfig) { b.NetworkProtocol = "bluez_ble"; b.Port = "/dev/hci0" }, false},
		"host adapter, no key check": {func(b *BusConfig, _ *DeviceConfig) {
			b.NetworkProtocol = "bluez_ble"
			b.Port = "hci0"
			b.APIKey = "c2hvcnQ="
		}, true},
	}
	for name, tc := range cases {
		if err := ble(tc.edit).Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: error = %v, want ok %v", name, err, tc.ok)
		}
	}
}

func TestClockSyncMaxDrift(t *testing.T) {
	cfg := Default()
	if got := cfg.ClockSync.MaxDriftOrDefault(); got != DefaultClockMaxDrift {
		t.Fatalf("default max drift %s", got)
	}
	for _, d := range []time.Duration{5 * time.Second, 11 * time.Minute} {
		cfg.ClockSync = ClockSyncConfig{Auto: true, MaxDrift: Duration{Duration: d}}
		if err := cfg.Validate(); err == nil {
			t.Errorf("max_drift %s accepted", d)
		}
	}
	cfg.ClockSync = ClockSyncConfig{Auto: true, MaxDrift: Duration{Duration: time.Minute}}
	if err := cfg.Validate(); err != nil {
		t.Errorf("max_drift 1m refused: %v", err)
	}
}

func TestTariffValidation(t *testing.T) {
	ok := []TariffConfig{
		{},
		{Currency: "UAH", DayPrice: 4.32},
		{Currency: "UAH", DayPrice: 4.32, NightPrice: 2.16, NightStart: "23:00", NightEnd: "07:00"},
	}
	for _, tc := range ok {
		if err := tc.validate(); err != nil {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	bad := []TariffConfig{
		{NightPrice: 2},
		{DayPrice: 4, NightPrice: 2},
		{DayPrice: 4, NightStart: "23:00"},
		{DayPrice: 4, NightStart: "23:30", NightEnd: "07:00"},
		{DayPrice: 4, NightStart: "07:00", NightEnd: "07:00"},
	}
	for _, tc := range bad {
		if err := tc.validate(); err == nil {
			t.Errorf("%+v accepted", tc)
		}
	}
	tr, enabled := TariffConfig{DayPrice: 4.32, NightPrice: 2.16, NightStart: "23:00", NightEnd: "07:00"}.Tariff()
	if !enabled || !tr.HasNight || tr.NightStart != 23 || tr.NightEnd != 7 {
		t.Errorf("tariff %+v", tr)
	}
}

func TestNightCharge(t *testing.T) {
	cfg := Default()
	cfg.StormCharge.Night = NightChargeConfig{Enabled: true}
	if err := cfg.Validate(); err == nil {
		t.Fatal("night charging without a night zone accepted")
	}
	cfg.Tariff = TariffConfig{DayPrice: 4.32, NightPrice: 2.16, NightStart: "23:00", NightEnd: "07:00"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if target, current := cfg.StormCharge.NightTarget(); target != cfg.StormCharge.TargetSOC || current != cfg.StormCharge.MaxCurrentA {
		t.Errorf("defaults %d %v", target, current)
	}
	cfg.StormCharge.Night.TargetSOC, cfg.StormCharge.Night.MaxCurrentA = 90, 30
	if target, current := cfg.StormCharge.NightTarget(); target != 90 || current != 30 {
		t.Errorf("own %d %v", target, current)
	}
	cfg.StormCharge.Night.TargetSOC = 40
	if err := cfg.Validate(); err == nil {
		t.Error("night target 40 accepted")
	}
}

func TestBeforeOutageFinish(t *testing.T) {
	if got := (OutageChargeConfig{}).FinishBefore(); got != 15*time.Minute {
		t.Errorf("default %v", got)
	}
	if got := (OutageChargeConfig{FinishBeforeMinutes: 75}).FinishBefore(); got != 75*time.Minute {
		t.Errorf("75 min: %v", got)
	}
	cfg := Default()
	cfg.Outages.Sources = []outages.SourceConfig{{Type: outages.TypeICal, URL: "https://example.com/a.ics"}}
	cfg.StormCharge.BeforeOutage = OutageChargeConfig{Enabled: true, FinishBeforeMinutes: 400}
	if cfg.Validate() == nil {
		t.Error("400 minutes accepted")
	}
}

func TestBeforeOutageCharge(t *testing.T) {
	cfg := Default()
	cfg.StormCharge.BeforeOutage = OutageChargeConfig{Enabled: true}
	if err := cfg.Validate(); err == nil {
		t.Fatal("charging before an outage without a source accepted")
	}
	cfg.Outages.Sources = []outages.SourceConfig{{Type: outages.TypeICal, URL: "https://example.com/a.ics"}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if target, current := cfg.StormCharge.BeforeOutageTarget(); target != cfg.StormCharge.TargetSOC || current != cfg.StormCharge.MaxCurrentA {
		t.Errorf("defaults %d %v", target, current)
	}
	cfg.StormCharge.BeforeOutage.TargetSOC = 101
	if err := cfg.Validate(); err == nil {
		t.Error("target 101 accepted")
	}
}

func TestBatteryCounterMode(t *testing.T) {
	cfg := Default()
	cfg.System.BatteryMode = BatteryModeCounter
	if err := cfg.Validate(); err == nil {
		t.Fatal("counter without a capacity accepted")
	}
	cfg.System.BatteryCapacityAh = 918
	if err := cfg.Validate(); err != nil || !cfg.System.CounterEnabled() {
		t.Fatalf("counter mode: %v, enabled %v", err, cfg.System.CounterEnabled())
	}
	if _, _, _, ok := cfg.System.FullCondition(); ok {
		t.Error("a full condition without a voltage")
	}
	cfg.System.BatteryFullVoltage = 54.8
	if v, current, hold, ok := cfg.System.FullCondition(); !ok || v != 54.8 || current != 918*DefaultTailCurrentShare || hold != DefaultBatteryFullMinutes*time.Minute {
		t.Errorf("defaults %v %v %v %v", v, current, hold, ok)
	}

	// The flag of before is the counter mode.
	legacy := Default()
	legacy.System.BatteryCounter, legacy.System.BatteryCapacityAh = true, 918
	if legacy.System.BatteryModeOrDefault() != BatteryModeCounter || legacy.Validate() != nil {
		t.Errorf("legacy flag: mode %q", legacy.System.BatteryModeOrDefault())
	}
	legacy.System.BatteryMode = BatteryModeCustom
	if legacy.Validate() == nil {
		t.Error("the flag with the custom mode accepted")
	}
}

func TestMode(t *testing.T) {
	cfg := Default()
	if !cfg.WritesAllowed() || cfg.ModeOrDefault() != ModeFull {
		t.Fatal("a configuration without a mode is not full")
	}
	cfg.Mode = ModeInformation
	if cfg.WritesAllowed() {
		t.Fatal("the information mode allows writes")
	}
	cfg.Mode = "readonly"
	if err := cfg.Validate(); err == nil {
		t.Fatal("an unknown mode was accepted")
	}
	created, _, err := LoadOrCreate(filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if created.Mode != ModeInformation {
		t.Fatalf("a new configuration has mode %q", created.Mode)
	}
}

// TestTopicPrefixOfNewAndOldConfigurations: a file without topic_prefix is
// from before the rename, and its Home Assistant entities stay.
func TestTopicPrefixOfNewAndOldConfigurations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for range 2 { // made, then read
		cfg, _, err := LoadOrCreate(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.MQTT.TopicPrefix != "heliodash" {
			t.Errorf("a new configuration publishes under %q", cfg.MQTT.TopicPrefix)
		}
	}
	old, err := Parse([]byte("mqtt:\n  broker: tcp://10.0.0.1:1883\n"))
	if err != nil {
		t.Fatal(err)
	}
	if old.MQTT.TopicPrefix != "solargo" {
		t.Errorf("the topics of an old configuration moved to %q", old.MQTT.TopicPrefix)
	}
}
