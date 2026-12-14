package srne

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gorbyo/solargo/internal/driver"
)

// Grid charging uses the SPI H3P timed utility-charging function: three slot
// pairs at 0xE026..0xE02B followed by the enable flag at 0xE02C.
const (
	timedChargeAddress = 0xE026
	timedChargeWords   = 7

	pointChargeCutoffSOC     = "battery_charge_cutoff_soc"
	pointMainsChargeCurrent  = "mains_charge_current_limit"
	pointMaximumChargeAmpere = "maximum_charge_current"
	pointGridFrequency       = "grid_frequency"

	// Keys of the captured state. They match the fields of the recovery file
	// written before drivers existed, so those files still restore.
	stateChargeCutoffSOC = "battery_charge_cutoff_soc"
	stateMainsCurrentA   = "mains_charge_current_a"
	stateTimedSchedule   = "timed_charge_schedule"
)

var _ driver.GridChargeController = (*Driver)(nil)

var (
	gridVoltagePoints = []string{"grid_voltage_phase_a", "grid_voltage_phase_b", "grid_voltage_phase_c"}
	faultPoints       = []string{"fault_code_1", "fault_code_2"}

	// stormSchedule enables near-full-day utility windows, which avoids
	// depending on the inverter's current RTC. This firmware validates all
	// three slot pairs when the function is enabled, rejects zero-length
	// unused slots, and normalizes a 00:00 start to 00:01.
	stormSchedule = []uint16{0x0001, 0x173B, 0x0001, 0x173B, 0x0001, 0x173B, 1}
)

// GridChargeManagedPoints includes the timed utility-charging points, because
// a session overwrites and later restores them.
func (d *Driver) GridChargeManagedPoints() []string {
	return []string{
		pointChargeCutoffSOC, pointMainsChargeCurrent,
		"timed_charge_slot_1_start", "timed_charge_slot_1_end",
		"timed_charge_slot_2_start", "timed_charge_slot_2_end",
		"timed_charge_slot_3_start", "timed_charge_slot_3_end",
		"timed_utility_charging",
	}
}

func (d *Driver) GridChargeRequiredPoints() []string {
	points := []string{pointChargeCutoffSOC, pointMainsChargeCurrent}
	points = append(points, gridVoltagePoints...)
	return append(points, pointGridFrequency)
}

func (d *Driver) GridChargeCurrentLimit(t driver.Telemetry) (float64, bool) {
	return optionalNumeric(t, pointMaximumChargeAmpere)
}

func (d *Driver) CheckGridAvailable(t driver.Telemetry) error {
	for _, id := range gridVoltagePoints {
		voltage, err := requiredNumeric(t, id)
		if err != nil {
			return err
		}
		if voltage < 170 || voltage > 280 {
			return fmt.Errorf("grid is unavailable: %s is %.1f V", id, voltage)
		}
	}
	frequency, err := requiredNumeric(t, pointGridFrequency)
	if err != nil {
		return err
	}
	if frequency < 45 || frequency > 65 {
		return fmt.Errorf("grid is unavailable: frequency is %.2f Hz", frequency)
	}
	return nil
}

func (d *Driver) ActiveFault(t driver.Telemetry) (string, bool) {
	for _, id := range faultPoints {
		if value, ok := t.Value(id); ok && value.Raw != 0 {
			return fmt.Sprintf("%s_%d", id, value.Raw), true
		}
	}
	return "", false
}

func (d *Driver) CaptureGridCharge(io driver.DeviceIO, t driver.Telemetry) (driver.GridChargeState, error) {
	cutoff, err := requiredNumeric(t, pointChargeCutoffSOC)
	if err != nil {
		return nil, err
	}
	current, err := requiredNumeric(t, pointMainsChargeCurrent)
	if err != nil {
		return nil, err
	}
	schedule, err := io.ReadHoldingWords(timedChargeAddress, timedChargeWords)
	if err != nil {
		return nil, fmt.Errorf("read timed utility charging settings: %w", err)
	}
	return driver.GridChargeState{
		stateChargeCutoffSOC: int(cutoff),
		stateMainsCurrentA:   current,
		stateTimedSchedule:   schedule,
	}, nil
}

func (d *Driver) ApplyGridCharge(io driver.DeviceIO, target driver.GridChargeTarget) error {
	writes := []struct {
		id    string
		value any
	}{
		{id: pointChargeCutoffSOC, value: target.TargetSOC},
		{id: pointMainsChargeCurrent, value: target.MaxCurrentA},
	}
	for _, write := range writes {
		if err := io.WriteRegister(write.id, write.value); err != nil {
			return fmt.Errorf("write %s: %w", write.id, err)
		}
	}

	if err := writeTimedChargeSchedule(io, stormSchedule); err != nil {
		return fmt.Errorf("enable timed utility charging: %w", err)
	}
	return nil
}

// RestoreGridCharge restores the schedule first, then the current limit and
// the charge cut-off. A missing value is reported instead of written as zero.
func (d *Driver) RestoreGridCharge(io driver.DeviceIO, previous driver.GridChargeState) error {
	errorsFound := make([]string, 0)

	schedule, err := stateWords(previous, stateTimedSchedule)
	switch {
	case err != nil:
		errorsFound = append(errorsFound, fmt.Sprintf("timed utility charging: %v", err))
	case len(schedule) == timedChargeWords:
		if err := writeTimedChargeSchedule(io, schedule); err != nil {
			errorsFound = append(errorsFound, fmt.Sprintf("timed utility charging: %v", err))
		}
	}

	current, err := stateFloat(previous, stateMainsCurrentA)
	if err == nil {
		err = io.WriteRegister(pointMainsChargeCurrent, current)
	}
	if err != nil {
		errorsFound = append(errorsFound, fmt.Sprintf("%s: %v", pointMainsChargeCurrent, err))
	}

	cutoff, err := stateInt(previous, stateChargeCutoffSOC)
	if err == nil {
		err = io.WriteRegister(pointChargeCutoffSOC, cutoff)
	}
	if err != nil {
		errorsFound = append(errorsFound, fmt.Sprintf("%s: %v", pointChargeCutoffSOC, err))
	}

	if len(errorsFound) > 0 {
		return errors.New(strings.Join(errorsFound, "; "))
	}
	return nil
}

func writeTimedChargeSchedule(io driver.WordIO, values []uint16) error {
	if len(values) != timedChargeWords {
		return fmt.Errorf("timed utility charging requires %d words", timedChargeWords)
	}

	// Disable first when restoring an inactive schedule, then restore all slot
	// values. For an active schedule, enable only after every slot is valid.
	if values[6] == 0 {
		if err := io.WriteHoldingWords(timedChargeAddress+6, values[6:7]); err != nil {
			return fmt.Errorf("write OnTimeChargeEn: %w", err)
		}
	}
	for offset := 0; offset < 6; offset++ {
		if err := io.WriteHoldingWords(timedChargeAddress+uint16(offset), values[offset:offset+1]); err != nil {
			return fmt.Errorf("write timed charge slot register 0x%04X: %w", timedChargeAddress+uint16(offset), err)
		}
	}
	if values[6] != 0 {
		if err := io.WriteHoldingWords(timedChargeAddress+6, values[6:7]); err != nil {
			return fmt.Errorf("write OnTimeChargeEn: %w", err)
		}
	}
	return nil
}

func requiredNumeric(t driver.Telemetry, id string) (float64, error) {
	value, ok := optionalNumeric(t, id)
	if !ok {
		return 0, fmt.Errorf("telemetry %s is not available", id)
	}
	return value, nil
}

func optionalNumeric(t driver.Telemetry, id string) (float64, bool) {
	value, ok := t.Value(id)
	if !ok {
		return 0, false
	}
	return value.Float()
}

// stateFloat, stateInt and stateWords read captured values both as captured
// and after a YAML round trip.
func stateFloat(state driver.GridChargeState, key string) (float64, error) {
	switch typed := state[key].(type) {
	case float64:
		return typed, nil
	case int:
		return float64(typed), nil
	case int64:
		return float64(typed), nil
	case uint64:
		return float64(typed), nil
	case nil:
		return 0, fmt.Errorf("previous value %s is missing", key)
	default:
		return 0, fmt.Errorf("previous value %s has unexpected type %T", key, typed)
	}
}

func stateInt(state driver.GridChargeState, key string) (int, error) {
	value, err := stateFloat(state, key)
	if err != nil {
		return 0, err
	}
	if value != float64(int(value)) {
		return 0, fmt.Errorf("previous value %s is not an integer: %v", key, value)
	}
	return int(value), nil
}

func stateWords(state driver.GridChargeState, key string) ([]uint16, error) {
	switch typed := state[key].(type) {
	case nil:
		return nil, nil
	case []uint16:
		return typed, nil
	case []any:
		words := make([]uint16, len(typed))
		for index, item := range typed {
			value, err := stateFloat(driver.GridChargeState{key: item}, key)
			if err != nil {
				return nil, err
			}
			if value < 0 || value > 0xFFFF || value != float64(int(value)) {
				return nil, fmt.Errorf("previous value %s[%d] is not a 16-bit word: %v", key, index, value)
			}
			words[index] = uint16(value)
		}
		return words, nil
	default:
		return nil, fmt.Errorf("previous value %s has unexpected type %T", key, typed)
	}
}
