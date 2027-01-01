// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/ahcounter"
	"github.com/gorbyo/heliodash/internal/auth"
	"github.com/gorbyo/heliodash/internal/batterybalance"
	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/inverterclock"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/serialdetect"
	"github.com/gorbyo/heliodash/internal/state"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

type ConfigStore interface {
	GetConfig() config.Config
	UpdateConfig(config.Config) error
}

type StatusProvider interface {
	// GetStateSnapshot returns the status of the process-wide services.
	GetStateSnapshot() state.Snapshot
	DeviceDriver(id string) driver.Driver
	DeviceSnapshot(id string) (state.Snapshot, bool)
	// SystemTelemetry returns the canonical metrics combined across devices.
	SystemTelemetry() []registers.DecodedValue
	StormDeviceID() string
}

// BatteryCounterProvider is implemented by a StatusProvider that keeps an
// ampere-hour count of the system battery.
type BatteryCounterProvider interface {
	BatteryCounterStatus() (ahcounter.Status, bool)
}

// EnergyMonthProvider is implemented by a StatusProvider that counts the
// energy of the month.
type EnergyMonthProvider interface {
	// EnergyMonthSince returns when the count begins, if later than the
	// month.
	EnergyMonthSince() (time.Time, bool)
}

// BatteryBalanceProvider is implemented by a StatusProvider that compares the
// batteries inside a group.
type BatteryBalanceProvider interface {
	BatteryBalance(groupID string) (batterybalance.Verdict, bool)
}

// FirstBatteryProvider is implemented by a StatusProvider that works out the
// first battery of a group, where it cannot be read on its own.
type FirstBatteryProvider interface {
	FirstBattery(groupID string) ([]registers.DecodedValue, bool)
}

type RegisterWriter interface {
	WriteRegister(deviceID, id string, value any) error
}

type StormChargeController interface {
	GetStormChargeStatus() stormcharge.Status
	UpdateStormChargeSettings(stormcharge.Settings) error
	StartStormCharge(stormcharge.Settings) error
	CancelStormCharge() error
}

type InverterClockController interface {
	GetInverterClock(deviceID string) (inverterclock.DateTime, error)
	SetInverterClock(deviceID string, value inverterclock.DateTime) (inverterclock.DateTime, error)
	SyncInverterClock(deviceID string) (inverterclock.DateTime, error)
}

type StatusSnapshot struct {
	StartedAt   time.Time `json:"startedAt"`
	ConfigPath  string    `json:"configPath"`
	ConfigReady bool      `json:"configReady"`
	// ProfileDir is where the generic Modbus driver looks for user
	// profiles.
	ProfileDir string `json:"profileDir"`
}

type Handler struct {
	build  buildinfo.Info
	state  StatusSnapshot
	store  ConfigStore
	status StatusProvider
	writer RegisterWriter
	storm  StormChargeController
	clock  InverterClockController
	assets fs.FS
	// history is nil when the history is turned off.
	history HistoryProvider
	// auth is nil when the API needs no login.
	auth    *auth.Store
	limiter *auth.Limiter
	// ingressProxy, when set, is the Home Assistant Ingress proxy whose
	// requests carry Home Assistant's login instead of a session.
	ingressProxy net.IP
	// haDashboard, when set, keeps a dashboard in Home Assistant.
	haDashboard DashboardSyncer
	// notifications is nil when there are none to set up.
	notifications NotificationProvider
	// diagnostics is nil when no report can be made.
	diagnostics DiagnosticsProvider
	// backup is nil when no backup can be made.
	backup BackupProvider
	// restorer is nil when no backup can be restored.
	restorer Restorer
	// registerReader is nil when registers cannot be read.
	registerReader RegisterReader
	// profileManager is nil when own profiles cannot be changed.
	profileManager ProfileManager
	// connectionTester is nil when connections cannot be tested.
	connectionTester ConnectionTester
	// panelAccess is nil when the panel's address cannot be changed.
	panelAccess PanelAccessController
}

func NewHandler(build buildinfo.Info, state StatusSnapshot, store ConfigStore, status StatusProvider, writer RegisterWriter, storm StormChargeController, clock InverterClockController, assets fs.FS) *Handler {
	return &Handler{
		build:  build,
		state:  state,
		store:  store,
		status: status,
		writer: writer,
		storm:  storm,
		clock:  clock,
		assets: assets,
	}
}

// WithHistory serves the history queries from p.
func (h *Handler) WithHistory(p HistoryProvider) *Handler {
	h.history = p
	return h
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.handleHealth)
	mux.HandleFunc("GET /api/v1/status", h.handleStatus)
	mux.HandleFunc("GET /api/v1/config", h.handleGetConfig)
	mux.HandleFunc("PUT /api/v1/config", h.handleUpdateConfig)
	mux.HandleFunc("GET /api/v1/serial/ports", h.handleSerialPorts)
	mux.HandleFunc("GET /api/v1/profiles", h.handleProfiles)
	mux.HandleFunc("POST /api/v1/connection/test", h.handleTestConnection)
	mux.HandleFunc("GET /api/v1/access", h.handleGetAccess)
	mux.HandleFunc("PUT /api/v1/access", h.handleSetAccess)
	mux.HandleFunc("GET /api/v1/registers", h.handleReadRegisters)
	mux.HandleFunc("POST /api/v1/registers/{id}/write", h.handleWriteRegister)
	mux.HandleFunc("GET /api/v1/storm-charge", h.handleGetStormCharge)
	mux.HandleFunc("PUT /api/v1/storm-charge/settings", h.handleUpdateStormChargeSettings)
	mux.HandleFunc("POST /api/v1/storm-charge/start", h.handleStartStormCharge)
	mux.HandleFunc("POST /api/v1/storm-charge/cancel", h.handleCancelStormCharge)
	mux.HandleFunc("GET /api/v1/history", h.handleHistory)
	mux.HandleFunc("GET /api/v1/history/energy", h.handleHistoryEnergy)
	mux.HandleFunc("GET /api/v1/events", h.handleEvents)
	mux.HandleFunc("GET /api/v1/changes", h.handleChanges)
	mux.HandleFunc("GET /api/v1/diagnostics", h.handleDiagnostics)
	mux.HandleFunc("GET /api/v1/backup", h.handleBackup)
	mux.HandleFunc("POST /api/v1/backup/check", h.handleCheckBackup)
	mux.HandleFunc("POST /api/v1/backup/restore", h.handleRestore)
	mux.HandleFunc("GET /api/v1/backup/restore", h.handleRestoreResult)
	mux.HandleFunc("GET /api/v1/tariff/cost", h.handleTariffCost)
	mux.HandleFunc("GET /api/v1/outages", h.handleOutages)
	mux.HandleFunc("GET /api/v1/outages/options", h.handleOutageOptions)
	mux.HandleFunc("PUT /api/v1/outages/expected", h.handleExpectReturn)
	mux.HandleFunc("GET /api/v1/inverter/clock", h.handleGetInverterClock)
	mux.HandleFunc("POST /api/v1/inverter/clock", h.handleSetInverterClock)
	mux.HandleFunc("POST /api/v1/inverter/clock/sync", h.handleSyncInverterClock)
	h.authRoutes(mux)
	h.haDashboardRoutes(mux)
	h.notificationRoutes(mux)
	h.profileRoutes(mux)
	mux.Handle("/", h.serveSPA())
	return h.withCommonHeaders(crossOriginProtection().Handler(h.requireAuth(mux)))
}

// crossOriginProtection rejects state-changing requests (POST, PUT and the
// like) that a browser sends from another site, so a page open in the same
// browser cannot write inverter settings through the panel. It goes by the
// Sec-Fetch-Site and Origin headers; requests without them, such as curl or
// scripts, pass.
func crossOriginProtection() *http.CrossOriginProtection {
	p := http.NewCrossOriginProtection()
	p.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
	}))
	return p
}

// selectedDevice returns the device named by the "device" query parameter,
// or the first configured device when it is absent.
func selectedDevice(cfg config.Config, r *http.Request) (config.DeviceConfig, error) {
	id := strings.TrimSpace(r.URL.Query().Get("device"))
	if id == "" {
		devices := cfg.StationDevices()
		if len(devices) == 0 {
			return config.DeviceConfig{}, fmt.Errorf("no device is configured")
		}
		return devices[0], nil
	}
	dev, ok := cfg.Device(id)
	if !ok {
		return config.DeviceConfig{}, fmt.Errorf("device %q is not configured", id)
	}
	return dev, nil
}

func (h *Handler) handleGetInverterClock(w http.ResponseWriter, r *http.Request) {
	dev, err := selectedDevice(h.store.GetConfig(), r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	value, err := h.clock.GetInverterClock(dev.ID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (h *Handler) handleSetInverterClock(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	dev, err := selectedDevice(h.store.GetConfig(), r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	var payload struct {
		DateTime string `json:"dateTime"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	value, err := inverterclock.ParseLocal(strings.TrimSpace(payload.DateTime))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	written, err := h.clock.SetInverterClock(dev.ID, value)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, written)
}

// handleSyncInverterClock sets the clock to HelioDash's own time, taken as it
// is written.
func (h *Handler) handleSyncInverterClock(w http.ResponseWriter, r *http.Request) {
	dev, err := selectedDevice(h.store.GetConfig(), r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	written, err := h.clock.SyncInverterClock(dev.ID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, written)
}

// handleProfiles lists the profiles a device can use, built in and the
// user's own, and the folder of the user's own.
func (h *Handler) handleProfiles(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"profiles":   modbusprofile.Infos(),
		"profileDir": h.state.ProfileDir,
	})
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// cellPoint matches the points of the cells' voltages and temperatures in the
// profiles.
var cellPoint = regexp.MustCompile(`^cell_(\d+_voltage|temperature_\d+)$`)

// deviceStatus describes a configured device and its profile.
type deviceStatus struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Bus      string      `json:"bus"`
	SlaveID  uint8       `json:"slaveId"`
	Kind     driver.Kind `json:"kind"`
	Profile  string      `json:"profile"`
	Features []string    `json:"features"`
	// GridCharge reports whether the driver can charge from the grid, which
	// storm_charge.device requires.
	GridCharge      bool                  `json:"gridCharge"`
	Port            string                `json:"port"`
	NetworkProtocol config.ConnectionMode `json:"networkProtocol"`
	TopicPrefix     string                `json:"topicPrefix"`
	// PartOf is the battery group the device is shown inside of.
	PartOf  string               `json:"partOf,omitempty"`
	Service *state.ServiceStatus `json:"service,omitempty"`
	// Battery holds the canonical battery metrics of a battery device, for
	// the dashboard's battery group view, and inside a group its cells'
	// voltages and temperatures, to compare the batteries.
	Battery []registers.DecodedValue `json:"battery,omitempty"`
	// GroupMembers are the batteries of a group that knows them, for adding
	// them as devices.
	GroupMembers *driver.GroupMembers `json:"groupMembers,omitempty"`
	// Balance is how evenly the batteries of a group work, where they are
	// read on their own.
	Balance *batterybalance.Verdict `json:"balance,omitempty"`
	// FirstBattery holds the values of a group's first battery as Battery
	// does, where it is worked out from the group and the other batteries. The
	// balance names it by the group's ID.
	FirstBattery []registers.DecodedValue `json:"firstBattery,omitempty"`
}

func (h *Handler) describeDevice(cfg config.Config, dev config.DeviceConfig) (deviceStatus, state.Snapshot, []registers.Register) {
	status := deviceStatus{
		ID:          dev.ID,
		Name:        dev.Name,
		Bus:         dev.Bus,
		SlaveID:     dev.SlaveID,
		Profile:     dev.Profile,
		TopicPrefix: cfg.DeviceTopicPrefix(dev),
		PartOf:      dev.PartOf,
	}
	if bus, ok := cfg.Bus(dev.Bus); ok {
		status.Port = bus.Port
		status.NetworkProtocol, _ = bus.ConnectionMode()
	}
	var catalog []registers.Register
	drv := h.status.DeviceDriver(dev.ID)
	if drv != nil {
		status.Profile, catalog = drv.Profile(), drv.Catalog()
	}
	status.Features = driver.FeatureNames(drv)
	_, status.GridCharge = drv.(driver.GridChargeController)
	status.Kind = driver.KindOf(drv)
	snapshot, _ := h.status.DeviceSnapshot(dev.ID)
	if service, ok := snapshot.Services["modbus"]; ok {
		status.Service = &service
	}
	if group, ok := drv.(driver.GroupReporter); ok {
		if members, ok := group.GroupMembers(snapshot); ok {
			status.GroupMembers = &members
		}
	}
	if balances, ok := h.status.(BatteryBalanceProvider); ok {
		if verdict, ok := balances.BatteryBalance(dev.ID); ok {
			status.Balance = &verdict
		}
	}
	if firsts, ok := h.status.(FirstBatteryProvider); ok {
		status.FirstBattery, _ = firsts.FirstBattery(dev.ID)
	}
	if status.Kind == driver.KindBattery {
		for _, value := range snapshot.Telemetry {
			if strings.HasPrefix(value.Canonical, "battery_") || (dev.PartOf != "" && cellPoint.MatchString(value.ID)) {
				status.Battery = append(status.Battery, value)
			}
		}
	}
	return status, snapshot, catalog
}

// handleStatus reports the process, every device, the combined system view
// and the telemetry of the device selected with ?device= (the first one by
// default).
func (h *Handler) handleStatus(w http.ResponseWriter, r *http.Request) {
	cfg := h.store.GetConfig()
	selected, err := selectedDevice(cfg, r)
	if err != nil && r.URL.Query().Get("device") != "" {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	devices := make([]deviceStatus, 0, len(cfg.Devices))
	for _, dev := range cfg.Devices {
		status, _, _ := h.describeDevice(cfg, dev)
		devices = append(devices, status)
	}

	services := h.status.GetStateSnapshot().Services
	var device any
	telemetry := []registers.DecodedValue{}
	if err == nil {
		status, snapshot, catalog := h.describeDevice(cfg, selected)
		device = status
		telemetry = registers.MergeWriteOnlyControls(snapshot.Telemetry, time.Now().UTC(), catalog)
		merged := make(map[string]state.ServiceStatus, len(services)+1)
		maps.Copy(merged, services)
		if status.Service != nil {
			merged["modbus"] = *status.Service
		}
		services = merged
	}

	response := map[string]any{
		"build": h.build,
		"runtime": map[string]any{
			"startedAt":   h.state.StartedAt.UTC(),
			"uptime":      time.Since(h.state.StartedAt).Round(time.Second).String(),
			"configPath":  h.state.ConfigPath,
			"configReady": h.state.ConfigReady,
		},
		"service":     services,
		"devices":     devices,
		"device":      device,
		"telemetry":   telemetry,
		"system":      h.status.SystemTelemetry(),
		"batteryMode": cfg.System.BatteryModeOrDefault(),
		"stormDevice": h.status.StormDeviceID(),
		"stormCharge": h.storm.GetStormChargeStatus(),
	}
	if h.isGuest(r) {
		guestStatus(response)
	}
	if month, ok := h.status.(EnergyMonthProvider); ok {
		if since, partial := month.EnergyMonthSince(); partial {
			response["energyMonthSince"] = since
		}
	}
	if counter, ok := h.status.(BatteryCounterProvider); ok {
		if count, ok := counter.BatteryCounterStatus(); ok {
			response["batteryCounter"] = map[string]any{
				"ah":          math.Round(count.Ah*10) / 10,
				"capacityAh":  count.CapacityAh,
				"soc":         math.Round(count.SOC*10) / 10,
				"approximate": count.Approximate,
			}
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	// The MQTT password and the ESPHome API keys are not sent: they stay on
	// the server even for a logged-in panel, so a stolen session cannot
	// read them. A guest gets less still.
	cfg := h.store.GetConfig()
	if h.auth != nil {
		if _, role, _ := h.session(r, time.Now()); role == auth.RoleGuest {
			writeJSON(w, http.StatusOK, cfg.GuestView())
			return
		}
	}
	writeJSON(w, http.StatusOK, cfg.Redacted())
}

func (h *Handler) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	var cfg config.Config
	if err := json.Unmarshal(body, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	// A secret sent back as the placeholder of handleGetConfig keeps its
	// stored value.
	cfg, err = cfg.RestoreSecrets(h.store.GetConfig())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.store.UpdateConfig(cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

func (h *Handler) handleSerialPorts(w http.ResponseWriter, _ *http.Request) {
	ports, err := serialdetect.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"ports": ports})
}

func (h *Handler) handleWriteRegister(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	id := r.PathValue("id")
	if strings.TrimSpace(id) == "" {
		writeError(w, http.StatusBadRequest, "missing register id")
		return
	}

	var payload struct {
		Value any `json:"value"`
	}

	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	if payload.Value == nil {
		writeError(w, http.StatusBadRequest, "value is required")
		return
	}

	dev, err := selectedDevice(h.store.GetConfig(), r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err := h.writer.WriteRegister(dev.ID, id, payload.Value); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "written"})
}

func (h *Handler) handleGetStormCharge(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.storm.GetStormChargeStatus())
}

func (h *Handler) handleUpdateStormChargeSettings(w http.ResponseWriter, r *http.Request) {
	settings, ok := decodeStormChargeSettings(w, r)
	if !ok {
		return
	}
	if err := h.storm.UpdateStormChargeSettings(settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.storm.GetStormChargeStatus())
}

func (h *Handler) handleStartStormCharge(w http.ResponseWriter, r *http.Request) {
	settings, ok := decodeStormChargeSettings(w, r)
	if !ok {
		return
	}
	if err := h.storm.StartStormCharge(settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.storm.GetStormChargeStatus())
}

func (h *Handler) handleCancelStormCharge(w http.ResponseWriter, _ *http.Request) {
	if err := h.storm.CancelStormCharge(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.storm.GetStormChargeStatus())
}

func decodeStormChargeSettings(w http.ResponseWriter, r *http.Request) (stormcharge.Settings, bool) {
	defer r.Body.Close()
	var settings stormcharge.Settings
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&settings); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return stormcharge.Settings{}, false
	}
	return settings, true
}

func (h *Handler) serveSPA() http.Handler {
	fileServer := http.FileServerFS(h.assets)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/healthz") {
			http.NotFound(w, r)
			return
		}

		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}

		file, err := h.assets.Open(path)
		if err == nil {
			_ = file.Close()
			fileServer.ServeHTTP(w, r)
			return
		}

		if !errors.Is(err, fs.ErrNotExist) {
			http.Error(w, "failed to serve asset", http.StatusInternalServerError)
			return
		}

		index, err := fs.ReadFile(h.assets, "index.html")
		if err != nil {
			http.Error(w, "missing index.html", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}

func (h *Handler) withCommonHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{
		"error": message,
	})
}
