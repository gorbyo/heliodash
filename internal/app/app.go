// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/gorbyo/heliodash/internal/ahcounter"
	"github.com/gorbyo/heliodash/internal/auth"
	"github.com/gorbyo/heliodash/internal/batterygroup"
	"github.com/gorbyo/heliodash/internal/batteryruntime"
	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/diagnostics"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/homeassistant"
	"github.com/gorbyo/heliodash/internal/httpapi"
	"github.com/gorbyo/heliodash/internal/inverterclock"
	"github.com/gorbyo/heliodash/internal/linkquality"
	"github.com/gorbyo/heliodash/internal/metrics"
	modbussvc "github.com/gorbyo/heliodash/internal/modbus"
	mqttsvc "github.com/gorbyo/heliodash/internal/mqtt"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
	"github.com/gorbyo/heliodash/internal/stormcharge"
	"github.com/gorbyo/heliodash/internal/supervisor"
	"github.com/gorbyo/heliodash/internal/system"
	"github.com/gorbyo/heliodash/internal/tariff"
	"github.com/gorbyo/heliodash/web"
)

// device is the runtime of one configured device: its driver, its
// telemetry and the service polling it.
type device struct {
	driver driver.Driver
	state  *state.Store
	// modbus is nil for a battery group computed from its batteries.
	modbus *modbussvc.Service
	busID  string
	// cancel and done are set while the poller runs.
	cancel context.CancelFunc
	done   chan struct{}
}

type App struct {
	build      buildinfo.Info
	configPath string
	startedAt  time.Time
	assets     fs.FS

	mu  sync.RWMutex
	cfg config.Config
	// listening is the address the panel was started on.
	listening string
	// profilesMu lets one change of a profile finish before the next.
	profilesMu sync.Mutex
	// testMu lets one connection test finish before the next.
	testMu sync.Mutex
	// backupMu lets one backup finish before the next.
	backupMu sync.Mutex

	// restoreMu guards staged, the checked backup that can be restored.
	// restore is closed to have it restored, and restored is how the restore
	// before this run went.
	restoreMu sync.Mutex
	staged    *httpapi.RestorePlan
	restore   chan struct{}
	restored  *httpapi.RestoreResult
	// devices holds a runtime per configured device, keyed by device ID.
	devices map[string]*device
	// buses holds the shared connection of each configured bus.
	buses map[string]*modbussvc.Bus
	// runCtx is set by Run; devices start polling only after it.
	runCtx context.Context

	// runtimeState holds the status of the process-wide services: web and
	// MQTT.
	runtimeState *state.Store
	stormCharge  *stormcharge.Manager
	// history is nil when the history is turned off.
	history *history.Store
	// batteryRuntime keeps the samples of the battery runtime estimate.
	batteryRuntime *batteryruntime.Estimator
	// balances follows how evenly the batteries inside a group work.
	balances batteryBalances
	// chargeDrain keeps what the other inverters take during a charge.
	chargeDrain chargeDrain
	// batteryCounter is the ampere-hour count; nil when it cannot be kept.
	batteryCounter *batteryCounter
	// plansMu serializes the changes made by changeConfig.
	plansMu sync.Mutex
	// nightCharger starts storm charge in the tariff's night zone, and
	// outageCharger before a planned outage.
	nightCharger  *windowCharger
	outageCharger *windowCharger
	// grid follows whether the grid is there, by the inverters' voltage.
	grid *gridPresence
	// outageLog records the outages in the history.
	outageLog outageLog
	// chargeLog records the storm charge sessions there.
	chargeLog chargeLog
	// deviceLog records the devices' faults and silences there.
	deviceLog deviceLog
	// links says which devices answer, for MQTT.
	links deviceLinks
	// quality counts how the devices' requests get through.
	quality *linkquality.Store
	// notifier sends the messages of events; noteMQTT publishes them for
	// Home Assistant.
	notifier *notify.Notifier
	noteMQTT func(notify.Message)
	// leaveMQTT ends the MQTT session before a restart by the watchdog.
	leaveMQTT func()
	noteWatch noteWatch
	// expected keeps when the power is to come back.
	expected *expectedReturn
	// historyFlush asks the history loop to write what it holds; the loop
	// closes the channel it receives once done.
	historyFlush chan chan struct{}
	// outages keeps the planned outage schedule.
	outages *outageCache
	// costReport is the latest cost of the grid import, nil without one.
	costMu     sync.Mutex
	costReport *tariff.Report
	// energyMonth keeps where the energy counters stood when the month
	// began.
	energyMonth energyMonth
	// log keeps the last lines of the log for the diagnostics report.
	log  *diagnostics.Log
	exit func(int)
}

func New(configPath string, build buildinfo.Info) (*App, error) {
	assets, err := web.Assets()
	if err != nil {
		return nil, fmt.Errorf("load embedded web assets: %w", err)
	}

	return &App{
		build:          build,
		configPath:     configPath,
		startedAt:      time.Now(),
		assets:         assets,
		runtimeState:   state.New(),
		batteryRuntime: batteryruntime.New(),
		exit:           os.Exit,
		historyFlush:   make(chan chan struct{}),
		restore:        make(chan struct{}),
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
	drivers, err := openDrivers(&cfg)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if created {
		log.Printf("created default config at %s", a.configPath)
	}

	a.clearRestore()
	a.openLinkQuality(time.Now())
	group, groupCtx := errgroup.WithContext(ctx)

	a.mu.Lock()
	a.runCtx = groupCtx
	a.cfg = cfg
	stopped := a.reconcileLocked(cfg, drivers)
	a.mu.Unlock()
	waitStopped(stopped)
	for _, dev := range cfg.Devices {
		drv := drivers[dev.ID]
		if dev.ComputedGroup() {
			log.Printf("device %s (%s) is a group computed from %d batteries", dev.ID, dev.Name, len(cfg.Batteries(dev.ID)))
			continue
		}
		log.Printf("device %s (%s) profile %s on bus %s slave %d",
			dev.ID, dev.Name, drv.Profile(), dev.Bus, dev.SlaveID)
	}

	a.runtimeState.SetServiceStatus("web", "running", true, "", time.Now().UTC())

	if counter, err := ahcounter.Open(ahcounter.Path(a.configPath)); err != nil {
		// HelioDash runs on without the count, which keeps its file for a fix.
		log.Printf("battery counter off: %v", err)
	} else {
		a.mu.Lock()
		a.batteryCounter = newBatteryCounter(counter, cfg.System.BatteryCapacityAh)
		a.mu.Unlock()
		defer counter.Close(time.Now())
	}

	stormChargeManager, err := stormcharge.New(
		stormcharge.RuntimePath(a.configPath),
		stormIO{a},
		stormTelemetry{a},
		a.stormDriver,
	)
	if err != nil {
		return fmt.Errorf("initialize storm charge: %w", err)
	}
	a.mu.Lock()
	a.stormCharge = stormChargeManager
	a.nightCharger = openNightCharger(nightChargePath(a.configPath))
	a.outageCharger = openOutageCharger(outageChargePath(a.configPath))
	a.grid = openGridPresence(gridStatePath(a.configPath))
	a.grid.lookup = a.gridHistoryLookup
	a.grid.inHistory = a.gridInHistory
	a.outages = openOutageCache(outageCachePath(a.configPath))
	a.expected = openExpectedReturn(expectedPath(a.configPath))
	a.mu.Unlock()

	a.notifier = notify.Open(notify.Path(a.configPath), func() notify.Config { return a.GetConfig().Notifications })
	if !cfg.History.Disabled {
		path := cfg.History.PathFor(a.configPath)
		// Without its database HelioDash runs on, without history.
		if store, err := history.Open(path); err != nil {
			log.Printf("history off: %v", err)
		} else {
			defer store.Close()
			store.OnEvent(a.noteEvent)
			a.mu.Lock()
			a.history = store
			a.mu.Unlock()
			log.Printf("history in %s, minute averages kept %d days", path, int(cfg.History.MinuteRetention().Hours()/24))
		}
	}

	answers := takeAnswers(answersPath(a.configPath), time.Now())
	a.deviceLog.answers = answers
	a.links.resume(answers)
	mqttService := mqttsvc.NewService(mqttCommands{a}, a.runtimeState, a.build)
	mqttService.WithNotifications(noteEvents)
	a.noteMQTT = mqttService.Notify
	a.leaveMQTT = mqttService.Leave
	if ha := supervisor.FromEnv(); ha != nil {
		// A Home Assistant add-on: with no broker of its own, HelioDash
		// uses the one Home Assistant's MQTT add-on offers.
		log.Printf("running as a home assistant add-on")
		mqttService.UseHomeAssistantBroker(supervisor.NewMQTTCache(ha, 10*time.Minute))
	}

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
	if a.history != nil {
		handler.WithHistory(a)
	}
	handler.WithNotifications(a)
	handler.WithDiagnostics(a)
	handler.WithBackup(a)
	handler.WithRestore(a)
	handler.WithRegisterReader(a)
	handler.WithProfileManager(a)
	handler.WithConnectionTester(a)
	handler.WithPanelAccess(a)
	a.mu.Lock()
	a.listening = cfg.HTTP.Listen
	a.mu.Unlock()

	authPath := auth.PathFor(a.configPath)
	authStore, err := auth.Open(authPath)
	if err != nil {
		return fmt.Errorf("open web panel login: %w", err)
	}
	handler.WithAuth(authStore)
	if supervisor.FromEnv() != nil {
		// In a Home Assistant add-on, the panel in Home Assistant's sidebar
		// uses Home Assistant's login.
		handler.WithIngress(httpapi.IngressProxy)
		handler.WithHomeAssistantDashboard(homeassistant.NewManager(
			homeassistant.New(homeassistant.SupervisorURL, os.Getenv("SUPERVISOR_TOKEN")),
			homeassistant.StatePathFor(a.configPath),
		))
	}
	if !authStore.HasPassword() {
		log.Printf("web panel has no password yet: the first visitor sets it, so open the panel now")
	}

	server := &http.Server{
		Addr:              cfg.HTTP.Listen,
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	group.Go(func() error {
		return mqttService.Run(groupCtx)
	})

	group.Go(func() error {
		return stormChargeManager.Run(groupCtx)
	})

	group.Go(func() error {
		return a.notifier.Run(groupCtx)
	})

	group.Go(func() error {
		return a.batteryGroupLoop(groupCtx)
	})

	group.Go(func() error {
		return a.watchdogLoop(groupCtx)
	})

	group.Go(func() error {
		return a.restoreLoop(groupCtx)
	})

	group.Go(func() error {
		return a.linkQualityLoop(groupCtx)
	})

	group.Go(func() error {
		return a.clockSyncLoop(groupCtx)
	})

	group.Go(func() error {
		return a.batteryRuntimeLoop(groupCtx)
	})

	group.Go(func() error {
		return a.chargePlanLoop(groupCtx)
	})

	group.Go(func() error {
		return a.outageLoop(groupCtx)
	})

	if a.history != nil {
		group.Go(func() error {
			return a.tariffLoop(groupCtx)
		})
		group.Go(func() error {
			return a.energyMonthLoop(groupCtx, a.history)
		})
	}

	if a.history != nil {
		group.Go(func() error {
			return a.historyLoop(groupCtx, a.history)
		})
	}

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

	err = group.Wait()
	a.shutdownDevices()
	return err
}

// shutdownDevices waits for the pollers, which stop with the run context,
// and closes the buses.
func (a *App) shutdownDevices() {
	a.mu.Lock()
	var stopped []*device
	for _, dev := range a.devices {
		stopped = append(stopped, stopDeviceLocked(dev))
	}
	buses := a.buses
	a.buses = nil
	a.runCtx = nil
	a.mu.Unlock()
	waitStopped(stopped)
	for _, bus := range buses {
		bus.Close()
	}
}

// reconcileLocked brings the device runtimes in line with cfg: it starts
// added devices, stops removed ones, restarts a device whose bus changed and
// resets the telemetry of a device whose catalog changed. It returns the
// stopped devices, to be waited for without a.mu held. a.mu must be held.
func (a *App) reconcileLocked(cfg config.Config, drivers map[string]driver.Driver) []*device {
	if a.devices == nil {
		a.devices = make(map[string]*device)
	}
	if a.buses == nil {
		a.buses = make(map[string]*modbussvc.Bus)
	}

	var stopped []*device
	wanted := make(map[string]config.DeviceConfig, len(cfg.Devices))
	for _, dev := range cfg.Devices {
		wanted[dev.ID] = dev
	}
	for id, dev := range a.devices {
		if next, ok := wanted[id]; !ok || next.Bus != dev.busID {
			stopped = append(stopped, stopDeviceLocked(dev))
			delete(a.devices, id)
		}
	}

	wantedBuses := make(map[string]bool, len(cfg.Buses))
	for _, bus := range cfg.Buses {
		wantedBuses[bus.ID] = true
		if a.buses[bus.ID] == nil {
			a.buses[bus.ID] = modbussvc.NewBus()
		}
	}
	for id, bus := range a.buses {
		if !wantedBuses[id] {
			// Its devices were stopped above; the connection closes once
			// their last request returns.
			go func() {
				waitStopped(stopped)
				bus.Close()
			}()
			delete(a.buses, id)
		}
	}

	for _, cfgDevice := range cfg.Devices {
		drv := drivers[cfgDevice.ID]
		dev, ok := a.devices[cfgDevice.ID]
		if !ok {
			dev = &device{
				driver: drv,
				state:  state.New(),
				busID:  cfgDevice.Bus,
			}
			dev.state.SetCatalog(drv.Catalog(), driver.NewDeriver(drv))
			if !cfgDevice.ComputedGroup() {
				dev.modbus = modbussvc.NewService(cfgDevice.ID, a, a.buses[cfgDevice.Bus], dev.state)
				dev.modbus.CountLink(a.quality.Device(cfgDevice.ID))
			}
			a.devices[cfgDevice.ID] = dev
		} else {
			previous := dev.driver
			dev.driver = drv
			// A profile file may have changed under the same name, in its
			// points or in how they are derived. Keeping the deriver
			// otherwise keeps its state, such as energy estimates.
			if !reflect.DeepEqual(previous, drv) {
				dev.state.SetCatalog(drv.Catalog(), driver.NewDeriver(drv))
			}
		}
		if a.runCtx != nil && dev.cancel == nil && dev.modbus != nil {
			startDeviceLocked(a.runCtx, dev)
		}
	}
	return stopped
}

func startDeviceLocked(ctx context.Context, dev *device) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	dev.cancel, dev.done = cancel, done
	service := dev.modbus
	go func() {
		defer close(done)
		_ = service.Run(ctx)
	}()
}

// stopDeviceLocked asks the device's poller to stop and returns the device,
// to be waited for with waitStopped.
func stopDeviceLocked(dev *device) *device {
	if dev.cancel != nil {
		dev.cancel()
		dev.cancel = nil
	}
	return dev
}

func waitStopped(devices []*device) {
	for _, dev := range devices {
		if dev.done != nil {
			<-dev.done
		}
	}
}

func (a *App) watchdogLoop(ctx context.Context) error {
	for {
		interval := a.watchdogInterval()

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}

		trigger, deviceID, stalledFor, modbusState := a.shouldTriggerWatchdog(time.Now().UTC())
		if !trigger {
			continue
		}

		log.Printf(
			"watchdog exiting process due to modbus stall device=%s status=%s stalled_for=%s last_error=%q",
			deviceID,
			modbusState.Status,
			stalledFor.Round(time.Second),
			modbusState.LastError,
		)
		a.saveAnswers(time.Now())
		a.saveLinkQuality(time.Now())
		if a.history != nil && !a.flushHistory(ctx, historyFlushTimeout) {
			log.Printf("watchdog: the last minutes of the history were not written in %s", historyFlushTimeout)
		}
		if a.leaveMQTT != nil {
			a.leaveMQTT()
		}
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

// shouldTriggerWatchdog reports the first device whose polling has stalled
// for longer than the watchdog threshold after having worked before.
func (a *App) shouldTriggerWatchdog(now time.Time) (bool, string, time.Duration, state.ServiceStatus) {
	cfg := a.GetConfig()
	threshold := modbusWatchdogThreshold(cfg)
	for _, dev := range cfg.StationDevices() {
		// A Bluetooth link fails for reasons outside the process, such as
		// the proxy serving another client, and every wait on it is
		// bounded, so a restart would not help it.
		if overBluetooth(cfg, dev) {
			continue
		}
		snapshot, ok := a.DeviceSnapshot(dev.ID)
		if !ok {
			continue
		}
		modbusState, ok := snapshot.Services["modbus"]
		if !ok {
			continue
		}
		if modbusState.Connected || modbusState.Status == "connected" ||
			modbusState.Status == "starting" || modbusState.Status == "disabled" {
			continue
		}
		if modbusState.LastSuccess.IsZero() {
			continue
		}
		stalledFor := now.Sub(modbusState.LastSuccess)
		if stalledFor >= threshold {
			return true, dev.ID, stalledFor, modbusState
		}
	}
	return false, "", 0, state.ServiceStatus{}
}

// overBluetooth reports whether a device, or a battery of a computed group, is
// read over Bluetooth.
func overBluetooth(cfg config.Config, dev config.DeviceConfig) bool {
	if dev.ComputedGroup() {
		return slices.ContainsFunc(cfg.Batteries(dev.ID), func(battery config.DeviceConfig) bool { return overBluetooth(cfg, battery) })
	}
	bus, ok := cfg.Bus(dev.Bus)
	if !ok {
		return false
	}
	mode, err := bus.ConnectionMode()
	return err == nil && mode.IsBluetooth()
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

// DeviceDriver returns the driver of a configured device, or nil.
func (a *App) DeviceDriver(id string) driver.Driver {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if dev, ok := a.devices[id]; ok {
		return dev.driver
	}
	return nil
}

// DeviceSnapshot returns the service status and telemetry of a device.
func (a *App) DeviceSnapshot(id string) (state.Snapshot, bool) {
	a.mu.RLock()
	dev, ok := a.devices[id]
	a.mu.RUnlock()
	if !ok {
		return state.Snapshot{}, false
	}
	return dev.state.Snapshot(), true
}

// SystemTelemetry combines the canonical metrics of all devices into the
// installation view described by the system section of the configuration,
// with the battery runtime estimates.
func (a *App) SystemTelemetry() []registers.DecodedValue {
	cfg := a.GetConfig()
	now := time.Now()
	values := a.withBatteryCounter(cfg, a.combinedSystem(cfg))
	values = append(values, a.batteryRuntime.Estimate(now, values, batteryRuntimeParams(cfg))...)
	values = append(values, a.energyMonthValues(cfg, now)...)
	values = append(values, a.tariffValues(cfg, now)...)
	values = append(values, a.gridValues(now)...)
	return append(values, a.outageValues(cfg, now)...)
}

// combinedSystem returns the combined canonical metrics of all devices.
func (a *App) combinedSystem(cfg config.Config) []registers.DecodedValue {
	devices := make([]system.Device, 0, len(cfg.Devices))
	for _, dev := range cfg.StationDevices() {
		if snapshot, ok := a.DeviceSnapshot(dev.ID); ok {
			devices = append(devices, system.Device{
				ID:        dev.ID,
				Battery:   driver.KindOf(a.DeviceDriver(dev.ID)) == driver.KindBattery,
				Telemetry: snapshot.Telemetry,
			})
		}
	}
	return system.Combine(devices, cfg.System)
}

// StormDeviceID returns the device storm charge runs on: the one named by
// storm_charge.device, else the first device whose driver offers storm
// charge, else the first that can charge from the grid, else the first
// device.
func (a *App) StormDeviceID() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.stormDeviceIDLocked()
}

func (a *App) stormDeviceIDLocked() string {
	if id := a.cfg.StormCharge.Device; id != "" {
		if a.devices[id] != nil {
			return id
		}
	}
	for _, dev := range a.cfg.StationDevices() {
		if rt := a.devices[dev.ID]; rt != nil && driver.HasFeature(rt.driver, driver.FeatureStormCharge) {
			return dev.ID
		}
	}
	for _, dev := range a.cfg.StationDevices() {
		if rt := a.devices[dev.ID]; rt != nil {
			if _, ok := rt.driver.(driver.GridChargeController); ok {
				return dev.ID
			}
		}
	}
	if devices := a.cfg.StationDevices(); len(devices) > 0 {
		return devices[0].ID
	}
	return ""
}

func (a *App) stormDevice() *device {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.devices[a.stormDeviceIDLocked()]
}

func (a *App) stormDriver() driver.Driver {
	if dev := a.stormDevice(); dev != nil {
		return dev.driver
	}
	return nil
}

// stormIO reaches the storm charge device through its poller, and records
// what it writes.
type stormIO struct{ a *App }

func (s stormIO) service() (*modbussvc.Service, error) {
	dev := s.a.stormDevice()
	if dev == nil {
		return nil, fmt.Errorf("no device is configured")
	}
	if dev.modbus == nil {
		return nil, errComputedGroup
	}
	return dev.modbus, nil
}

func (s stormIO) ReadHoldingWords(address, count uint16) ([]uint16, error) {
	service, err := s.service()
	if err != nil {
		return nil, err
	}
	return service.ReadHoldingWords(address, count)
}

func (s stormIO) WriteHoldingWords(address uint16, values []uint16) error {
	dev := s.a.stormDevice()
	if dev == nil {
		return fmt.Errorf("no device is configured")
	}
	return s.a.auditedWords(originStormCharge, dev, address, values)
}

func (s stormIO) WriteRegister(id string, value any) error {
	dev := s.a.stormDevice()
	if dev == nil {
		return fmt.Errorf("no device is configured")
	}
	return s.a.auditedWrite(originStormCharge, dev.modbus.DeviceID(), id, value, func() error {
		return dev.modbus.WriteRegister(id, value)
	})
}

// stormTelemetry is the telemetry of the storm charge device. In the custom
// battery mode its battery values are those of the system view, read from
// the BMSes, since the inverter then only estimates them from the voltage.
type stormTelemetry struct{ a *App }

func (s stormTelemetry) Snapshot() state.Snapshot {
	dev := s.a.stormDevice()
	if dev == nil {
		return state.Snapshot{}
	}
	snapshot := dev.state.Snapshot()
	if cfg := s.a.GetConfig(); cfg.System.BatteryModeOrDefault() == config.BatteryModeStandard {
		return snapshot
	}
	return withSystemBattery(snapshot, s.a.SystemTelemetry())
}

// measuredSOCAge is how old a BMS's state of charge may be: a few slow polls.
const measuredSOCAge = 5 * time.Minute

// MeasuredSOC returns the system's state of charge when the BMSes report it,
// each of them now, or when it is counted from a full battery. An inverter's
// own is not measured: without a BMS link it is a guess from the voltage.
func (s stormTelemetry) MeasuredSOC() (float64, bool) {
	cfg, now := s.a.GetConfig(), time.Now()
	switch cfg.System.BatteryModeOrDefault() {
	case config.BatteryModeCounter:
		s.a.mu.RLock()
		counter := s.a.batteryCounter
		s.a.mu.RUnlock()
		status, ok := counter.latest()
		return status.SOC, ok && !status.Approximate && now.Sub(status.UpdatedAt) <= measuredSOCAge
	case config.BatteryModeCustom:
		found := false
		for _, dev := range cfg.StationDevices() {
			isBattery := driver.KindOf(s.a.DeviceDriver(dev.ID)) == driver.KindBattery
			if len(cfg.System.Battery) > 0 {
				if !slices.Contains(cfg.System.Battery, dev.ID) {
					continue
				}
				if !isBattery {
					return 0, false
				}
			} else if !isBattery {
				continue
			}
			snapshot, _ := s.a.DeviceSnapshot(dev.ID)
			i := slices.IndexFunc(snapshot.Telemetry, func(v registers.DecodedValue) bool { return v.Canonical == metrics.BatterySOC })
			if i < 0 || now.Sub(snapshot.Telemetry[i].UpdatedAt) > measuredSOCAge {
				return 0, false
			}
			found = true
		}
		if !found {
			return 0, false
		}
		return numberOf(s.a.combinedSystem(cfg), metrics.BatterySOC)
	}
	return 0, false
}

// withSystemBattery replaces the battery metrics of a device snapshot with
// those of the system view, where the system view has them.
func withSystemBattery(snapshot state.Snapshot, systemValues []registers.DecodedValue) state.Snapshot {
	replaced := make(map[string]bool)
	var battery []registers.DecodedValue
	for _, value := range systemValues {
		if system.PartOf(value.Canonical) == system.PartBattery {
			replaced[value.Canonical] = true
			battery = append(battery, value)
		}
	}
	telemetry := make([]registers.DecodedValue, 0, len(snapshot.Telemetry)+len(battery))
	for _, value := range snapshot.Telemetry {
		if !replaced[value.Canonical] {
			telemetry = append(telemetry, value)
		}
	}
	snapshot.Telemetry = append(telemetry, battery...)
	return snapshot
}

func (a *App) stormActive() bool {
	a.mu.RLock()
	manager := a.stormCharge
	a.mu.RUnlock()
	return manager != nil && manager.IsActive()
}

// UpdateConfig saves and applies a configuration sent from the panel.
func (a *App) UpdateConfig(cfg config.Config) error { return a.updateConfig(originPanel, cfg) }

func (a *App) updateConfig(by origin, cfg config.Config) error {
	if a.stormActive() {
		return fmt.Errorf("service configuration cannot be changed while storm charge is active")
	}
	drivers, err := openDrivers(&cfg)
	if err != nil {
		return err
	}
	if err := checkGroupMembers(cfg.Devices, drivers); err != nil {
		return err
	}
	changes := a.configChanges(cfg)
	if len(changes) > 0 {
		// The file as it was is kept, so a mistaken save can be undone.
		backup, err := config.Backup(a.configPath, time.Now(), config.BackupKeep)
		if err != nil {
			return err
		}
		if backup != "" {
			log.Printf("configuration backed up to %s", backup)
		}
	}
	if err := config.Save(a.configPath, cfg); err != nil {
		return err
	}
	a.recordConfig(by, changes)

	a.mu.Lock()
	a.cfg = cfg
	stopped := a.reconcileLocked(cfg, drivers)
	a.mu.Unlock()
	waitStopped(stopped)
	return nil
}

// UpdateChargePlans changes the plans that start storm charge by
// themselves, at night and before an outage. Unlike the other settings
// they may change while a session runs, which they leave alone, and they
// reopen no device.
func (a *App) UpdateChargePlans(update func(*config.StormChargeConfig)) error {
	return a.updateChargePlans(originPanel, update)
}

func (a *App) updateChargePlans(by origin, update func(*config.StormChargeConfig)) error {
	return a.changeConfig(by, func(cfg *config.Config) { update(&cfg.StormCharge) })
}

// changeConfig saves a change of the charge plans or of the panel's address,
// the settings that no device depends on.
func (a *App) changeConfig(by origin, update func(*config.Config)) error {
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	cfg := a.GetConfig()
	update(&cfg)
	if err := cfg.Validate(); err != nil {
		return err
	}
	changes := a.configChanges(cfg)
	if len(changes) == 0 {
		return nil
	}
	backup, err := config.Backup(a.configPath, time.Now(), config.BackupKeep)
	if err != nil {
		return err
	}
	if backup != "" {
		log.Printf("configuration backed up to %s", backup)
	}
	if err := config.Save(a.configPath, cfg); err != nil {
		return err
	}
	a.recordConfig(by, changes)
	a.mu.Lock()
	a.cfg.StormCharge = cfg.StormCharge
	a.cfg.HTTP = cfg.HTTP
	a.mu.Unlock()
	return nil
}

// openDrivers validates cfg and opens the profile of every device. It
// records each profile name as normalized, in lower case and without .yaml.
// A device that still names a driver, as before v0.7.0, is refused with the
// profile that replaces it.
func openDrivers(cfg *config.Config) (map[string]driver.Driver, error) {
	return openDriversWith(cfg, modbusprofile.OpenDevice)
}

// openDriversWith is openDrivers with the profiles that open finds.
func openDriversWith(cfg *config.Config, open func(string) (driver.Driver, error)) (map[string]driver.Driver, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	drivers := make(map[string]driver.Driver, len(cfg.Devices))
	for i := range cfg.Devices {
		dev := &cfg.Devices[i]
		if dev.LegacyDriver != "" {
			return nil, fmt.Errorf("device %s: devices no longer name a driver; replace driver: %s and profile: %s with profile: %s",
				dev.ID, dev.LegacyDriver, dev.Profile, modbusprofile.LegacyName(dev.LegacyDriver, dev.Profile))
		}
		if strings.TrimSpace(dev.Profile) == "" {
			return nil, fmt.Errorf("device %s: profile is required, such as profile: srne/asp", dev.ID)
		}
		if dev.ComputedGroup() {
			dev.Profile = config.BatteryGroupProfile
			continue
		}
		drv, err := open(dev.Profile)
		if err != nil {
			return nil, fmt.Errorf("device %s: %w", dev.ID, err)
		}
		dev.Profile = drv.Profile()
		drivers[dev.ID] = drv
	}
	for _, dev := range cfg.Devices {
		if dev.ComputedGroup() {
			drivers[dev.ID] = batterygroup.New(drivers[cfg.Batteries(dev.ID)[0].ID])
		}
	}
	if err := checkAddressZero(cfg, drivers); err != nil {
		return nil, err
	}
	if err := checkSharedBuses(cfg.Devices, drivers); err != nil {
		return nil, err
	}
	if err := checkGroups(cfg.Devices, drivers); err != nil {
		return nil, err
	}
	// storm_charge.device may name a device that cannot charge from the
	// grid: it then offers no storm charge, as the panel shows.
	return drivers, nil
}

// addressZeroAllowed reports whether a device of drv may have slave ID 0, the
// broadcast address of Modbus on a wire.
func addressZeroAllowed(mode config.ConnectionMode, drv driver.Driver) bool {
	protocol := driver.ProtocolOf(drv)
	return mode.IsBluetooth() || protocol.Linked() || protocol == driver.ProtocolRFN
}

func checkAddressZero(cfg *config.Config, drivers map[string]driver.Driver) error {
	for _, dev := range cfg.Devices {
		if dev.ComputedGroup() {
			continue
		}
		bus, _ := cfg.Bus(dev.Bus)
		mode, err := bus.ConnectionMode()
		if err != nil {
			return err
		}
		if dev.SlaveID == 0 && !addressZeroAllowed(mode, drivers[dev.ID]) {
			return fmt.Errorf("device %s: slave_id must be between 1 and 247; 0 is only for a Bluetooth bus and for the first of linked JK or RFN batteries", dev.ID)
		}
	}
	return nil
}

// withoutAddress names the devices whose protocol has no address.
var withoutAddress = map[driver.Protocol]string{
	driver.ProtocolJBD:  "JBD BMS",
	driver.ProtocolPI30: "Voltronic inverter",
}

// checkSharedBuses refuses a bus with a device that has no address and any
// other device: their answers cannot be told apart. Nor may a bus carry two
// protocols, whose requests the devices of the other would take for noise.
func checkSharedBuses(devices []config.DeviceConfig, drivers map[string]driver.Driver) error {
	onBus := map[string]int{}
	first := map[string]config.DeviceConfig{}
	for _, dev := range devices {
		onBus[dev.Bus]++
		if _, ok := first[dev.Bus]; !ok {
			first[dev.Bus] = dev
		}
	}
	for _, dev := range devices {
		if kind, ok := withoutAddress[driver.ProtocolOf(drivers[dev.ID])]; ok && onBus[dev.Bus] > 1 {
			return fmt.Errorf("device %s: a %s has no address, so it must be the only device on bus %s", dev.ID, kind, dev.Bus)
		}
		other := first[dev.Bus]
		if mine, its := driver.ProtocolOf(drivers[dev.ID]), driver.ProtocolOf(drivers[other.ID]); mine != its {
			return fmt.Errorf("devices %s and %s on bus %s speak different protocols, %s and %s: each needs a bus of its own", other.ID, dev.ID, dev.Bus, its, mine)
		}
	}
	return nil
}

// checkGroups refuses part_of between devices that are not both batteries.
func checkGroups(devices []config.DeviceConfig, drivers map[string]driver.Driver) error {
	for _, dev := range devices {
		if dev.PartOf == "" {
			continue
		}
		for _, id := range []string{dev.ID, dev.PartOf} {
			if driver.KindOf(drivers[id]) != driver.KindBattery {
				return fmt.Errorf("device %s: part_of joins batteries only, and the profile of %s is not one", dev.ID, id)
			}
		}
	}
	return nil
}

// checkGroupMembers refuses a part_of that names anything but a group of such
// batteries: another battery, even one linked to it, speaks for itself only.
// It is for saving: a configuration that already has one still starts, so
// that it can be corrected in the panel.
func checkGroupMembers(devices []config.DeviceConfig, drivers map[string]driver.Driver) error {
	for _, dev := range devices {
		if group, ok := drivers[dev.PartOf]; ok && group.Info().Members != dev.Profile {
			if group.Profile() == config.BatteryGroupProfile {
				return fmt.Errorf("device %s: the batteries of the group %s must be of one model", dev.ID, dev.PartOf)
			}
			return fmt.Errorf("device %s: %s is not a group of such batteries", dev.ID, dev.PartOf)
		}
	}
	return nil
}

// GetStateSnapshot returns the status of the process-wide services.
func (a *App) GetStateSnapshot() state.Snapshot {
	return a.runtimeState.Snapshot()
}

func (a *App) device(id string) (*device, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	dev, ok := a.devices[id]
	if !ok {
		return nil, fmt.Errorf("device %q is not configured", id)
	}
	return dev, nil
}

// ErrInformationMode is the error of a write in the information mode.
var ErrInformationMode = errors.New("HelioDash is in information mode, which writes nothing to the devices; the owner can choose the full mode in Settings")

// errManagedPoint is the error of a write to a point a session holds.
var errManagedPoint = errors.New("managed by active storm charge")

// writable refuses a write to the devices in the information mode.
func (a *App) writable() error {
	if !a.GetConfig().WritesAllowed() {
		return ErrInformationMode
	}
	return nil
}

// WriteRegister writes a point of a device for the panel.
func (a *App) WriteRegister(deviceID, id string, value any) error {
	return a.writeRegister(originPanel, deviceID, id, value)
}

// writeRegister writes a point of a device and records it.
func (a *App) writeRegister(by origin, deviceID, id string, value any) error {
	return a.auditedWrite(by, deviceID, id, value, func() error {
		return a.guardedWrite(deviceID, id, value)
	})
}

// guardedWrite writes a point unless the mode or a storm charge forbids it.
func (a *App) guardedWrite(deviceID, id string, value any) error {
	if err := a.writable(); err != nil {
		return err
	}
	dev, err := a.device(deviceID)
	if err != nil {
		return err
	}
	if deviceID == a.StormDeviceID() && a.stormActive() && a.stormCharge.IsManagedPoint(id) {
		return fmt.Errorf("register %q is %w; cancel storm charge first", id, errManagedPoint)
	}
	if dev.modbus == nil {
		return errComputedGroup
	}
	return dev.modbus.WriteRegister(id, value)
}

func (a *App) GetStormChargeStatus() stormcharge.Status {
	cfg := a.GetConfig()
	settings := stormcharge.SettingsFromConfig(cfg.StormCharge)
	a.mu.RLock()
	manager := a.stormCharge
	a.mu.RUnlock()
	status := stormcharge.Status{Phase: stormcharge.PhaseIdle, Settings: settings}
	if manager != nil {
		status = manager.Status(settings)
	}
	now := time.Now()
	status.Night = a.nightStatus(cfg, now)
	status.BeforeOutage = a.outageChargeStatus(cfg, now)
	// The information mode runs no plan, whatever their settings say.
	if !cfg.WritesAllowed() {
		for _, plan := range []*stormcharge.PlanStatus{status.Night, status.BeforeOutage} {
			if plan != nil {
				plan.Enabled = false
			}
		}
	}
	return status
}

// UpdateStormChargeSettings saves the storm charge settings of the panel.
func (a *App) UpdateStormChargeSettings(settings stormcharge.Settings) error {
	return a.updateStormChargeSettings(originPanel, settings)
}

func (a *App) updateStormChargeSettings(by origin, settings stormcharge.Settings) error {
	if err := stormcharge.ValidateSettings(settings); err != nil {
		return err
	}
	if a.stormActive() {
		return fmt.Errorf("storm charge settings cannot be changed while charging is active")
	}

	cfg := a.GetConfig()
	cfg.StormCharge.TargetSOC = settings.TargetSOC
	cfg.StormCharge.MaxCurrentA = settings.MaxCurrentA
	cfg.StormCharge.Timeout = settings.Timeout
	return a.updateConfig(by, cfg)
}

// StartStormCharge starts a session from the panel.
func (a *App) StartStormCharge(settings stormcharge.Settings) error {
	return a.startStormCharge(originPanel, settings)
}

func (a *App) startStormCharge(by origin, settings stormcharge.Settings) error {
	if err := a.writable(); err != nil {
		return err
	}
	if a.stormCharge == nil {
		return fmt.Errorf("storm charge manager is not initialized")
	}
	if !driver.HasFeature(a.stormDriver(), driver.FeatureStormCharge) {
		return fmt.Errorf("storm charge is not supported by any configured device")
	}
	if a.stormCharge.IsActive() {
		return fmt.Errorf("storm charge is already active")
	}
	if err := a.updateStormChargeSettings(by, settings); err != nil {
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

func (a *App) GetInverterClock(deviceID string) (inverterclock.DateTime, error) {
	dev, clock, err := a.clockController(deviceID)
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	return clock.ReadClock(dev.modbus)
}

// SetInverterClock sets a device's clock from the panel.
func (a *App) SetInverterClock(deviceID string, value inverterclock.DateTime) (inverterclock.DateTime, error) {
	written, err := a.setInverterClock(deviceID, value)
	a.recordClock(originPanel, deviceID, inverterclock.DateTime{}, value, written, err)
	return written, err
}

func (a *App) setInverterClock(deviceID string, value inverterclock.DateTime) (inverterclock.DateTime, error) {
	if err := a.writable(); err != nil {
		return inverterclock.DateTime{}, err
	}
	dev, clock, err := a.clockController(deviceID)
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	if deviceID == a.StormDeviceID() && a.stormActive() {
		return inverterclock.DateTime{}, fmt.Errorf("inverter clock cannot be changed while storm charge is active")
	}
	return clock.SetClock(dev.modbus, value)
}

// SyncInverterClock sets the device clock to HelioDash's local time. It
// refuses when that time zone is UTC only because none was set, which in a
// container is the usual oversight and would shift the inverter's schedule.
func (a *App) SyncInverterClock(deviceID string) (inverterclock.DateTime, error) {
	return a.syncInverterClock(originPanel, deviceID)
}

func (a *App) syncInverterClock(by origin, deviceID string) (inverterclock.DateTime, error) {
	if err := a.writable(); err != nil {
		return inverterclock.DateTime{}, err
	}
	if err := checkClockZone(os.Getenv("TZ"), time.Local); err != nil {
		return inverterclock.DateTime{}, err
	}
	dev, clock, err := a.clockController(deviceID)
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	if deviceID == a.StormDeviceID() && a.stormActive() {
		return inverterclock.DateTime{}, fmt.Errorf("inverter clock cannot be changed while storm charge is active")
	}
	// The time is taken once the bus is free, at the start of a second, so
	// a poll in progress does not delay it and the read-back that checks the
	// write falls within the same second.
	var before, wanted, value inverterclock.DateTime
	err = dev.modbus.Exclusive(func(io driver.WordIO) error {
		current, err := clock.ReadClock(io)
		if err != nil {
			return err
		}
		before = current
		limit := defaultMaxClockSyncOffset
		if limiter, ok := clock.(driver.ClockSyncLimiter); ok && limiter.MaxClockSyncOffset() > 0 {
			limit = limiter.MaxClockSyncOffset()
		}
		if err := checkClockOffset(current, time.Now(), limit); err != nil {
			return err
		}
		// An unlock that gets no answer costs a full timeout: send it
		// before taking the time.
		if preparer, ok := io.(interface{ PrepareWrites() error }); ok {
			if err := preparer.PrepareWrites(); err != nil {
				return err
			}
		}
		now := time.Now()
		time.Sleep(now.Truncate(time.Second).Add(time.Second + 20*time.Millisecond).Sub(now))
		wanted = inverterclock.FromTime(time.Now())
		var setErr error
		value, setErr = clock.SetClock(io, wanted)
		return setErr
	})
	if err != nil && wanted.Year == 0 {
		err = &modbussvc.NotSentError{Err: err}
	}
	a.recordClock(by, deviceID, before, wanted, value, err)
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	log.Printf("inverter clock of %s synchronized to %s", deviceID, value.Formatted)
	return value, nil
}

// defaultMaxClockSyncOffset is the largest difference a sync corrects,
// unless the device's profile sets another. A clock further off is set from
// the panel: a drift does not grow that large, a time zone that differs from
// the inverter's does.
const defaultMaxClockSyncOffset = 15 * time.Minute

// checkClockOffset refuses to sync a valid clock that is further from now
// than limit. A clock that was never set reads as invalid and may be synced.
func checkClockOffset(current inverterclock.DateTime, now time.Time, limit time.Duration) error {
	if !current.Valid {
		return nil
	}
	at := time.Date(current.Year, time.Month(current.Month), current.Day, current.Hour, current.Minute, current.Second, 0, now.Location())
	offset := at.Sub(now)
	if offset.Abs() <= limit {
		return nil
	}
	return fmt.Errorf("the inverter clock reads %s, %s from HelioDash's %s; a difference this large usually means a different time zone: check TZ, or set the clock once from the panel",
		current.Formatted, offset.Round(time.Second), now.Format("2006-01-02 15:04:05"))
}

// checkClockZone refuses a local time zone that is UTC by default: TZ unset
// and the zone named UTC all year. TZ=UTC is accepted, for an inverter that
// keeps UTC.
func checkClockZone(tz string, loc *time.Location) error {
	if tz != "" {
		return nil
	}
	year := time.Now().In(loc).Year()
	for _, month := range []time.Month{time.January, time.July} {
		name, offset := time.Date(year, month, 1, 12, 0, 0, 0, loc).Zone()
		if name != "UTC" || offset != 0 {
			return nil
		}
	}
	return fmt.Errorf("HelioDash's time zone is UTC because none is set; set TZ to the inverter's zone, such as TZ=Europe/Kyiv, or TZ=UTC if the inverter keeps UTC")
}

func (a *App) clockController(deviceID string) (*device, driver.ClockController, error) {
	dev, err := a.device(deviceID)
	if err != nil {
		return nil, nil, err
	}
	clock, ok := dev.driver.(driver.ClockController)
	if !ok || !driver.HasFeature(dev.driver, driver.FeatureClock) {
		return nil, nil, fmt.Errorf("device %q does not support clock access", deviceID)
	}
	return dev, clock, nil
}
