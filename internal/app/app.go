package app

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/gorbyo/solargo/internal/buildinfo"
	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/driver"
	"github.com/gorbyo/solargo/internal/drivers/modbusprofile"
	_ "github.com/gorbyo/solargo/internal/drivers/srne" // registers the SRNE driver
	"github.com/gorbyo/solargo/internal/httpapi"
	"github.com/gorbyo/solargo/internal/inverterclock"
	modbussvc "github.com/gorbyo/solargo/internal/modbus"
	mqttsvc "github.com/gorbyo/solargo/internal/mqtt"
	"github.com/gorbyo/solargo/internal/state"
	"github.com/gorbyo/solargo/internal/stormcharge"
	"github.com/gorbyo/solargo/web"
)

type App struct {
	build      buildinfo.Info
	configPath string
	startedAt  time.Time
	assets     fs.FS

	mu           sync.RWMutex
	cfg          config.Config
	driver       driver.Driver
	runtimeState *state.Store
	modbus       *modbussvc.Service
	stormCharge  *stormcharge.Manager
	exit         func(int)
}

func New(configPath string, build buildinfo.Info) (*App, error) {
	assets, err := web.Assets()
	if err != nil {
		return nil, fmt.Errorf("load embedded web assets: %w", err)
	}

	return &App{
		build:        build,
		configPath:   configPath,
		startedAt:    time.Now(),
		assets:       assets,
		runtimeState: state.New(),
		exit:         os.Exit,
	}, nil
}

// ProfileDir returns the directory of user Modbus profiles for a
// configuration file: "profiles" next to it.
func ProfileDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "profiles")
}

func (a *App) Run(ctx context.Context) error {
	modbusprofile.SetDir(ProfileDir(a.configPath))

	cfg, created, err := config.LoadOrCreate(a.configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	drv, err := openDriver(&cfg)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	a.mu.Lock()
	a.cfg = cfg
	a.driver = drv
	a.mu.Unlock()
	a.runtimeState.SetCatalog(drv.Catalog(), driver.NewDeriver(drv))
	log.Printf("device driver %s profile %s", drv.Name(), drv.Profile())

	if created {
		log.Printf("created default config at %s", a.configPath)
	}

	a.runtimeState.SetServiceStatus("web", "running", true, "", time.Now().UTC())

	modbusService := modbussvc.NewService(a, a.runtimeState)
	stormChargeManager, err := stormcharge.New(
		stormcharge.RuntimePath(a.configPath),
		modbusService,
		a.runtimeState,
		a.GetDriver,
	)
	if err != nil {
		return fmt.Errorf("initialize storm charge: %w", err)
	}

	a.modbus = modbusService
	a.stormCharge = stormChargeManager

	mqttService := mqttsvc.NewService(a, a.runtimeState, a.build)

	handler := httpapi.NewHandler(
		a.build,
		httpapi.StatusSnapshot{
			StartedAt:   a.startedAt,
			ConfigPath:  a.configPath,
			ConfigReady: true,
			ProfileDir:  ProfileDir(a.configPath),
		},
		a,
		a,
		a,
		a,
		a,
		a.assets,
	)

	server := &http.Server{
		Addr:              cfg.HTTP.Listen,
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	group, groupCtx := errgroup.WithContext(ctx)

	group.Go(func() error {
		return modbusService.Run(groupCtx)
	})

	group.Go(func() error {
		return mqttService.Run(groupCtx)
	})

	group.Go(func() error {
		return stormChargeManager.Run(groupCtx)
	})

	group.Go(func() error {
		return a.watchdogLoop(groupCtx)
	})

	group.Go(func() error {
		log.Printf("web server listening on http://%s", cfg.HTTP.Listen)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	})

	group.Go(func() error {
		<-groupCtx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	})

	return group.Wait()
}

func (a *App) watchdogLoop(ctx context.Context) error {
	for {
		interval := a.watchdogInterval()

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}

		trigger, stalledFor, modbusState := a.shouldTriggerWatchdog(time.Now().UTC())
		if !trigger {
			continue
		}

		log.Printf(
			"watchdog exiting process due to modbus stall status=%s stalled_for=%s last_error=%q",
			modbusState.Status,
			stalledFor.Round(time.Second),
			modbusState.LastError,
		)
		a.exit(1)
		return fmt.Errorf("watchdog requested process restart")
	}
}

func (a *App) watchdogInterval() time.Duration {
	cfg := a.GetConfig()
	interval := cfg.Polling.FastInterval.Duration
	if interval <= 0 {
		return 15 * time.Second
	}
	if interval > 15*time.Second {
		return 15 * time.Second
	}
	return interval
}

func (a *App) shouldTriggerWatchdog(now time.Time) (bool, time.Duration, state.ServiceStatus) {
	cfg := a.GetConfig()
	snapshot := a.runtimeState.Snapshot()
	modbusState, ok := snapshot.Services["modbus"]
	if !ok {
		return false, 0, state.ServiceStatus{}
	}

	if modbusState.Connected || modbusState.Status == "connected" ||
		modbusState.Status == "starting" || modbusState.Status == "disabled" {
		return false, 0, modbusState
	}

	if modbusState.LastSuccess.IsZero() {
		return false, 0, modbusState
	}

	threshold := modbusWatchdogThreshold(cfg)
	stalledFor := now.Sub(modbusState.LastSuccess)
	if stalledFor < threshold {
		return false, stalledFor, modbusState
	}

	return true, stalledFor, modbusState
}

func modbusWatchdogThreshold(cfg config.Config) time.Duration {
	threshold := cfg.Polling.SlowInterval.Duration * 2
	if threshold < 90*time.Second {
		return 90 * time.Second
	}
	return threshold
}

func (a *App) GetConfig() config.Config {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg
}

// GetDriver returns the driver of the configured device.
func (a *App) GetDriver() driver.Driver {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.driver
}

func (a *App) UpdateConfig(cfg config.Config) error {
	if a.stormCharge != nil && a.stormCharge.IsActive() {
		return fmt.Errorf("service configuration cannot be changed while storm charge is active")
	}
	drv, err := openDriver(&cfg)
	if err != nil {
		return err
	}
	if err := config.Save(a.configPath, cfg); err != nil {
		return err
	}

	a.mu.Lock()
	previous := a.driver
	a.cfg = cfg
	a.driver = drv
	a.mu.Unlock()
	// A profile file may have changed under the same name, so the catalogs
	// are compared too. Keeping the deriver otherwise keeps its state, such
	// as energy estimates.
	if a.runtimeState != nil && (previous == nil || previous.Name() != drv.Name() ||
		previous.Profile() != drv.Profile() || !reflect.DeepEqual(previous.Catalog(), drv.Catalog())) {
		a.runtimeState.SetCatalog(drv.Catalog(), driver.NewDeriver(drv))
	}
	return nil
}

// openDriver opens the driver named by cfg and records the resolved driver
// name in cfg, so a configuration without one is saved with the default.
func openDriver(cfg *config.Config) (driver.Driver, error) {
	drv, err := driver.Open(cfg.Device.Driver, cfg.Device.InverterType)
	if err != nil {
		return nil, err
	}
	cfg.Device.Driver = drv.Name()
	return drv, nil
}

func (a *App) GetStateSnapshot() state.Snapshot {
	return a.runtimeState.Snapshot()
}

func (a *App) WriteRegister(id string, value any) error {
	if a.modbus == nil {
		return fmt.Errorf("modbus service is not initialized")
	}
	if a.stormCharge != nil && a.stormCharge.IsActive() && a.stormCharge.IsManagedPoint(id) {
		return fmt.Errorf("register %q is managed by active storm charge; cancel storm charge first", id)
	}
	return a.modbus.WriteRegister(id, value)
}

func (a *App) GetStormChargeStatus() stormcharge.Status {
	settings := stormcharge.SettingsFromConfig(a.GetConfig().StormCharge)
	if a.stormCharge == nil {
		return stormcharge.Status{Phase: stormcharge.PhaseIdle, Settings: settings}
	}
	return a.stormCharge.Status(settings)
}

func (a *App) UpdateStormChargeSettings(settings stormcharge.Settings) error {
	if err := stormcharge.ValidateSettings(settings); err != nil {
		return err
	}
	if a.stormCharge != nil && a.stormCharge.IsActive() {
		return fmt.Errorf("storm charge settings cannot be changed while charging is active")
	}

	cfg := a.GetConfig()
	cfg.StormCharge = config.StormChargeConfig{
		TargetSOC:   settings.TargetSOC,
		MaxCurrentA: settings.MaxCurrentA,
		Timeout:     settings.Timeout,
	}
	return a.UpdateConfig(cfg)
}

func (a *App) StartStormCharge(settings stormcharge.Settings) error {
	if a.stormCharge == nil {
		return fmt.Errorf("storm charge manager is not initialized")
	}
	if !driver.HasFeature(a.GetDriver(), driver.FeatureStormCharge) {
		return fmt.Errorf("storm charge is not supported by the configured device")
	}
	if a.stormCharge.IsActive() {
		return fmt.Errorf("storm charge is already active")
	}
	if err := a.UpdateStormChargeSettings(settings); err != nil {
		return err
	}
	return a.stormCharge.Start(settings)
}

func (a *App) CancelStormCharge() error {
	if a.stormCharge == nil {
		return fmt.Errorf("storm charge manager is not initialized")
	}
	return a.stormCharge.Cancel()
}

func (a *App) GetInverterClock() (inverterclock.DateTime, error) {
	clock, err := a.clockController()
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	return clock.ReadClock(a.modbus)
}

func (a *App) SetInverterClock(value inverterclock.DateTime) (inverterclock.DateTime, error) {
	clock, err := a.clockController()
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	if a.stormCharge != nil && a.stormCharge.IsActive() {
		return inverterclock.DateTime{}, fmt.Errorf("inverter clock cannot be changed while storm charge is active")
	}
	return clock.SetClock(a.modbus, value)
}

func (a *App) clockController() (driver.ClockController, error) {
	if a.modbus == nil {
		return nil, fmt.Errorf("modbus service is not initialized")
	}
	clock, ok := a.GetDriver().(driver.ClockController)
	if !ok || !driver.HasFeature(a.GetDriver(), driver.FeatureClock) {
		return nil, fmt.Errorf("the configured device does not support clock access")
	}
	return clock, nil
}
