package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/state"
)

func TestShouldTriggerWatchdogAfterStall(t *testing.T) {
	runtimeState := state.New()
	lastSuccess := time.Date(2026, time.March, 29, 12, 0, 0, 0, time.UTC)
	runtimeState.SetServiceStatus("modbus", "error", false, "serial: timeout", lastSuccess)

	app := &App{
		cfg: config.Config{
			Polling: config.PollingConfig{
				FastInterval: config.Duration{Duration: 15 * time.Second},
				SlowInterval: config.Duration{Duration: 60 * time.Second},
			},
		},
		runtimeState: runtimeState,
	}

	trigger, stalledFor, service := app.shouldTriggerWatchdog(lastSuccess.Add(3 * time.Minute))
	if !trigger {
		t.Fatalf("expected watchdog trigger, got false")
	}
	if stalledFor < 2*time.Minute {
		t.Fatalf("expected stalled duration to be above threshold, got %s", stalledFor)
	}
	if service.Status != "error" {
		t.Fatalf("expected modbus error status, got %q", service.Status)
	}
}

func TestShouldNotTriggerWatchdogWithoutSuccessfulRead(t *testing.T) {
	runtimeState := state.New()
	runtimeState.SetServiceStatus("modbus", "error", false, "serial: timeout", time.Time{})

	app := &App{
		cfg: config.Config{
			Polling: config.PollingConfig{
				FastInterval: config.Duration{Duration: 15 * time.Second},
				SlowInterval: config.Duration{Duration: 60 * time.Second},
			},
		},
		runtimeState: runtimeState,
	}

	trigger, _, _ := app.shouldTriggerWatchdog(time.Now().UTC().Add(10 * time.Minute))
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
	cfg.Device.Driver = ""
	cfg.Device.InverterType = "three_phase"
	if err := app.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}

	drv := app.GetDriver()
	if drv == nil || drv.Name() != "srne" || drv.Profile() != "spi_h3p" {
		t.Fatalf("GetDriver() = %#v, want srne/spi_h3p", drv)
	}
	saved, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if saved.Device.Driver != "srne" {
		t.Fatalf("saved driver = %q, want the resolved default %q", saved.Device.Driver, "srne")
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
		cfg.Device.Driver = tc.driver
		cfg.Device.InverterType = tc.profile
		if err := app.UpdateConfig(cfg); err == nil {
			t.Fatalf("UpdateConfig(%s/%s) expected an error", tc.driver, tc.profile)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("rejected configuration must not be saved, stat error = %v", err)
	}
}
