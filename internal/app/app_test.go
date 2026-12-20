package app

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/inverterclock"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

// watchdogApp returns an app with one device whose poller reported status.
func watchdogApp(status string, lastSuccess time.Time) *App {
	deviceState := state.New()
	deviceState.SetServiceStatus("modbus", status, false, "serial: timeout", lastSuccess)
	cfg := config.Default()
	cfg.Polling = config.PollingConfig{
		FastInterval: config.Duration{Duration: 15 * time.Second},
		SlowInterval: config.Duration{Duration: 60 * time.Second},
	}
	return &App{
		cfg:     cfg,
		devices: map[string]*device{cfg.Devices[0].ID: {state: deviceState}},
	}
}

func TestShouldTriggerWatchdogAfterStall(t *testing.T) {
	lastSuccess := time.Date(2026, time.March, 29, 12, 0, 0, 0, time.UTC)
	app := watchdogApp("error", lastSuccess)

	trigger, deviceID, stalledFor, service := app.shouldTriggerWatchdog(lastSuccess.Add(3 * time.Minute))
	if !trigger {
		t.Fatalf("expected watchdog trigger, got false")
	}
	if deviceID != "inverter" {
		t.Fatalf("stalled device = %q, want inverter", deviceID)
	}
	if stalledFor < 2*time.Minute {
		t.Fatalf("expected stalled duration to be above threshold, got %s", stalledFor)
	}
	if service.Status != "error" {
		t.Fatalf("expected modbus error status, got %q", service.Status)
	}
}

func TestShouldNotTriggerWatchdogWithoutSuccessfulRead(t *testing.T) {
	app := watchdogApp("error", time.Time{})

	trigger, _, _, _ := app.shouldTriggerWatchdog(time.Now().UTC().Add(10 * time.Minute))
	if trigger {
		t.Fatalf("expected watchdog to ignore startup failures without prior success")
	}
}

func TestModbusWatchdogThresholdHasFloor(t *testing.T) {
	cfg := config.Config{
		Polling: config.PollingConfig{
			SlowInterval: config.Duration{Duration: 20 * time.Second},
		},
	}

	got := modbusWatchdogThreshold(cfg)
	if got != 90*time.Second {
		t.Fatalf("expected 90s watchdog floor, got %s", got)
	}
}

func TestUpdateConfigResolvesDriverAndProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	app := &App{configPath: path}

	cfg := config.Default()
	cfg.Devices[0].Driver = ""
	cfg.Devices[0].Profile = "ASP_SH3"
	if err := app.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}

	drv := app.DeviceDriver("inverter")
	if drv == nil || drv.Name() != "srne" || drv.Profile() != "asp_sh3" {
		t.Fatalf("DeviceDriver() = %#v, want srne/asp_sh3", drv)
	}
	saved, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if saved.Devices[0].Driver != "srne" {
		t.Fatalf("saved driver = %q, want the resolved default %q", saved.Devices[0].Driver, "srne")
	}
}

func TestUpdateConfigBacksUpTheFileItReplaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	app := &App{configPath: path}
	backups := func() []string {
		matches, _ := filepath.Glob(filepath.Join(config.BackupDir(path), "config-*.yaml"))
		return matches
	}

	first := config.Default()
	if err := app.UpdateConfig(first); err != nil {
		t.Fatal(err)
	}
	if got := backups(); len(got) != 0 {
		t.Fatalf("backups after the first save = %v, want none", got)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	second := app.GetConfig()
	second.Devices = slices.Clone(second.Devices)
	second.Devices[0].Name = "House inverter"
	if err := app.UpdateConfig(second); err != nil {
		t.Fatal(err)
	}
	got := backups()
	if len(got) != 1 {
		t.Fatalf("backups after a change = %v, want one", got)
	}
	if data, _ := os.ReadFile(got[0]); string(data) != string(saved) {
		t.Fatal("the backup does not hold the replaced file")
	}

	if err := app.UpdateConfig(app.GetConfig()); err != nil {
		t.Fatal(err)
	}
	if got := backups(); len(got) != 1 {
		t.Fatalf("backups after a save without changes = %v, want still one", got)
	}
}

func TestUpdateConfigRejectsUnknownDriverOrProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	app := &App{configPath: path}

	for _, tc := range []struct{ driver, profile string }{
		{driver: "srne", profile: "split_phase"},
		{driver: "victron", profile: ""},
	} {
		cfg := config.Default()
		cfg.Devices[0].Driver = tc.driver
		cfg.Devices[0].Profile = tc.profile
		if err := app.UpdateConfig(cfg); err == nil {
			t.Fatalf("UpdateConfig(%s/%s) expected an error", tc.driver, tc.profile)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("rejected configuration must not be saved, stat error = %v", err)
	}
}

func twoDeviceConfig() config.Config {
	cfg := config.Default()
	meter := cfg.Devices[0]
	meter.ID, meter.Name, meter.SlaveID, meter.Profile = "second", "Second inverter", 2, "asp_sh3"
	cfg.Devices = append(cfg.Devices, meter)
	return cfg
}

func TestStormChargeDeviceSetting(t *testing.T) {
	app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}

	// Named, it wins over the first device that offers storm charge.
	cfg := twoDeviceConfig()
	cfg.StormCharge.Device = "inverter"
	if err := app.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}
	if got := app.StormDeviceID(); got != "inverter" {
		t.Fatalf("StormDeviceID() = %q, want the named inverter", got)
	}

	// Reordering the devices keeps it.
	cfg = app.GetConfig()
	cfg.Devices = []config.DeviceConfig{cfg.Devices[1], cfg.Devices[0]}
	if err := app.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}
	if got := app.StormDeviceID(); got != "inverter" {
		t.Fatalf("StormDeviceID() after reordering = %q, want inverter", got)
	}

	// Storm charge settings keep the device.
	if err := app.UpdateStormChargeSettings(stormcharge.Settings{TargetSOC: 90, MaxCurrentA: 40, Timeout: config.Duration{Duration: time.Hour}}); err != nil {
		t.Fatalf("UpdateStormChargeSettings() error = %v", err)
	}
	if got := app.GetConfig().StormCharge.Device; got != "inverter" {
		t.Fatalf("storm_charge.device after a settings change = %q, want inverter", got)
	}

	// A device that does not exist is refused.
	cfg = twoDeviceConfig()
	cfg.StormCharge.Device = "missing"
	if err := app.UpdateConfig(cfg); err == nil {
		t.Error("storm_charge.device naming a missing device was accepted")
	}

	// A device that cannot charge from the grid is kept, and offers no
	// storm charge, so that a configuration keeps working when its device
	// loses the feature.
	cfg = twoDeviceConfig()
	cfg.Devices = append(cfg.Devices, config.DeviceConfig{ID: "meter", Name: "Meter", Bus: "main", SlaveID: 3, Driver: "modbus", Profile: "eastron/sdm120"})
	cfg.StormCharge.Device = "meter"
	if err := app.UpdateConfig(cfg); err != nil {
		t.Fatalf("storm_charge.device naming a meter: %v", err)
	}
	if got := app.StormDeviceID(); got != "meter" {
		t.Fatalf("StormDeviceID() = %q, want meter", got)
	}
	if driver.HasFeature(app.DeviceDriver("meter"), driver.FeatureStormCharge) {
		t.Fatal("the meter offers storm charge")
	}
}

func TestUpdateConfigAddsAndRemovesDevices(t *testing.T) {
	app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}

	if err := app.UpdateConfig(twoDeviceConfig()); err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}
	if app.DeviceDriver("inverter") == nil || app.DeviceDriver("second") == nil {
		t.Fatal("both devices should have a driver")
	}
	if len(app.buses) != 1 {
		t.Fatalf("buses = %d, want one shared bus", len(app.buses))
	}
	first := app.devices["inverter"]
	// Storm charge runs on the first device that offers it.
	if got := app.StormDeviceID(); got != "second" {
		t.Fatalf("StormDeviceID() = %q, want second", got)
	}

	if err := app.UpdateConfig(config.Default()); err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}
	if app.DeviceDriver("second") != nil {
		t.Fatal("the removed device still has a driver")
	}
	if app.devices["inverter"] != first {
		t.Fatal("an unchanged device must keep its runtime")
	}
	if got := app.StormDeviceID(); got != "inverter" {
		t.Fatalf("StormDeviceID() = %q, want inverter", got)
	}
	if _, ok := app.DeviceSnapshot("second"); ok {
		t.Fatal("the removed device still has telemetry")
	}
}

func TestUpdateConfigRestartsDeviceMovedToAnotherBus(t *testing.T) {
	app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
	cfg := config.Default()
	if err := app.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	before := app.devices["inverter"]

	cfg.Buses = append(cfg.Buses, config.BusConfig{ID: "second", SerialConfig: config.DefaultSerial()})
	cfg.Buses[1].Port = "/dev/ttyUSB1"
	cfg.Devices[0].Bus = "second"
	if err := app.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if app.devices["inverter"] == before {
		t.Fatal("a device moved to another bus must get a new runtime")
	}
	if app.devices["inverter"].busID != "second" {
		t.Fatalf("bus = %q, want second", app.devices["inverter"].busID)
	}
}

func TestSystemTelemetryCombinesDevices(t *testing.T) {
	app := &App{configPath: filepath.Join(t.TempDir(), "config.yaml")}
	cfg := twoDeviceConfig()
	cfg.Devices[1].Profile = "asp"
	if err := app.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for id, watts := range map[string]float64{"inverter": 300, "second": 500} {
		reg := registers.Register{ID: "load_power", Name: "Load Power", Unit: "W", Canonical: "load_power"}
		app.devices[id].state.UpsertTelemetry([]registers.DecodedValue{{
			ID: reg.ID, Name: reg.Name, Unit: reg.Unit, Canonical: reg.Canonical,
			Value: watts, Rendered: strconv.FormatFloat(watts, 'f', 0, 64), UpdatedAt: now,
		}})
	}

	for _, value := range app.SystemTelemetry() {
		if value.ID == "load_power" {
			if value.Rendered != "800" {
				t.Fatalf("system load = %q, want 800", value.Rendered)
			}
			return
		}
	}
	t.Fatalf("system load_power missing: %#v", app.SystemTelemetry())
}

func TestCheckClockZoneRefusesADefaultUTC(t *testing.T) {
	t.Parallel()

	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}
	reykjavik, err := time.LoadLocation("Atlantic/Reykjavik")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		tz   string
		loc  *time.Location
		ok   bool
	}{
		{name: "UTC because nothing is set", tz: "", loc: time.UTC, ok: false},
		{name: "UTC set on purpose", tz: "UTC", loc: time.UTC, ok: true},
		{name: "local zone from the host", tz: "", loc: kyiv, ok: true},
		{name: "GMT all year", tz: "", loc: reykjavik, ok: true},
	} {
		err := checkClockZone(tc.tz, tc.loc)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok %t", tc.name, err, tc.ok)
		}
	}
}

func TestCheckClockOffsetRefusesAZoneSizedDifference(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 18, 21, 0, 0, 0, time.UTC)
	clock := func(at time.Time) inverterclock.DateTime {
		value := inverterclock.FromTime(at)
		value.Valid = true
		value.Formatted = at.Format("2006-01-02 15:04:05")
		return value
	}
	for _, tc := range []struct {
		name  string
		clock inverterclock.DateTime
		ok    bool
	}{
		{name: "a few seconds of drift", clock: clock(now.Add(-5 * time.Second)), ok: true},
		{name: "ten minutes ahead", clock: clock(now.Add(10 * time.Minute)), ok: true},
		{name: "two hours behind", clock: clock(now.Add(-2 * time.Hour)), ok: false},
		{name: "an hour ahead", clock: clock(now.Add(time.Hour)), ok: false},
		{name: "never set", clock: inverterclock.DateTime{Year: 2022, Month: 13, Day: 14}, ok: true},
	} {
		err := checkClockOffset(tc.clock, now, defaultMaxClockSyncOffset)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok %t", tc.name, err, tc.ok)
		}
	}
}
