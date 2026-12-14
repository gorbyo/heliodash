package driver

import "github.com/gorbyo/solargo/internal/registers"

// Canonical point IDs that the core reads directly. Every driver should
// expose them under these IDs.
const (
	PointBatterySOC     = "battery_soc"
	PointBatteryVoltage = "battery_voltage"
)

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
	// can be evaluated, in addition to PointBatterySOC.
	GridChargeRequiredPoints() []string
	// GridChargeCurrentLimit returns the battery charge current the BMS
	// currently allows, if the device reports one.
	GridChargeCurrentLimit(t Telemetry) (float64, bool)
	// CheckGridAvailable returns an error when the grid cannot be used for
	// charging.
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
