package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/gorbyo/solargo/internal/buildinfo"
	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/driver"
	"github.com/gorbyo/solargo/internal/inverterclock"
	"github.com/gorbyo/solargo/internal/registers"
	"github.com/gorbyo/solargo/internal/serialdetect"
	"github.com/gorbyo/solargo/internal/state"
	"github.com/gorbyo/solargo/internal/stormcharge"
)

type ConfigStore interface {
	GetConfig() config.Config
	UpdateConfig(config.Config) error
}

type StatusProvider interface {
	GetStateSnapshot() state.Snapshot
	GetDriver() driver.Driver
}

type RegisterWriter interface {
	WriteRegister(id string, value any) error
}

type StormChargeController interface {
	GetStormChargeStatus() stormcharge.Status
	UpdateStormChargeSettings(stormcharge.Settings) error
	StartStormCharge(stormcharge.Settings) error
	CancelStormCharge() error
}

type InverterClockController interface {
	GetInverterClock() (inverterclock.DateTime, error)
	SetInverterClock(inverterclock.DateTime) (inverterclock.DateTime, error)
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

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.handleHealth)
	mux.HandleFunc("GET /api/v1/status", h.handleStatus)
	mux.HandleFunc("GET /api/v1/config", h.handleGetConfig)
	mux.HandleFunc("PUT /api/v1/config", h.handleUpdateConfig)
	mux.HandleFunc("GET /api/v1/serial/ports", h.handleSerialPorts)
	mux.HandleFunc("GET /api/v1/drivers", h.handleDrivers)
	mux.HandleFunc("POST /api/v1/registers/{id}/write", h.handleWriteRegister)
	mux.HandleFunc("GET /api/v1/storm-charge", h.handleGetStormCharge)
	mux.HandleFunc("PUT /api/v1/storm-charge/settings", h.handleUpdateStormChargeSettings)
	mux.HandleFunc("POST /api/v1/storm-charge/start", h.handleStartStormCharge)
	mux.HandleFunc("POST /api/v1/storm-charge/cancel", h.handleCancelStormCharge)
	mux.HandleFunc("GET /api/v1/inverter/clock", h.handleGetInverterClock)
	mux.HandleFunc("POST /api/v1/inverter/clock", h.handleSetInverterClock)
	mux.Handle("/", h.serveSPA())
	return h.withCommonHeaders(mux)
}

func (h *Handler) handleGetInverterClock(w http.ResponseWriter, _ *http.Request) {
	value, err := h.clock.GetInverterClock()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (h *Handler) handleSetInverterClock(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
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
	written, err := h.clock.SetInverterClock(value)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, written)
}

// handleDrivers lists the drivers and the profiles each can open.
func (h *Handler) handleDrivers(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"drivers":    driver.List(),
		"profileDir": h.state.ProfileDir,
	})
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) handleStatus(w http.ResponseWriter, _ *http.Request) {
	cfg := h.store.GetConfig()
	mode, _ := cfg.Serial.ConnectionMode()
	drv := h.status.GetDriver()
	driverName, profile := "", ""
	var catalog []registers.Register
	if drv != nil {
		driverName, profile, catalog = drv.Name(), drv.Profile(), drv.Catalog()
	}
	snapshot := h.status.GetStateSnapshot()
	snapshot.Telemetry = registers.MergeWriteOnlyControls(snapshot.Telemetry, time.Now().UTC(), catalog)

	writeJSON(w, http.StatusOK, map[string]any{
		"build": h.build,
		"runtime": map[string]any{
			"startedAt":   h.state.StartedAt.UTC(),
			"uptime":      time.Since(h.state.StartedAt).Round(time.Second).String(),
			"configPath":  h.state.ConfigPath,
			"configReady": h.state.ConfigReady,
		},
		"service": snapshot.Services,
		"device": map[string]any{
			"name":            cfg.Device.Name,
			"slaveId":         cfg.Device.SlaveID,
			"driver":          driverName,
			"inverterType":    profile,
			"features":        driver.FeatureNames(drv),
			"port":            cfg.Serial.Port,
			"networkProtocol": mode,
		},
		"telemetry":   snapshot.Telemetry,
		"stormCharge": h.storm.GetStormChargeStatus(),
	})
}

func (h *Handler) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.store.GetConfig())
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

	if err := h.writer.WriteRegister(id, payload.Value); err != nil {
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
