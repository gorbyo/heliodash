package srne

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// SRNE machine_state labels that mark a switch of the output source.
const (
	machineStateGrid    = "AC Power Operation"
	machineStateBattery = "Inverter Operation"
)

var _ driver.TelemetryDeriver = (*Driver)(nil)

// NewTelemetryDeriver returns the SRNE-specific derivations: battery energy
// estimated from amp-hour counters and the battery type, and the time and SOC
// of the last switch between grid and battery operation.
func (d *Driver) NewTelemetryDeriver() metrics.Deriver {
	byID := make(map[string]registers.Register, len(d.catalog))
	for _, reg := range d.catalog {
		byID[reg.ID] = reg
	}
	return &telemetryDeriver{registers: byID}
}

type switchEvent struct {
	At        time.Time
	SOC       float64
	UpdatedAt time.Time
}

type telemetryDeriver struct {
	registers        map[string]registers.Register
	lastMachineState string
	lastSwitchGrid   switchEvent
	lastSwitchBatt   switchEvent
}

func (d *telemetryDeriver) Observe(current metrics.Values) {
	machineState := current["machine_state"]
	state := machineState.Rendered
	previous := d.lastMachineState
	if state != "" {
		d.lastMachineState = state
	}
	if previous == "" || state == "" || state == previous {
		return
	}

	soc := current["battery_soc"]
	event := switchEvent{At: machineState.UpdatedAt, UpdatedAt: machineState.UpdatedAt}
	event.SOC, _ = soc.Float()
	if soc.UpdatedAt.After(event.UpdatedAt) {
		event.UpdatedAt = soc.UpdatedAt
	}

	switch state {
	case machineStateGrid:
		d.lastSwitchGrid = event
	case machineStateBattery:
		d.lastSwitchBatt = event
	}
}

func (d *telemetryDeriver) Derive(current metrics.Values) []registers.DecodedValue {
	derived := make([]registers.DecodedValue, 0, 6)
	derived = append(derived, d.batteryEnergy(current)...)
	derived = append(derived, d.gridImport(current)...)
	derived = append(derived, d.switchValues("last_switch_to_grid_at", "last_switch_to_grid_soc", d.lastSwitchGrid)...)
	derived = append(derived, d.switchValues("last_switch_to_battery_at", "last_switch_to_battery_soc", d.lastSwitchBatt)...)
	derived = append(derived, d.clockDrift(current)...)
	return derived
}

// clockDrift compares the inverter clock with the moment it was read. The
// inverter keeps local time without a zone, so it is read in HelioDash's.
func (d *telemetryDeriver) clockDrift(current metrics.Values) []registers.DecodedValue {
	reg, ok := d.registers["inverter_clock_drift"]
	if !ok {
		return nil
	}
	clock, ok := current["inverter_clock"]
	if !ok || clock.UpdatedAt.IsZero() {
		return nil
	}
	at, err := time.ParseInLocation("2006-01-02 15:04:05", clock.Rendered, time.Local)
	if err != nil {
		return nil
	}
	drift := math.Round(at.Sub(clock.UpdatedAt).Seconds())
	return []registers.DecodedValue{reg.SynthesizeNumber(drift, clock.UpdatedAt)}
}

func (d *telemetryDeriver) batteryEnergy(current metrics.Values) []registers.DecodedValue {
	nominalVoltage, ok := nominalBatteryVoltage(current["battery_type"])
	if !ok {
		return nil
	}

	derived := make([]registers.DecodedValue, 0, 2)
	for _, pair := range []struct{ input, output string }{
		{"total_battery_charge_ah", "battery_charge_energy_total_estimate"},
		{"total_battery_discharge_ah", "battery_discharge_energy_total_estimate"},
	} {
		reg, ok := d.registers[pair.output]
		if !ok {
			continue
		}
		input, ok := current[pair.input]
		if !ok {
			continue
		}
		ampHours, ok := input.Float()
		if !ok {
			continue
		}
		derived = append(derived, reg.SynthesizeNumber(ampHours*nominalVoltage/1000, input.UpdatedAt))
	}
	return derived
}

// gridImport sums the grid counters of each grid import point of the
// profile; a sum is reported only when all its counters are known.
func (d *telemetryDeriver) gridImport(current metrics.Values) []registers.DecodedValue {
	derived := make([]registers.DecodedValue, 0, len(aspGridImportParts))
	for id, parts := range aspGridImportParts {
		reg, ok := d.registers[id]
		if !ok {
			continue
		}
		var sum float64
		var updatedAt time.Time
		complete := true
		for _, part := range parts {
			value, ok := current[part]
			number, isNumber := value.Float()
			if !ok || !isNumber {
				complete = false
				break
			}
			sum += number
			if value.UpdatedAt.After(updatedAt) {
				updatedAt = value.UpdatedAt
			}
		}
		if complete {
			derived = append(derived, reg.SynthesizeNumber(sum, updatedAt))
		}
	}
	return derived
}

func (d *telemetryDeriver) switchValues(atID, socID string, event switchEvent) []registers.DecodedValue {
	if event.At.IsZero() {
		return nil
	}

	derived := make([]registers.DecodedValue, 0, 2)
	if reg, ok := d.registers[atID]; ok {
		rendered := event.At.Format(time.RFC3339)
		derived = append(derived, reg.Synthesize(rendered, rendered, event.UpdatedAt))
	}
	if reg, ok := d.registers[socID]; ok {
		soc := math.Round(event.SOC)
		derived = append(derived, reg.Synthesize(soc, strconv.FormatFloat(soc, 'f', 0, 64), event.UpdatedAt))
	}
	return derived
}

// nominalBatteryVoltage reads the nominal pack voltage from a battery type
// label such as "LFP x16" (3.2 V per cell) or "Ternary Li x14" (3.7 V).
func nominalBatteryVoltage(value registers.DecodedValue) (float64, bool) {
	label := value.Rendered
	if label == "" {
		if text, ok := value.Value.(string); ok {
			label = text
		}
	}

	fields := strings.Fields(label)
	if len(fields) < 2 {
		return 0, false
	}

	cellToken := fields[len(fields)-1]
	if !strings.HasPrefix(cellToken, "x") {
		return 0, false
	}
	cells, err := strconv.Atoi(strings.TrimPrefix(cellToken, "x"))
	if err != nil || cells <= 0 {
		return 0, false
	}

	switch {
	case strings.HasPrefix(label, "LFP "):
		return float64(cells) * 3.2, true
	case strings.HasPrefix(label, "Ternary Li "):
		return float64(cells) * 3.7, true
	default:
		return 0, false
	}
}
