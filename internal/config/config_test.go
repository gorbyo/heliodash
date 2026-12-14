package config

import (
	"os"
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
		Driver: "modbus", Profile: "eastron_sdm120", TopicPrefix: "meters/grid",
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

func TestParseConvertsSingleDeviceLayout(t *testing.T) {
	t.Parallel()

	cfg, migrated, err := Parse([]byte(`
device:
  name: srne-main
  slave_id: 3
  driver: srne
  inverter_type: spi_h3p
serial:
  port: tcp://10.45.6.12:8001
  network_protocol: modbus_tcp
  timeout: 5s
mqtt:
  topic_prefix: srne/srne-main
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if !migrated {
		t.Fatal("single-device layout was not reported as converted")
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("converted config is invalid: %v", err)
	}

	bus := cfg.Buses[0]
	if len(cfg.Buses) != 1 || bus.ID != "main" || bus.Port != "tcp://10.45.6.12:8001" ||
		bus.NetworkProtocol != "modbus_tcp" || bus.Timeout.Duration != 5*time.Second || bus.BaudRate != 9600 {
		t.Fatalf("buses = %+v", cfg.Buses)
	}
	want := DeviceConfig{
		ID: "srne_main", Name: "srne-main", Bus: "main", SlaveID: 3,
		Driver: "srne", Profile: "spi_h3p", TopicPrefix: "srne/srne-main",
	}
	if len(cfg.Devices) != 1 || cfg.Devices[0] != want {
		t.Fatalf("devices = %+v, want %+v", cfg.Devices, want)
	}
	// The device keeps the topics Home Assistant entities use.
	if got := cfg.DeviceTopicPrefix(cfg.Devices[0]); got != "srne/srne-main" {
		t.Fatalf("topic prefix = %q", got)
	}
}

func TestParseKeepsDefaultsOnlyForFilesWithoutLists(t *testing.T) {
	t.Parallel()

	cfg, migrated, err := Parse([]byte("mqtt:\n  broker: tcp://broker:1883\n"))
	if err != nil || migrated || len(cfg.Devices) != 1 || len(cfg.Buses) != 1 {
		t.Fatalf("file without lists: %+v, migrated %t, %v", cfg, migrated, err)
	}

	cfg, _, err = Parse([]byte("buses:\n  - id: other\n    port: /dev/ttyUSB1\n"))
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

func TestLoadOrCreateSavesConvertedFileWithBackup(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.yaml")
	legacy := "device:\n  name: srne-main\nserial:\n  port: /dev/ttyUSB3\n"
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, created, err := LoadOrCreate(path)
	if err != nil || created {
		t.Fatalf("LoadOrCreate() = created %t, %v", created, err)
	}
	if cfg.Buses[0].Port != "/dev/ttyUSB3" {
		t.Fatalf("bus port = %q", cfg.Buses[0].Port)
	}
	backup, err := os.ReadFile(LegacyBackupPath(path))
	if err != nil || string(backup) != legacy {
		t.Fatalf("backup = %q, %v", backup, err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "inverter_type") || !strings.Contains(string(saved), "buses:") {
		t.Fatalf("saved file is not in the new layout:\n%s", saved)
	}
	if _, migrated, err := LoadMigrating(path); err != nil || migrated {
		t.Fatalf("reloading the saved file: migrated %t, %v", migrated, err)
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
	if cfg.StormCharge.TargetSOC != 95 || cfg.StormCharge.MaxCurrentA != 50 || cfg.StormCharge.Timeout.Duration != 12*time.Hour {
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
		cfg, migrated, err := LoadMigrating(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if migrated {
			t.Fatalf("%s uses the single-device layout", path)
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(cfg.Devices) != 1 || cfg.Devices[0].Profile != "asp" {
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

func TestValidateESPHomeBLE(t *testing.T) {
	ble := func(edit func(*BusConfig, *DeviceConfig)) Config {
		cfg := Default()
		bus := BusConfig{ID: "seplos", SerialConfig: DefaultSerial()}
		bus.Port = "esphome://bt-proxy.local:6053"
		bus.BLEAddress = "C8:47:80:12:34:56"
		device := DeviceConfig{ID: "seplos", Name: "Seplos", Bus: "seplos", SlaveID: 0,
			Driver: "modbus", Profile: "seplos_bms_v3_system"}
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
		"missing address":   {func(b *BusConfig, _ *DeviceConfig) { b.BLEAddress = "" }, false},
		"bad address":       {func(b *BusConfig, _ *DeviceConfig) { b.BLEAddress = "C8:47:80" }, false},
		"short key":         {func(b *BusConfig, _ *DeviceConfig) { b.APIKey = "c2hvcnQ=" }, false},
		"bad uuid":          {func(b *BusConfig, _ *DeviceConfig) { b.BLEWriteUUID = "xyz" }, false},
		"tcp port":          {func(b *BusConfig, _ *DeviceConfig) { b.NetworkProtocol = "esphome_ble"; b.Port = "tcp://1.2.3.4:6053" }, false},
		"slave 0 on a wire": {func(b *BusConfig, _ *DeviceConfig) { b.Port = "tcp://1.2.3.4:502"; b.BLEAddress = "" }, false},
	}
	for name, tc := range cases {
		if err := ble(tc.edit).Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: error = %v, want ok %v", name, err, tc.ok)
		}
	}
}
