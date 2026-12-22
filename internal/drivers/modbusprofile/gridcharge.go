// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// Keys of the state a grid-charge session captures. They are those of the
// srne driver's recovery file, so a session it started still restores.
const (
	stateTargetSOC = "battery_charge_cutoff_soc"
	stateCurrentA  = "mains_charge_current_a"
	stateSchedule  = "timed_charge_schedule"
	stateSettings  = "grid_charge_settings"
)

// GridCharge names the points and values of managed grid charging (storm
// charge). The procedure is HelioDash's: capture the settings, write the
// target, the current and the schedule, watch, and restore them.
type GridCharge struct {
	// TargetSOC is the writable point of the state of charge the battery
	// charges to.
	TargetSOC string `yaml:"target_soc"`
	// TargetSOCRequires says when the device takes the target SOC. When it
	// does not hold, the target SOC is neither written nor restored, and
	// HelioDash alone stops the session at the target.
	TargetSOCRequires *Condition `yaml:"target_soc_requires,omitempty"`
	// Current is the writable point of the grid charge current, in A.
	Current string `yaml:"current"`
	// CurrentLimit is an optional point of the charge current the BMS
	// allows, an upper bound for the requested current.
	CurrentLimit string `yaml:"current_limit,omitempty"`
	// Schedule is a block of registers that enables charging from the
	// grid.
	Schedule *Schedule `yaml:"schedule,omitempty"`
	// GridCheck says when the grid can be used.
	GridCheck GridCheck `yaml:"grid_check,omitempty"`
	// Faults are points that report a fault when not zero.
	Faults []string `yaml:"faults,omitempty"`
	// Settings are changed for the session and restored after it, such as a
	// charging priority that would keep the grid from charging.
	Settings []SessionSetting `yaml:"settings,omitempty"`
	// VoltageTarget ends a session at a battery voltage while When holds,
	// for modes where the SOC follows the voltage and jumps with the charge.
	VoltageTarget *VoltageTarget `yaml:"voltage_target,omitempty"`
}

// VoltageTarget is reached when the battery voltage stays at or above the
// value of Reach, a voltage setting such as the boost charge voltage, less
// Margin volts, for HoldMinutes.
type VoltageTarget struct {
	When        Condition `yaml:"when"`
	Reach       string    `yaml:"reach"`
	Margin      float64   `yaml:"margin,omitempty"`
	HoldMinutes float64   `yaml:"hold_minutes"`
}

// SessionSetting sets Point to Value while a session runs, when its raw
// value is one of When. A session applies the settings in order and restores
// them in reverse. PauseMS waits after the setting is applied, and before it
// is restored, for the device to take a change before the next one, such as
// time slots turned off before the operating mode changes.
type SessionSetting struct {
	Point   string  `yaml:"point"`
	Value   int64   `yaml:"value"`
	When    []int64 `yaml:"when"`
	PauseMS int     `yaml:"pause_ms,omitempty"`
}

// pauser is implemented by test doubles that record pauses instead of
// sleeping.
type pauser interface{ Pause(time.Duration) }

// pause waits ms milliseconds, or has io record the pause.
func pause(io driver.DeviceIO, ms int) {
	if ms <= 0 {
		return
	}
	d := time.Duration(ms) * time.Millisecond
	if p, ok := io.(pauser); ok {
		p.Pause(d)
		return
	}
	time.Sleep(d)
}

// Schedule is written during a session and restored afterwards. Its last
// word enables it: it is written first when it turns the schedule off and
// last when it turns it on, so the device never checks a half-written
// schedule.
type Schedule struct {
	Address Address  `yaml:"address"`
	Words   uint16   `yaml:"words"`
	Values  []uint16 `yaml:"values"`
	// Points are the points of the block, which user writes may not
	// change during a session.
	Points []string `yaml:"points,omitempty"`
}

// GridCheck holds the ranges within which the grid is usable.
type GridCheck struct {
	Voltage   *Range `yaml:"voltage,omitempty"`
	Frequency *Range `yaml:"frequency,omitempty"`
}

// IsZero lets omitempty drop an empty grid check.
func (g GridCheck) IsZero() bool { return g.Voltage == nil && g.Frequency == nil }

// Range is the usable range of one point, or of several, such as the
// voltages of three phases.
type Range struct {
	Point  string   `yaml:"point,omitempty"`
	Points []string `yaml:"points,omitempty"`
	Min    float64  `yaml:"min"`
	Max    float64  `yaml:"max"`
}

func (r Range) ids() []string {
	if r.Point != "" {
		return append([]string{r.Point}, r.Points...)
	}
	return r.Points
}

func checkGridCharge(g *GridCharge, catalog []registers.Register) error {
	if g == nil {
		return nil
	}
	wrapped := func(err error) error { return fmt.Errorf("grid_charge: %w", err) }
	for _, id := range []string{g.TargetSOC, g.Current} {
		reg, err := numericInput(catalog, id)
		if err != nil {
			return wrapped(err)
		}
		if !reg.Writable {
			return wrapped(fmt.Errorf("%s must be writable", id))
		}
	}
	if g.CurrentLimit != "" {
		if _, err := numericInput(catalog, g.CurrentLimit); err != nil {
			return wrapped(err)
		}
	}
	if s := g.Schedule; s != nil {
		if s.Words == 0 || int(s.Words) != len(s.Values) {
			return wrapped(fmt.Errorf("schedule has %d words and %d values", s.Words, len(s.Values)))
		}
		if uint32(s.Address)+uint32(s.Words) > 0x10000 {
			return wrapped(errors.New("schedule runs past register 0xFFFF"))
		}
		for _, id := range s.Points {
			reg, ok := registers.FindByID(catalog, id)
			if !ok {
				return wrapped(fmt.Errorf("the profile has no point %q", id))
			}
			if reg.Synthetic || reg.Address < uint16(s.Address) || uint32(reg.Address)+uint32(reg.Count) > uint32(s.Address)+uint32(s.Words) {
				return wrapped(fmt.Errorf("schedule point %s is not inside the schedule's registers", id))
			}
		}
	}
	if g.TargetSOCRequires != nil {
		if err := checkCondition(*g.TargetSOCRequires, catalog); err != nil {
			return wrapped(fmt.Errorf("target_soc_requires: %w", err))
		}
	}
	if v := g.VoltageTarget; v != nil {
		if err := checkCondition(v.When, catalog); err != nil {
			return wrapped(fmt.Errorf("voltage_target: %w", err))
		}
		reg, ok := registers.FindByID(catalog, v.Reach)
		if !ok {
			return wrapped(fmt.Errorf("voltage_target: the profile has no point %q", v.Reach))
		}
		if reg.Unit != "V" {
			return wrapped(fmt.Errorf("voltage_target: reach %s must be in V, not %q", v.Reach, reg.Unit))
		}
		if v.Margin < 0 || v.Margin > 5 {
			return wrapped(fmt.Errorf("voltage_target: margin must be 0 to 5 V, not %v", v.Margin))
		}
		if v.HoldMinutes <= 0 || v.HoldMinutes > 120 {
			return wrapped(fmt.Errorf("voltage_target: hold_minutes must be above 0 and at most 120, not %v", v.HoldMinutes))
		}
	}
	for _, s := range g.Settings {
		reg, ok := registers.FindByID(catalog, s.Point)
		if !ok {
			return wrapped(fmt.Errorf("the profile has no point %q", s.Point))
		}
		if !reg.Writable || reg.Synthetic || reg.Count != 1 {
			return wrapped(fmt.Errorf("setting %s must be a writable point of one register", s.Point))
		}
		if len(s.When) == 0 {
			return wrapped(fmt.Errorf("setting %s needs when", s.Point))
		}
		if _, err := reg.EncodeWrite(s.Value); err != nil {
			return wrapped(fmt.Errorf("setting %s: value %d: %w", s.Point, s.Value, err))
		}
		if s.PauseMS < 0 || s.PauseMS > 10000 {
			return wrapped(fmt.Errorf("setting %s: pause_ms must be 0 to 10000, not %d", s.Point, s.PauseMS))
		}
	}
	for name, r := range map[string]*Range{"voltage": g.GridCheck.Voltage, "frequency": g.GridCheck.Frequency} {
		if r == nil {
			continue
		}
		if len(r.ids()) == 0 || r.Min >= r.Max {
			return wrapped(fmt.Errorf("grid_check %s needs points and min below max", name))
		}
		for _, id := range r.ids() {
			if _, err := numericInput(catalog, id); err != nil {
				return wrapped(err)
			}
		}
	}
	for _, id := range g.Faults {
		if _, err := polledInput(catalog, id); err != nil {
			return wrapped(err)
		}
	}
	return nil
}

// gridChargeDriver is a profile driver whose profile has grid_charge. Only
// it implements driver.GridChargeController, whose presence tells the core
// that a device can charge from the grid.
type gridChargeDriver struct {
	*Driver
}

var _ driver.GridChargeController = (*gridChargeDriver)(nil)

func (d *gridChargeDriver) spec() *GridCharge { return d.profile.GridCharge }

func (d *gridChargeDriver) GridChargeManagedPoints() []string {
	g := d.spec()
	points := []string{g.TargetSOC, g.Current}
	if g.Schedule != nil {
		points = append(points, g.Schedule.Points...)
	}
	for _, s := range g.Settings {
		points = append(points, s.Point)
	}
	return points
}

func (d *gridChargeDriver) GridChargeRequiredPoints() []string {
	g := d.spec()
	points := []string{g.TargetSOC, g.Current}
	if g.GridCheck.Voltage != nil {
		points = append(points, g.GridCheck.Voltage.ids()...)
	}
	if g.GridCheck.Frequency != nil {
		points = append(points, g.GridCheck.Frequency.ids()...)
	}
	for _, s := range g.Settings {
		points = append(points, s.Point)
	}
	if v := g.VoltageTarget; v != nil {
		points = append(points, v.When.Point, v.Reach)
	}
	return points
}

// readRaw reads the raw value of a one-register point from the device.
func (d *gridChargeDriver) readRaw(io driver.WordIO, id string) (uint16, error) {
	reg, ok := registers.FindByID(d.profile.Catalog, id)
	if !ok {
		return 0, fmt.Errorf("the profile has no point %q", id)
	}
	words, err := io.ReadHoldingWords(reg.Address, 1)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", id, err)
	}
	if len(words) != 1 {
		return 0, fmt.Errorf("read %s: %d words", id, len(words))
	}
	return words[0], nil
}

// targetSOCAllowed reads whether the device takes the target SOC now.
func (d *gridChargeDriver) targetSOCAllowed(io driver.WordIO) (bool, error) {
	c := d.spec().TargetSOCRequires
	if c == nil {
		return true, nil
	}
	raw, err := d.readRaw(io, c.Point)
	if err != nil {
		return false, err
	}
	return c.holds(raw), nil
}

func (d *gridChargeDriver) GridChargeCurrentLimit(t driver.Telemetry) (float64, bool) {
	if d.spec().CurrentLimit == "" {
		return 0, false
	}
	return optionalNumeric(t, d.spec().CurrentLimit)
}

func (d *gridChargeDriver) GridChargeVoltageGoal(t driver.Telemetry) (driver.VoltageGoal, bool) {
	v := d.spec().VoltageTarget
	if v == nil {
		return driver.VoltageGoal{}, false
	}
	mode, ok := t.Value(v.When.Point)
	if !ok || !v.When.holds(uint16(mode.Raw)) {
		return driver.VoltageGoal{}, false
	}
	volts, ok := optionalNumeric(t, v.Reach)
	if !ok || volts <= 0 {
		return driver.VoltageGoal{}, false
	}
	return driver.VoltageGoal{
		Volts:  volts,
		Margin: v.Margin,
		Hold:   time.Duration(v.HoldMinutes * float64(time.Minute)),
	}, true
}

func (d *gridChargeDriver) CheckGridAvailable(t driver.Telemetry) error {
	check := d.spec().GridCheck
	if r := check.Voltage; r != nil {
		for _, id := range r.ids() {
			voltage, err := requiredNumeric(t, id)
			if err != nil {
				return err
			}
			if voltage < r.Min || voltage > r.Max {
				return fmt.Errorf("grid is unavailable: %s is %.1f V", id, voltage)
			}
		}
	}
	if r := check.Frequency; r != nil {
		for _, id := range r.ids() {
			frequency, err := requiredNumeric(t, id)
			if err != nil {
				return err
			}
			if frequency < r.Min || frequency > r.Max {
				return fmt.Errorf("grid is unavailable: frequency is %.2f Hz", frequency)
			}
		}
	}
	return nil
}

func (d *gridChargeDriver) ActiveFault(t driver.Telemetry) (string, bool) {
	for _, id := range d.spec().Faults {
		if value, ok := t.Value(id); ok && value.Raw != 0 {
			return fmt.Sprintf("%s_%d", id, value.Raw), true
		}
	}
	return "", false
}

func (d *gridChargeDriver) CaptureGridCharge(io driver.DeviceIO, t driver.Telemetry) (driver.GridChargeState, error) {
	g := d.spec()
	target, err := requiredNumeric(t, g.TargetSOC)
	if err != nil {
		return nil, err
	}
	current, err := requiredNumeric(t, g.Current)
	if err != nil {
		return nil, err
	}
	state := driver.GridChargeState{
		stateTargetSOC: int(target),
		stateCurrentA:  current,
	}
	if s := g.Schedule; s != nil {
		schedule, err := io.ReadHoldingWords(uint16(s.Address), s.Words)
		if err != nil {
			return nil, fmt.Errorf("read the grid charge schedule: %w", err)
		}
		state[stateSchedule] = schedule
	}
	if len(g.Settings) > 0 {
		settings := map[string]any{}
		for _, s := range g.Settings {
			value, ok := t.Value(s.Point)
			if !ok {
				return nil, fmt.Errorf("telemetry %s is not available", s.Point)
			}
			settings[s.Point] = int(value.Raw)
		}
		state[stateSettings] = settings
	}
	return state, nil
}

func (d *gridChargeDriver) ApplyGridCharge(io driver.DeviceIO, target driver.GridChargeTarget) error {
	g := d.spec()
	allowed, err := d.targetSOCAllowed(io)
	if err != nil {
		return err
	}
	if allowed {
		if err := io.WriteRegister(g.TargetSOC, target.TargetSOC); err != nil {
			return fmt.Errorf("write %s: %w", g.TargetSOC, err)
		}
	}
	if err := io.WriteRegister(g.Current, target.MaxCurrentA); err != nil {
		return fmt.Errorf("write %s: %w", g.Current, err)
	}
	for _, s := range g.Settings {
		raw, err := d.readRaw(io, s.Point)
		if err != nil {
			return err
		}
		if slices.Contains(s.When, int64(raw)) {
			if err := io.WriteRegister(s.Point, s.Value); err != nil {
				return fmt.Errorf("write %s: %w", s.Point, err)
			}
			pause(io, s.PauseMS)
		}
	}
	if s := g.Schedule; s != nil {
		if err := writeSchedule(io, s, s.Values); err != nil {
			return fmt.Errorf("enable the grid charge schedule: %w", err)
		}
	}
	return nil
}

// RestoreGridCharge restores the schedule first, then the current and the
// target SOC, attempting every step. A missing value is reported instead of
// written as zero.
func (d *gridChargeDriver) RestoreGridCharge(io driver.DeviceIO, previous driver.GridChargeState) error {
	g := d.spec()
	var failures []string

	// A session the profile once started with a schedule, as srne/asp did
	// before v0.7.0, still holds it. A failure would have the session
	// restored again and again, so this is only logged.
	if g.Schedule == nil {
		if schedule, ok := previous[stateSchedule]; ok {
			log.Printf("storm charge: the session captured the timed charge schedule %v, which profile %s no longer writes; check the inverter's timed charging by hand", schedule, d.Profile())
		}
	}
	if s := g.Schedule; s != nil {
		schedule, err := stateWords(previous, stateSchedule)
		switch {
		case err != nil:
			failures = append(failures, fmt.Sprintf("grid charge schedule: %v", err))
		case len(schedule) == int(s.Words):
			if err := writeSchedule(io, s, schedule); err != nil {
				failures = append(failures, fmt.Sprintf("grid charge schedule: %v", err))
			}
		}
	}

	// A setting is written back only when the session changed it.
	if len(g.Settings) > 0 {
		settings, err := stateSettingValues(previous)
		if err != nil {
			failures = append(failures, err.Error())
		}
		wrote := false
		for _, s := range slices.Backward(g.Settings) {
			want, ok := settings[s.Point]
			if !ok {
				continue
			}
			raw, err := d.readRaw(io, s.Point)
			if err == nil && int64(raw) != want {
				if wrote {
					pause(io, s.PauseMS)
				}
				err = io.WriteRegister(s.Point, want)
				wrote = err == nil || wrote
			}
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", s.Point, err))
			}
		}
	}

	current, err := stateFloat(previous, stateCurrentA)
	if err == nil {
		err = io.WriteRegister(g.Current, current)
	}
	if err != nil {
		failures = append(failures, fmt.Sprintf("%s: %v", g.Current, err))
	}

	// The target SOC was not written when the device does not take it, and
	// a write now would go unanswered.
	allowed, err := d.targetSOCAllowed(io)
	if err == nil && allowed {
		var target int
		target, err = stateInt(previous, stateTargetSOC)
		if err == nil {
			err = io.WriteRegister(g.TargetSOC, target)
		}
	}
	if err != nil {
		failures = append(failures, fmt.Sprintf("%s: %v", g.TargetSOC, err))
	}

	if len(failures) > 0 {
		return errors.New(strings.Join(failures, "; "))
	}
	return nil
}

// writeSchedule writes the schedule a word at a time, the enabling last word
// first when it is 0 and last otherwise.
func writeSchedule(io driver.WordIO, s *Schedule, values []uint16) error {
	if len(values) != int(s.Words) {
		return fmt.Errorf("the schedule needs %d words", s.Words)
	}
	last := len(values) - 1
	enable := uint16(s.Address) + uint16(last)
	if values[last] == 0 {
		if err := io.WriteHoldingWords(enable, values[last:]); err != nil {
			return fmt.Errorf("write the enable word 0x%04X: %w", enable, err)
		}
	}
	for offset := range last {
		address := uint16(s.Address) + uint16(offset)
		if err := io.WriteHoldingWords(address, values[offset:offset+1]); err != nil {
			return fmt.Errorf("write schedule register 0x%04X: %w", address, err)
		}
	}
	if values[last] != 0 {
		if err := io.WriteHoldingWords(enable, values[last:]); err != nil {
			return fmt.Errorf("write the enable word 0x%04X: %w", enable, err)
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
// and after the YAML round trip of the recovery file.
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

// stateSettingValues reads the captured settings, as captured or after the
// YAML round trip.
func stateSettingValues(state driver.GridChargeState) (map[string]int64, error) {
	values := map[string]int64{}
	var entries map[string]any
	switch typed := state[stateSettings].(type) {
	case nil:
		return values, nil
	case map[string]any:
		entries = typed
	case driver.GridChargeState:
		entries = typed
	default:
		return values, fmt.Errorf("previous value %s has unexpected type %T", stateSettings, typed)
	}
	for id, item := range entries {
		value, err := stateInt(driver.GridChargeState{id: item}, id)
		if err != nil {
			return values, err
		}
		values[id] = int64(value)
	}
	return values, nil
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
