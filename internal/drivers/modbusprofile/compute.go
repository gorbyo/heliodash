// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/inverterclock"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// defaultMaxClockSyncOffset matches the limit HelioDash applies to devices
// whose profile sets none.
const defaultMaxClockSyncOffset = 15 * time.Minute

// Clock names the datetime point a device's clock is read and set through.
type Clock struct {
	Point string `yaml:"point"`
	// DriftPoint is a synthetic point that gets how many seconds the clock
	// runs ahead of HelioDash's, negative when it lags.
	DriftPoint string `yaml:"drift_point,omitempty"`
	// MaxSyncOffset is the largest difference a sync corrects, such as 15m.
	MaxSyncOffset string `yaml:"max_sync_offset,omitempty"`
}

// clockSpec is a clock checked against the catalog.
type clockSpec struct {
	point, drift  registers.Register
	hasDrift      bool
	maxSyncOffset time.Duration
}

func checkClock(clock *Clock, catalog []registers.Register) (*clockSpec, error) {
	if clock == nil {
		return nil, nil
	}
	point, ok := registers.FindByID(catalog, clock.Point)
	if !ok {
		return nil, fmt.Errorf("clock: the profile has no point %q", clock.Point)
	}
	if point.Type != registers.TypeDateTime || point.Synthetic || point.ReadTable() != registers.TableHolding {
		return nil, fmt.Errorf("clock: %s must be a datetime point in holding registers", clock.Point)
	}
	spec := &clockSpec{point: point, maxSyncOffset: defaultMaxClockSyncOffset}
	if clock.DriftPoint != "" {
		drift, ok := registers.FindByID(catalog, clock.DriftPoint)
		if !ok {
			return nil, fmt.Errorf("clock: the profile has no point %q", clock.DriftPoint)
		}
		if !drift.Synthetic || drift.Canonical != "" {
			return nil, fmt.Errorf("clock: %s must be a synthetic point without a canonical metric", clock.DriftPoint)
		}
		spec.drift, spec.hasDrift = drift, true
	}
	if clock.MaxSyncOffset != "" {
		offset, err := time.ParseDuration(clock.MaxSyncOffset)
		if err != nil || offset < time.Minute || offset > 24*time.Hour {
			return nil, fmt.Errorf("clock: max_sync_offset %q must be a duration from 1m to 24h, such as 15m", clock.MaxSyncOffset)
		}
		spec.maxSyncOffset = offset
	}
	return spec, nil
}

// Compute says how a synthetic point gets its value. Exactly one of Sum,
// Product and OnChange is set.
type Compute struct {
	// Sum adds the values of points.
	Sum []string `yaml:"sum,omitempty"`
	// Product multiplies factors: point values or lookups.
	Product []Factor `yaml:"product,omitempty"`
	// Scale multiplies a sum or product; default 1.
	Scale float64 `yaml:"scale,omitempty"`
	// OnChange records something when a point changes to a value.
	OnChange *OnChange `yaml:"on_change,omitempty"`
}

// Factor is a point ID or a lookup.
type Factor struct {
	Point  string
	Lookup *Lookup
}

// Lookup maps the raw value of a point to a number.
type Lookup struct {
	Point  string            `yaml:"point"`
	Values map[int64]float64 `yaml:"values"`
}

// OnChange records, when Point changes to the rendered value To, the time
// (Record: time) or the value of another point (Record: its ID).
type OnChange struct {
	Point  string `yaml:"point"`
	To     string `yaml:"to"`
	Record string `yaml:"record"`
}

func (f *Factor) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		f.Point = strings.TrimSpace(node.Value)
		return nil
	case yaml.MappingNode:
		var wrapper struct {
			Lookup *Lookup `yaml:"lookup"`
		}
		if len(node.Content) != 2 || node.Content[0].Value != "lookup" {
			return fmt.Errorf("line %d: a factor is a point ID or {lookup: {point, values}}", node.Line)
		}
		if err := node.Decode(&wrapper); err != nil {
			return err
		}
		if wrapper.Lookup == nil {
			return fmt.Errorf("line %d: lookup needs point and values", node.Line)
		}
		f.Lookup = wrapper.Lookup
		return nil
	default:
		return fmt.Errorf("line %d: a factor is a point ID or {lookup: {point, values}}", node.Line)
	}
}

func (f Factor) MarshalYAML() (any, error) {
	if f.Lookup != nil {
		return map[string]*Lookup{"lookup": f.Lookup}, nil
	}
	return f.Point, nil
}

// computeSpec is a compute checked against the catalog.
type computeSpec struct {
	Compute
	output registers.Register
}

func checkComputes(computes map[string]Compute, catalog []registers.Register) ([]computeSpec, error) {
	specs := make([]computeSpec, 0, len(computes))
	// In catalog order, so that errors and derived values are stable.
	for _, output := range catalog {
		compute, ok := computes[output.ID]
		if !ok {
			continue
		}
		wrapped := func(err error) error { return fmt.Errorf("point %s: compute: %w", output.ID, err) }
		forms := 0
		for _, set := range []bool{len(compute.Sum) > 0, len(compute.Product) > 0, compute.OnChange != nil} {
			if set {
				forms++
			}
		}
		if forms != 1 {
			return nil, wrapped(errors.New("set exactly one of sum, product and on_change"))
		}
		if compute.OnChange != nil && compute.Scale != 0 {
			return nil, wrapped(errors.New("scale applies to sum and product only"))
		}
		for _, id := range compute.Sum {
			if _, err := numericInput(catalog, id); err != nil {
				return nil, wrapped(err)
			}
		}
		for _, factor := range compute.Product {
			if factor.Lookup == nil {
				if _, err := numericInput(catalog, factor.Point); err != nil {
					return nil, wrapped(err)
				}
				continue
			}
			if _, err := polledInput(catalog, factor.Lookup.Point); err != nil {
				return nil, wrapped(err)
			}
			if len(factor.Lookup.Values) == 0 {
				return nil, wrapped(fmt.Errorf("lookup of %s has no values", factor.Lookup.Point))
			}
		}
		if change := compute.OnChange; change != nil {
			trigger, err := polledInput(catalog, change.Point)
			if err != nil {
				return nil, wrapped(err)
			}
			if strings.TrimSpace(change.To) == "" {
				return nil, wrapped(errors.New("on_change needs to"))
			}
			if len(trigger.Enum) > 0 && !enumHas(trigger.Enum, change.To) {
				return nil, wrapped(fmt.Errorf("%s has no value %q", change.Point, change.To))
			}
			if change.Record != "time" {
				if _, err := numericInput(catalog, change.Record); err != nil {
					return nil, wrapped(fmt.Errorf("record must be time or a point: %w", err))
				}
			}
		}
		specs = append(specs, computeSpec{Compute: compute, output: output})
	}
	return specs, nil
}

func enumHas(enum map[int64]string, label string) bool {
	for _, value := range enum {
		if value == label {
			return true
		}
	}
	return false
}

// polledInput finds a point whose value is read from the device.
func polledInput(catalog []registers.Register, id string) (registers.Register, error) {
	reg, ok := registers.FindByID(catalog, id)
	if !ok {
		return registers.Register{}, fmt.Errorf("the profile has no point %q", id)
	}
	if reg.Synthetic || reg.WriteOnly {
		return registers.Register{}, fmt.Errorf("%s is not read from the device", id)
	}
	return reg, nil
}

// numericInput finds a polled point with a numeric value.
func numericInput(catalog []registers.Register, id string) (registers.Register, error) {
	reg, err := polledInput(catalog, id)
	if err != nil {
		return reg, err
	}
	switch {
	case len(reg.Enum) > 0, reg.Type == registers.TypeString, reg.Type == registers.TypeBitfield,
		reg.Type == registers.TypePackedTime, reg.Type == registers.TypeDateTime:
		return registers.Register{}, fmt.Errorf("%s does not hold a number", id)
	}
	return reg, nil
}

// deriver computes the profile's compute points and clock drift.
type deriver struct {
	computes []computeSpec
	clock    *clockSpec
	// last holds, per on_change point, the trigger's last rendered value;
	// events the values recorded.
	last   map[string]string
	events map[string]registers.DecodedValue
}

var _ metrics.Deriver = (*deriver)(nil)

func newDeriver(p *Profile) *deriver {
	return &deriver{
		computes: p.computes,
		clock:    p.clock,
		last:     map[string]string{},
		events:   map[string]registers.DecodedValue{},
	}
}

func (d *deriver) Observe(current metrics.Values) {
	for _, spec := range d.computes {
		change := spec.OnChange
		if change == nil {
			continue
		}
		trigger := current[change.Point]
		state := trigger.Rendered
		previous := d.last[spec.output.ID]
		if state != "" {
			d.last[spec.output.ID] = state
		}
		if previous == "" || state == "" || state == previous || state != change.To {
			continue
		}
		if change.Record == "time" {
			rendered := trigger.UpdatedAt.Format(time.RFC3339)
			d.events[spec.output.ID] = spec.output.Synthesize(rendered, rendered, trigger.UpdatedAt)
			continue
		}
		recorded, ok := current[change.Record]
		number, isNumber := recorded.Float()
		if !ok || !isNumber {
			continue
		}
		updatedAt := trigger.UpdatedAt
		if recorded.UpdatedAt.After(updatedAt) {
			updatedAt = recorded.UpdatedAt
		}
		d.events[spec.output.ID] = spec.output.SynthesizeNumber(number, updatedAt)
	}
}

func (d *deriver) Derive(current metrics.Values) []registers.DecodedValue {
	derived := make([]registers.DecodedValue, 0, len(d.computes)+1)
	for _, spec := range d.computes {
		switch {
		case spec.OnChange != nil:
			if event, ok := d.events[spec.output.ID]; ok {
				derived = append(derived, event)
			}
		case len(spec.Sum) > 0:
			if value, ok := spec.sum(current); ok {
				derived = append(derived, value)
			}
		default:
			if value, ok := spec.product(current); ok {
				derived = append(derived, value)
			}
		}
	}
	if drift, ok := d.clockDrift(current); ok {
		derived = append(derived, drift)
	}
	return derived
}

func (c computeSpec) scale() float64 {
	if c.Scale == 0 {
		return 1
	}
	return c.Scale
}

// sum reports a value only when every input is known, with the newest
// input's time.
func (c computeSpec) sum(current metrics.Values) (registers.DecodedValue, bool) {
	var total float64
	var updatedAt time.Time
	for _, id := range c.Sum {
		value, ok := current[id]
		number, isNumber := value.Float()
		if !ok || !isNumber {
			return registers.DecodedValue{}, false
		}
		total += number
		if value.UpdatedAt.After(updatedAt) {
			updatedAt = value.UpdatedAt
		}
	}
	return c.output.SynthesizeNumber(total*c.scale(), updatedAt), true
}

// product reports a value only when every factor is known, with the newest
// input's time; a lookup of a value it does not list gives no result.
func (c computeSpec) product(current metrics.Values) (registers.DecodedValue, bool) {
	total := 1.0
	var updatedAt time.Time
	for _, factor := range c.Product {
		id := factor.Point
		if factor.Lookup != nil {
			id = factor.Lookup.Point
		}
		value, ok := current[id]
		if !ok {
			return registers.DecodedValue{}, false
		}
		var number float64
		if factor.Lookup != nil {
			number, ok = factor.Lookup.Values[value.Raw]
		} else {
			number, ok = value.Float()
		}
		if !ok || math.IsNaN(number) {
			return registers.DecodedValue{}, false
		}
		total *= number
		if value.UpdatedAt.After(updatedAt) {
			updatedAt = value.UpdatedAt
		}
	}
	return c.output.SynthesizeNumber(total*c.scale(), updatedAt), true
}

// clockDrift compares the clock with the moment it was read. The device
// keeps local time without a zone, so it is read in HelioDash's.
func (d *deriver) clockDrift(current metrics.Values) (registers.DecodedValue, bool) {
	if d.clock == nil || !d.clock.hasDrift {
		return registers.DecodedValue{}, false
	}
	clock, ok := current[d.clock.point.ID]
	if !ok || clock.UpdatedAt.IsZero() {
		return registers.DecodedValue{}, false
	}
	at, err := time.ParseInLocation("2006-01-02 15:04:05", clock.Rendered, time.Local)
	if err != nil {
		return registers.DecodedValue{}, false
	}
	drift := math.Round(at.Sub(clock.UpdatedAt).Seconds())
	return d.clock.drift.SynthesizeNumber(drift, clock.UpdatedAt), true
}

// NewTelemetryDeriver returns a deriver for the profile's compute points and
// clock drift, with its own state.
func (d *Driver) NewTelemetryDeriver() metrics.Deriver {
	return newDeriver(d.profile)
}

// ReadClock reads the device clock through the profile's clock point.
func (d *Driver) ReadClock(io driver.WordIO) (inverterclock.DateTime, error) {
	clock := d.profile.clock
	if clock == nil {
		return inverterclock.DateTime{}, fmt.Errorf("profile %s has no clock", d.name)
	}
	words, err := io.ReadHoldingWords(clock.point.Address, clock.point.Count)
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	return inverterclock.Decode(words)
}

// SetClock writes the device clock and returns the value read back.
func (d *Driver) SetClock(io driver.WordIO, value inverterclock.DateTime) (inverterclock.DateTime, error) {
	clock := d.profile.clock
	if clock == nil {
		return inverterclock.DateTime{}, fmt.Errorf("profile %s has no clock", d.name)
	}
	words, err := inverterclock.Encode(value)
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	started := time.Now()
	err = io.WriteHoldingWords(clock.point.Address, words)
	var readback *driver.ReadbackError
	if errors.As(err, &readback) {
		// The clock may show the old time a moment longer, or the next second
		// already.
		if set, ok := d.awaitClock(io, value, started); ok {
			return set, nil
		}
	}
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	return d.ReadClock(io)
}

const (
	// clockSettleReads is how often a clock just set is read again until it
	// shows the new time, and clockSettleWait the pause before each read.
	clockSettleReads = 3
	clockSettleWait  = time.Second
)

// awaitClock reads the clock until it shows the time it was set to since
// started, plus what has passed.
func (d *Driver) awaitClock(io driver.WordIO, set inverterclock.DateTime, started time.Time) (inverterclock.DateTime, bool) {
	for range clockSettleReads {
		time.Sleep(clockSettleWait)
		got, err := d.ReadClock(io)
		if err != nil || !got.Valid {
			continue
		}
		ahead := clockTime(got).Sub(clockTime(set))
		if ahead >= -time.Second && ahead <= time.Since(started)+time.Second {
			return got, true
		}
	}
	return inverterclock.DateTime{}, false
}

// clockTime is a clock's reading as a time, to compare two readings.
func clockTime(c inverterclock.DateTime) time.Time {
	return time.Date(c.Year, time.Month(c.Month), c.Day, c.Hour, c.Minute, c.Second, 0, time.UTC)
}

// MaxClockSyncOffset is the profile's clock max_sync_offset.
func (d *Driver) MaxClockSyncOffset() time.Duration {
	if d.profile.clock == nil {
		return 0
	}
	return d.profile.clock.maxSyncOffset
}

// ClockDriftPoint is the profile's clock drift_point.
func (d *Driver) ClockDriftPoint() string {
	if d.profile.clock == nil || !d.profile.clock.hasDrift {
		return ""
	}
	return d.profile.clock.drift.ID
}
