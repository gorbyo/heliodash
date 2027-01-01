// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

// Package stormcharge runs managed grid-charging sessions: charge the battery
// to a target SOC, then restore the previous device settings on completion,
// timeout, grid loss, fault, cancellation or after a crash.
//
// The manager owns the session lifecycle and its crash-recovery file. Every
// device-specific step goes through the driver's GridChargeController.
package stormcharge

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/state"
)

const (
	PhaseIdle      = "idle"
	PhaseStarting  = "starting"
	PhaseCharging  = "charging"
	PhaseRestoring = "restoring"
	PhaseCompleted = "completed"
	PhaseCancelled = "cancelled"
	PhaseTimedOut  = "timed_out"
	PhaseError     = "error"
)

// DriverProvider returns the driver of the device storm charge runs on.
type DriverProvider func() driver.Driver

// TelemetrySource returns the latest telemetry of the device storm charge
// runs on.
type TelemetrySource interface {
	Snapshot() state.Snapshot
}

// SOCMeter is a TelemetrySource that knows a state of charge an inverter did
// not guess from the voltage.
type SOCMeter interface {
	// MeasuredSOC returns the battery's state of charge when BMSes report it
	// or it is counted, and is known now.
	MeasuredSOC() (float64, bool)
}

// socHold is how long a measured state of charge must stay at the target, so
// that one wrong reading does not end a session.
const socHold = time.Minute

type Settings struct {
	TargetSOC   int             `yaml:"target_soc" json:"targetSoc"`
	MaxCurrentA float64         `yaml:"max_current_a" json:"maxCurrentA"`
	Timeout     config.Duration `yaml:"timeout" json:"timeout"`
}

// Runtime is the persisted session state.
type Runtime struct {
	Version int    `yaml:"version"`
	Active  bool   `yaml:"active"`
	Phase   string `yaml:"phase"`
	Driver  string `yaml:"driver,omitempty"`
	// Trigger is what started the session: TriggerManual or TriggerNight.
	Trigger   string                 `yaml:"trigger,omitempty"`
	Settings  Settings               `yaml:"settings"`
	Previous  driver.GridChargeState `yaml:"previous"`
	StartedAt time.Time              `yaml:"started_at,omitempty"`
	// StartSOC is the battery SOC when the session started, for progress.
	StartSOC float64 `yaml:"start_soc,omitempty"`
	// EndSOC is the battery SOC when the session ended.
	EndSOC *float64 `yaml:"end_soc,omitempty"`
	// VoltageSince is when the battery voltage reached the voltage goal, for
	// sessions that stop at a voltage; zero while it is below.
	VoltageSince time.Time `yaml:"voltage_since,omitempty"`
	Deadline     time.Time `yaml:"deadline,omitempty"`
	UpdatedAt    time.Time `yaml:"updated_at"`
	Reason       string    `yaml:"reason,omitempty"`
	LastError    string    `yaml:"last_error,omitempty"`
}

// What starts a session.
const (
	TriggerManual = "manual"
	TriggerNight  = "night"
	TriggerOutage = "outage"
)

// How a session ended, see Runtime.Result.
const (
	ResultReached        = "reached"
	ResultReachedVoltage = "reached_voltage"
	ResultTimeout        = "timeout"
	ResultCancelled      = "cancelled"
	ResultGridLost       = "grid_lost"
	ResultDeviceLost     = "device_lost"
	ResultStartFailed    = "start_failed"
	ResultFault          = "fault"
	ResultError          = "error"
)

// Result tells how a session that is over ended. A fault of the device comes
// with its point and code as the detail.
func (r Runtime) Result() (result, detail string) {
	switch r.Reason {
	case "target_reached":
		return ResultReached, ""
	case "target_voltage_reached":
		return ResultReachedVoltage, ""
	case "timeout":
		return ResultTimeout, ""
	case "manual_cancel":
		return ResultCancelled, ""
	case "grid_lost":
		return ResultGridLost, ""
	case "modbus_lost":
		return ResultDeviceLost, ""
	case "start_failed":
		return ResultStartFailed, ""
	case "", "persistence_failed", "resume_failed":
		return ResultError, r.Reason
	}
	return ResultFault, r.Reason
}

// CutShort reports whether the session is over because the grid went or the
// device stopped answering: both may be for a moment only.
func (r Runtime) CutShort() bool {
	result, _ := r.Result()
	return !r.Active && (result == ResultGridLost || result == ResultDeviceLost)
}

// PlanStatus is a plan that starts sessions by itself, at night or before
// an outage, which the core fills in.
type PlanStatus struct {
	Enabled     bool    `json:"enabled"`
	TargetSOC   int     `json:"targetSoc"`
	MaxCurrentA float64 `json:"maxCurrentA"`
	// OutageAhead is set when the night target is 100% for an outage ahead.
	OutageAhead bool `json:"outageAhead,omitempty"`
	// Start and End bound the window the battery is to be charged in: the
	// night, or the time before the next outage up to its start.
	Start *time.Time `json:"start,omitempty"`
	End   *time.Time `json:"end,omitempty"`
	// PlannedStart is when the window's session starts, if one is planned.
	PlannedStart *time.Time `json:"plannedStart,omitempty"`
	// Waiting says that the start is due and waits for another session to end.
	Waiting bool `json:"waiting,omitempty"`
	// Last is the outcome of the last window: started, or skipped and why,
	// with when and the battery's SOC then.
	Last    string     `json:"last,omitempty"`
	LastAt  *time.Time `json:"lastAt,omitempty"`
	LastSOC *float64   `json:"lastSoc,omitempty"`
}

type Status struct {
	Active           bool                   `json:"active"`
	Phase            string                 `json:"phase"`
	Trigger          string                 `json:"trigger,omitempty"`
	Night            *PlanStatus            `json:"night,omitempty"`
	BeforeOutage     *PlanStatus            `json:"beforeOutage,omitempty"`
	Settings         Settings               `json:"settings"`
	Previous         driver.GridChargeState `json:"previousSettings,omitempty"`
	StartedAt        *time.Time             `json:"startedAt,omitempty"`
	Deadline         *time.Time             `json:"deadline,omitempty"`
	Remaining        string                 `json:"remaining,omitempty"`
	RemainingSeconds int                    `json:"remainingSeconds,omitempty"`
	StartSOC         float64                `json:"startSoc,omitempty"`
	// TargetVoltage is set when the session stops at a battery voltage
	// instead of the target SOC, as without BMS communication.
	TargetVoltage       float64   `json:"targetVoltage,omitempty"`
	VoltageHoldSeconds  int       `json:"voltageHoldSeconds,omitempty"`
	VoltageHeldSeconds  int       `json:"voltageHeldSeconds,omitempty"`
	CurrentSOC          float64   `json:"currentSoc"`
	BatteryVoltage      float64   `json:"batteryVoltage"`
	EstimatedPowerWatts int       `json:"estimatedPowerWatts"`
	BMSChargeLimitA     float64   `json:"bmsChargeLimitA,omitempty"`
	Reason              string    `json:"reason,omitempty"`
	LastError           string    `json:"lastError,omitempty"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

type Manager struct {
	mu            sync.Mutex
	statePath     string
	io            driver.DeviceIO
	driver        DriverProvider
	state         TelemetrySource
	runtime       Runtime
	resumePending bool
	// socSince is when the measured SOC reached the target, for socHold.
	socSince time.Time
	now      func() time.Time
}

// New creates a manager and loads any session left by a previous run. io must
// bypass the user write guards, because the session writes managed points.
func New(statePath string, io driver.DeviceIO, runtimeState TelemetrySource, drivers DriverProvider) (*Manager, error) {
	manager := &Manager{
		statePath: statePath,
		io:        io,
		driver:    drivers,
		state:     runtimeState,
		now:       func() time.Time { return time.Now().UTC() },
		runtime: Runtime{
			Version: 2,
			Phase:   PhaseIdle,
		},
	}

	if err := manager.load(); err != nil {
		return nil, err
	}
	return manager, nil
}

func RuntimePath(configPath string) string {
	return configPath + ".storm-charge-state.yaml"
}

// IsManagedPoint reports whether a session would change the point, so user
// writes to it must wait until the session ends.
func (m *Manager) IsManagedPoint(id string) bool {
	controller, ok := m.driver().(driver.GridChargeController)
	if !ok {
		return false
	}
	return slices.Contains(controller.GridChargeManagedPoints(), id)
}

// startController returns the controller for a new session, which requires
// the storm charge feature.
func (m *Manager) startController() (driver.GridChargeController, string, error) {
	drv := m.driver()
	controller, ok := drv.(driver.GridChargeController)
	if !ok || !driver.HasFeature(drv, driver.FeatureStormCharge) {
		return nil, "", errors.New("storm charge is not supported by the configured device")
	}
	return controller, drv.Name(), nil
}

// sessionControllerLocked returns the controller that can continue or undo
// the current session. It does not require the storm charge feature, so a
// session can be restored even if the profile no longer offers it, but it
// refuses a driver other than the one that started the session.
func (m *Manager) sessionControllerLocked() (driver.GridChargeController, error) {
	drv := m.driver()
	if drv == nil {
		return nil, errors.New("device driver is not initialized")
	}
	owner := m.runtime.Driver
	// Sessions started before v0.7.0 name the srne driver, whose storm
	// charge the SRNE profiles took over with the same state.
	if owner == legacySRNEDriver && drv.Name() == profileDriver {
		owner = profileDriver
	}
	if drv.Name() != owner {
		return nil, fmt.Errorf("storm charge session was started by driver %q, but driver %q is configured; restore the original driver to finish it", owner, drv.Name())
	}
	controller, ok := drv.(driver.GridChargeController)
	if !ok {
		return nil, fmt.Errorf("driver %q cannot restore a storm charge session", drv.Name())
	}
	return controller, nil
}

const (
	legacySRNEDriver = "srne"
	profileDriver    = "modbus"
)

func ValidateSettings(settings Settings) error {
	if settings.TargetSOC < 50 || settings.TargetSOC > 100 {
		return errors.New("target SOC must be between 50 and 100 percent")
	}
	if settings.MaxCurrentA <= 0 || settings.MaxCurrentA > 120 {
		return errors.New("maximum grid charge current must be greater than 0 and at most 120 A")
	}
	if settings.Timeout.Duration < 5*time.Minute || settings.Timeout.Duration > 24*time.Hour {
		return errors.New("timeout must be between 5 minutes and 24 hours")
	}
	return nil
}

func SettingsFromConfig(cfg config.StormChargeConfig) Settings {
	return Settings{
		TargetSOC:   cfg.TargetSOC,
		MaxCurrentA: cfg.MaxCurrentA,
		Timeout:     cfg.Timeout,
	}
}

func (m *Manager) Run(ctx context.Context) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	m.evaluate()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			m.evaluate()
		}
	}
}

func (m *Manager) Start(settings Settings) error {
	return m.StartAs(settings, TriggerManual)
}

// StartAs starts a session and records what started it.
func (m *Manager) StartAs(settings Settings, trigger string) error {
	if err := ValidateSettings(settings); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.runtime.Active {
		return fmt.Errorf("storm charge is already active")
	}
	controller, driverName, err := m.startController()
	if err != nil {
		return err
	}

	snapshot := m.state.Snapshot()
	currentSOC, err := requiredCanonical(snapshot, metrics.BatterySOC)
	if err != nil {
		return err
	}
	// A session that stops at a voltage does not go by the SOC, which then
	// follows the voltage, unless the SOC is measured.
	if soc, measured := m.measuredGoal(settings); measured {
		currentSOC = soc
	}
	if m.goesBySOC(controller, snapshot, settings) && currentSOC >= float64(settings.TargetSOC) {
		return fmt.Errorf("battery SOC is already %.0f%%, target must be higher", currentSOC)
	}
	if err := controller.CheckGridAvailable(snapshot); err != nil {
		return err
	}
	if limit, ok := controller.GridChargeCurrentLimit(snapshot); ok && limit > 0 && settings.MaxCurrentA > limit {
		return fmt.Errorf("requested %.1f A exceeds the current BMS charge limit of %.1f A", settings.MaxCurrentA, limit)
	}

	previous, err := controller.CaptureGridCharge(m.io, snapshot)
	if err != nil {
		return err
	}

	now := m.now()
	m.socSince = time.Time{}
	m.runtime = Runtime{
		Version:   2,
		Active:    true,
		Phase:     PhaseStarting,
		Driver:    driverName,
		Trigger:   trigger,
		Settings:  settings,
		Previous:  previous,
		StartedAt: now,
		StartSOC:  currentSOC,
		Deadline:  now.Add(settings.Timeout.Duration),
		UpdatedAt: now,
	}
	if err := m.saveLocked(); err != nil {
		m.runtime = Runtime{Version: 2, Phase: PhaseIdle}
		return err
	}

	if err := m.applyLocked(controller); err != nil {
		m.runtime.Phase = PhaseRestoring
		m.runtime.Reason = "start_failed"
		m.runtime.LastError = err.Error()
		m.runtime.UpdatedAt = m.now()
		_ = m.saveLocked()
		if restoreErr := m.restoreLocked(controller, PhaseError, "start_failed"); restoreErr != nil {
			return fmt.Errorf("start storm charge: %v; restore previous settings: %w", err, restoreErr)
		}
		return fmt.Errorf("start storm charge: %w", err)
	}

	m.runtime.Phase = PhaseCharging
	m.runtime.UpdatedAt = m.now()
	m.runtime.LastError = ""
	if err := m.saveLocked(); err != nil {
		m.runtime.Phase = PhaseRestoring
		m.runtime.Reason = "persistence_failed"
		m.runtime.LastError = err.Error()
		if restoreErr := m.restoreLocked(controller, PhaseError, "persistence_failed"); restoreErr != nil {
			return fmt.Errorf("persist active storm charge: %v; restore previous settings: %w", err, restoreErr)
		}
		return fmt.Errorf("persist active storm charge: %w", err)
	}
	log.Printf("storm charge started trigger=%s target_soc=%d max_current=%.1fA timeout=%s", trigger, settings.TargetSOC, settings.MaxCurrentA, settings.Timeout.Duration)
	return nil
}

func (m *Manager) Cancel() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.runtime.Active {
		return nil
	}
	controller, err := m.sessionControllerLocked()
	if err != nil {
		return err
	}
	return m.restoreLocked(controller, PhaseCancelled, "manual_cancel")
}

// Session returns the present session, or the last one.
func (m *Manager) Session() Runtime {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runtime
}

func (m *Manager) IsActive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runtime.Active
}

func (m *Manager) Status(defaults Settings) Status {
	m.mu.Lock()
	defer m.mu.Unlock()

	runtime := m.runtime
	settings := defaults
	if runtime.Active {
		settings = runtime.Settings
	}

	snapshot := m.state.Snapshot()
	soc, _ := optionalCanonical(snapshot, metrics.BatterySOC)
	voltage, _ := optionalCanonical(snapshot, metrics.BatteryVoltage)
	var bmsLimit float64
	var goal driver.VoltageGoal
	byVoltage := false
	if controller, ok := m.driver().(driver.GridChargeController); ok {
		bmsLimit, _ = controller.GridChargeCurrentLimit(snapshot)
		goal, _ = voltageGoal(controller, snapshot)
		byVoltage = !m.goesBySOC(controller, snapshot, settings)
	}
	status := Status{
		Active:              runtime.Active,
		Phase:               runtime.Phase,
		Trigger:             runtime.Trigger,
		Settings:            settings,
		Previous:            runtime.Previous,
		CurrentSOC:          soc,
		BatteryVoltage:      voltage,
		EstimatedPowerWatts: int(settings.MaxCurrentA*voltage + 0.5),
		BMSChargeLimitA:     bmsLimit,
		Reason:              runtime.Reason,
		LastError:           runtime.LastError,
		UpdatedAt:           runtime.UpdatedAt,
		StartSOC:            runtime.StartSOC,
	}
	if byVoltage {
		status.TargetVoltage = goal.Volts
		status.VoltageHoldSeconds = int(goal.Hold / time.Second)
		if runtime.Active && !runtime.VoltageSince.IsZero() {
			status.VoltageHeldSeconds = int(max(m.now().Sub(runtime.VoltageSince), 0) / time.Second)
		}
	}
	if !runtime.StartedAt.IsZero() {
		status.StartedAt = &runtime.StartedAt
	}
	if runtime.Active && !runtime.Deadline.IsZero() {
		status.Deadline = &runtime.Deadline
		remaining := max(runtime.Deadline.Sub(m.now()), 0)
		status.Remaining = remaining.Round(time.Second).String()
		status.RemainingSeconds = int(remaining.Round(time.Second) / time.Second)
	}
	return status
}

func (m *Manager) evaluate() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.runtime.Active {
		return
	}
	snapshot := m.state.Snapshot()
	modbus, ok := snapshot.Services["modbus"]
	if !ok || !modbus.Connected {
		if m.resumePending {
			return
		}
		if m.runtime.Phase != PhaseRestoring {
			m.runtime.Phase = PhaseRestoring
			m.runtime.Reason = "modbus_lost"
			m.runtime.LastError = "waiting for Modbus to restore previous settings"
			m.runtime.UpdatedAt = m.now()
			_ = m.saveLocked()
		}
		return
	}
	controller, err := m.sessionControllerLocked()
	if err != nil {
		if m.runtime.LastError != err.Error() {
			log.Printf("storm charge cannot continue: %v", err)
			m.runtime.LastError = err.Error()
			m.runtime.UpdatedAt = m.now()
			_ = m.saveLocked()
		}
		return
	}
	if m.runtime.Phase == PhaseRestoring {
		if err := m.restoreLocked(controller, finalPhaseForReason(m.runtime.Reason), m.runtime.Reason); err != nil {
			m.runtime.LastError = err.Error()
			m.runtime.UpdatedAt = m.now()
			_ = m.saveLocked()
		}
		return
	}

	now := m.now()
	if !m.runtime.Deadline.IsZero() && !now.Before(m.runtime.Deadline) {
		if err := m.restoreLocked(controller, PhaseTimedOut, "timeout"); err != nil {
			log.Printf("storm charge timeout restore failed: %v", err)
		}
		return
	}

	if !hasRequiredTelemetry(snapshot, controller) {
		return
	}
	if m.resumePending {
		if err := m.applyLocked(controller); err != nil {
			m.runtime.Phase = PhaseRestoring
			m.runtime.Reason = "resume_failed"
			m.runtime.LastError = err.Error()
			m.runtime.UpdatedAt = now
			_ = m.saveLocked()
			return
		}
		m.resumePending = false
		m.runtime.Phase = PhaseCharging
		m.runtime.LastError = ""
		m.runtime.UpdatedAt = now
		_ = m.saveLocked()
	}
	if reason, ok := controller.ActiveFault(snapshot); ok {
		if err := m.restoreLocked(controller, PhaseError, reason); err != nil {
			log.Printf("storm charge fault restore failed: %v", err)
		}
		return
	}
	if err := controller.CheckGridAvailable(snapshot); err != nil {
		if restoreErr := m.restoreLocked(controller, PhaseCancelled, "grid_lost"); restoreErr != nil {
			log.Printf("storm charge grid-loss restore failed: %v", restoreErr)
		}
		return
	}
	if goal, ok := voltageGoal(controller, snapshot); ok {
		// With a measured SOC the session ends at whichever comes first.
		if !m.evaluateMeasuredLocked(controller) {
			m.evaluateVoltageLocked(controller, snapshot, goal)
		}
		return
	}
	if !m.runtime.VoltageSince.IsZero() {
		m.runtime.VoltageSince = time.Time{}
		_ = m.saveLocked()
	}
	soc, err := requiredCanonical(snapshot, metrics.BatterySOC)
	if err != nil {
		return
	}
	if soc >= float64(m.runtime.Settings.TargetSOC) {
		if err := m.restoreLocked(controller, PhaseCompleted, "target_reached"); err != nil {
			log.Printf("storm charge completion restore failed: %v", err)
		}
	}
}

// measuredGoal returns the measured SOC when it can end a session with
// settings. A target of 100% is left to the voltage where there is a voltage
// goal: a BMS shows 100% before the battery is balanced.
func (m *Manager) measuredGoal(settings Settings) (float64, bool) {
	meter, ok := m.state.(SOCMeter)
	if !ok || settings.TargetSOC >= 100 {
		return 0, false
	}
	return meter.MeasuredSOC()
}

// goesBySOC reports whether a session with settings stops at the target SOC,
// rather than at a voltage alone.
func (m *Manager) goesBySOC(controller driver.GridChargeController, snapshot state.Snapshot, settings Settings) bool {
	if _, byVoltage := voltageGoal(controller, snapshot); !byVoltage {
		return true
	}
	_, measured := m.measuredGoal(settings)
	return measured
}

// evaluateMeasuredLocked completes the session once the measured SOC has
// stayed at the target for socHold, and reports whether it did.
func (m *Manager) evaluateMeasuredLocked(controller driver.GridChargeController) bool {
	soc, ok := m.measuredGoal(m.runtime.Settings)
	if !ok || soc < float64(m.runtime.Settings.TargetSOC) {
		m.socSince = time.Time{}
		return false
	}
	now := m.now()
	if m.socSince.IsZero() {
		m.socSince = now
	}
	if now.Sub(m.socSince) < socHold {
		return false
	}
	if err := m.restoreLocked(controller, PhaseCompleted, "target_reached"); err != nil {
		log.Printf("storm charge completion restore failed: %v", err)
	}
	return true
}

// voltageGoal returns the voltage a session stops at, when the device's mode
// calls for one now.
func voltageGoal(controller driver.GridChargeController, snapshot state.Snapshot) (driver.VoltageGoal, bool) {
	target, ok := controller.(driver.GridChargeVoltageTarget)
	if !ok {
		return driver.VoltageGoal{}, false
	}
	return target.GridChargeVoltageGoal(snapshot)
}

// evaluateVoltageLocked completes the session once the battery voltage has
// stayed at the goal for its hold time; a dip below starts the hold again.
func (m *Manager) evaluateVoltageLocked(controller driver.GridChargeController, snapshot state.Snapshot, goal driver.VoltageGoal) {
	voltage, err := requiredCanonical(snapshot, metrics.BatteryVoltage)
	if err != nil {
		return
	}
	now := m.now()
	if voltage < goal.Volts-goal.Margin {
		if !m.runtime.VoltageSince.IsZero() {
			log.Printf("storm charge battery fell to %.2f V, below %.2f V: the hold starts again once it is back",
				voltage, goal.Volts-goal.Margin)
			m.runtime.VoltageSince = time.Time{}
			_ = m.saveLocked()
		}
		return
	}
	if m.runtime.VoltageSince.IsZero() {
		m.runtime.VoltageSince = now
		m.runtime.UpdatedAt = now
		_ = m.saveLocked()
		log.Printf("storm charge battery at %.2f V, within %.2f V of the %.2f V charge voltage: done if it stays at %.2f V or above for %s",
			voltage, goal.Margin, goal.Volts, goal.Volts-goal.Margin, goal.Hold)
		return
	}
	if now.Sub(m.runtime.VoltageSince) >= goal.Hold {
		if err := m.restoreLocked(controller, PhaseCompleted, "target_voltage_reached"); err != nil {
			log.Printf("storm charge completion restore failed: %v", err)
		}
	}
}

func (m *Manager) applyLocked(controller driver.GridChargeController) error {
	return controller.ApplyGridCharge(m.io, driver.GridChargeTarget{
		TargetSOC:   m.runtime.Settings.TargetSOC,
		MaxCurrentA: m.runtime.Settings.MaxCurrentA,
	})
}

func (m *Manager) restoreLocked(controller driver.GridChargeController, finalPhase, reason string) error {
	m.runtime.Phase = PhaseRestoring
	m.runtime.Reason = reason
	m.runtime.UpdatedAt = m.now()
	_ = m.saveLocked()

	if err := controller.RestoreGridCharge(m.io, m.runtime.Previous); err != nil {
		m.runtime.LastError = err.Error()
		m.runtime.UpdatedAt = m.now()
		_ = m.saveLocked()
		return err
	}

	if soc, ok := optionalCanonical(m.state.Snapshot(), metrics.BatterySOC); ok {
		m.runtime.EndSOC = &soc
	}
	m.runtime.Active = false
	m.runtime.Phase = finalPhase
	m.runtime.LastError = ""
	m.runtime.Deadline = time.Time{}
	m.runtime.UpdatedAt = m.now()
	if err := m.saveLocked(); err != nil {
		m.runtime.Active = true
		m.runtime.Phase = PhaseRestoring
		m.runtime.LastError = err.Error()
		return err
	}
	log.Printf("storm charge stopped phase=%s reason=%s", finalPhase, reason)
	return nil
}

func finalPhaseForReason(reason string) string {
	switch reason {
	case "target_reached", "target_voltage_reached":
		return PhaseCompleted
	case "timeout":
		return PhaseTimedOut
	case "manual_cancel", "grid_lost":
		return PhaseCancelled
	default:
		return PhaseError
	}
}

func hasRequiredTelemetry(snapshot state.Snapshot, controller driver.GridChargeController) bool {
	if _, ok := snapshot.Canonical(metrics.BatterySOC); !ok {
		return false
	}
	for _, id := range controller.GridChargeRequiredPoints() {
		if _, ok := snapshot.Value(id); !ok {
			return false
		}
	}
	return true
}

// requiredCanonical and optionalCanonical read a canonical metric as a number.
func requiredCanonical(snapshot state.Snapshot, metric string) (float64, error) {
	value, ok := optionalCanonical(snapshot, metric)
	if !ok {
		return 0, fmt.Errorf("telemetry %s is not available", metric)
	}
	return value, nil
}

func optionalCanonical(snapshot state.Snapshot, metric string) (float64, bool) {
	value, ok := snapshot.Canonical(metric)
	if !ok {
		return 0, false
	}
	return value.Float()
}

func (m *Manager) load() error {
	data, err := os.ReadFile(m.statePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read storm charge runtime state: %w", err)
	}
	if err := yaml.Unmarshal(data, &m.runtime); err != nil {
		return fmt.Errorf("parse storm charge runtime state: %w", err)
	}
	if m.runtime.Version != 2 {
		return fmt.Errorf("unsupported storm charge runtime state version %d", m.runtime.Version)
	}
	if m.runtime.Phase == "" {
		m.runtime.Phase = PhaseIdle
	}
	m.resumePending = m.runtime.Active
	return nil
}

func (m *Manager) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(m.statePath), 0o755); err != nil {
		return fmt.Errorf("create storm charge state directory: %w", err)
	}
	data, err := yaml.Marshal(&m.runtime)
	if err != nil {
		return fmt.Errorf("marshal storm charge runtime state: %w", err)
	}
	tmpPath := m.statePath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return fmt.Errorf("write storm charge runtime state: %w", err)
	}
	if err := os.Rename(tmpPath, m.statePath); err != nil {
		return fmt.Errorf("replace storm charge runtime state: %w", err)
	}
	return nil
}
