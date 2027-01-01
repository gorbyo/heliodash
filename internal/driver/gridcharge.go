// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package driver

import (
	"errors"
	"time"

	"github.com/gorbyo/heliodash/internal/registers"
)

// ErrNoGrid says that the device has no usable grid at its input.
var ErrNoGrid = errors.New("grid is unavailable")

// Telemetry gives drivers read access to the latest decoded values.
type Telemetry interface {
	Value(id string) (registers.DecodedValue, bool)
}

// DeviceIO is the device access that automations hand to drivers: catalog
// point writes plus raw register blocks. Writes through it bypass the user
// write guards, so only automations may use it.
type DeviceIO interface {
	WordIO
	WriteRegister(id string, value any) error
}

// GridChargeTarget is what a grid-charge session asks the device to do.
type GridChargeTarget struct {
	TargetSOC   int
	MaxCurrentA float64
}

// VoltageGoal ends a grid-charge session when the battery voltage stays at
// or above Volts minus Margin for Hold, in place of the target SOC.
type VoltageGoal struct {
	Volts  float64
	Margin float64
	Hold   time.Duration
}

// GridChargeVoltageTarget is implemented by controllers whose devices, in
// some modes, report a SOC that follows the voltage, such as without BMS
// communication: a session then stops at a voltage instead.
type GridChargeVoltageTarget interface {
	// GridChargeVoltageGoal returns the goal when the device's mode calls
	// for one now.
	GridChargeVoltageGoal(t Telemetry) (VoltageGoal, bool)
}

// GridChargeState holds the device settings captured before a grid-charge
// session. The driver defines its keys and values; the core persists it as
// YAML for crash recovery, so the driver must accept the generic types a YAML
// round trip produces (int instead of uint16, []any instead of typed slices).
type GridChargeState map[string]any

// GridChargeController is implemented by drivers that can charge the battery
// from the grid to a target SOC and then restore the previous settings. The
// core owns the session lifecycle, timeout and persistence; the driver owns
// every device-specific step.
//
// A driver that implements it may still turn FeatureStormCharge off for some
// profiles. Starting a session requires the feature; restoring an existing
// session requires only this interface, so a session can always be undone.
type GridChargeController interface {
	// GridChargeManagedPoints lists the points a session changes. User writes
	// to them are refused while a session is active.
	GridChargeManagedPoints() []string
	// GridChargeRequiredPoints lists the telemetry a session needs before it
	// can be evaluated, in addition to the canonical battery SOC.
	GridChargeRequiredPoints() []string
	// GridChargeCurrentLimit returns the battery charge current the BMS
	// currently allows, if the device reports one.
	GridChargeCurrentLimit(t Telemetry) (float64, bool)
	// CheckGridAvailable returns an error when the grid cannot be used for
	// charging, ErrNoGrid when the device has none.
	CheckGridAvailable(t Telemetry) error
	// ActiveFault returns a short reason when the device reports a fault.
	ActiveFault(t Telemetry) (string, bool)
	// CaptureGridCharge reads the settings that ApplyGridCharge will change.
	CaptureGridCharge(io DeviceIO, t Telemetry) (GridChargeState, error)
	// ApplyGridCharge configures the device to charge from the grid.
	ApplyGridCharge(io DeviceIO, target GridChargeTarget) error
	// RestoreGridCharge writes back the captured settings. It should attempt
	// every step and report all failures together.
	RestoreGridCharge(io DeviceIO, previous GridChargeState) error
}
