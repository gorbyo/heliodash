// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// SchemaVersion is the profile file format this package writes. It also
// reads schema 1, which is schema 2 without the keys that schema 2 adds:
// extends, abstract, remove and max_read_words.
const SchemaVersion = 2

// File is the YAML form of a Modbus profile.
type File struct {
	Schema       int    `yaml:"schema"`
	Manufacturer string `yaml:"manufacturer,omitempty"`
	Model        string `yaml:"model,omitempty"`
	Description  string `yaml:"description,omitempty"`
	// Kind is the device's role: inverter, battery, meter or other. It
	// decides, for example, which devices supply the battery in the system
	// view's custom battery mode.
	Kind string `yaml:"kind,omitempty"`
	// Extends names the profile whose points and settings this one starts
	// from: vendor/model, or a model of the same vendor.
	Extends string `yaml:"extends,omitempty"`
	// Abstract profiles are only bases for others: they are not listed and
	// cannot be selected for a device.
	Abstract bool `yaml:"abstract,omitempty"`
	// ReadOnly takes every way to write out of the profile, the base's too:
	// for a model nobody has tried yet.
	ReadOnly bool `yaml:"read_only,omitempty"`
	// Remove drops points of the base by ID.
	Remove []string `yaml:"remove,omitempty"`
	// Defaults apply to every point of this file that does not set the
	// field itself; they are not inherited.
	Defaults Defaults `yaml:"defaults,omitempty"`
	// Protocol is what the device speaks: modbus, the default, jbd, pace
	// or pi30.
	Protocol string `yaml:"protocol,omitempty"`
	// MaxReadWords is the most registers one read may span, for devices
	// that answer fewer than the Modbus limit of 125.
	MaxReadWords *uint16 `yaml:"max_read_words,omitempty"`
	// MaxReadGap lets one read span up to this many unused registers
	// between points. Leave it 0 unless the device answers reads of
	// unused addresses.
	MaxReadGap *uint16 `yaml:"max_read_gap,omitempty"`
	// RequestPauseMS is the least time between requests, in milliseconds,
	// for devices whose document asks for one.
	RequestPauseMS *int `yaml:"request_pause_ms,omitempty"`
	// CriticalFast lists the fast points read on every fast poll cycle.
	// When it is empty, every fast point is critical.
	CriticalFast []string `yaml:"critical_fast,omitempty"`
	// WritePrepare lists writes sent before every write, such as an unlock.
	WritePrepare []PrepareStep `yaml:"write_prepare,omitempty"`
	// WriteRules order pairs of points; a write that breaks one is refused.
	WriteRules []Rule `yaml:"write_rules,omitempty"`
	// WriteConditions refuse writes to some points unless another point
	// has a value, such as a mode the device needs for them.
	WriteConditions []WriteCondition `yaml:"write_conditions,omitempty"`
	// Clock names the point the device clock is read and set through.
	Clock *Clock `yaml:"clock,omitempty"`
	// GridCharge describes managed grid charging (storm charge).
	GridCharge *GridCharge `yaml:"grid_charge,omitempty"`
	// BatteryFull names the point that tells when the device has finished
	// charging the battery, for the ampere-hour counter.
	BatteryFull *BatteryFull `yaml:"battery_full,omitempty"`
	// GroupMembers says how the batteries of a group are read one by one.
	GroupMembers *GroupMembers `yaml:"group_members,omitempty"`
	// SingleBattery tells that the device never speaks for a group, so no
	// battery can be a part of it. Those that extend the profile have it too.
	SingleBattery bool `yaml:"single_battery,omitempty"`
	// Faults names the points that tell of a fault, for the events.
	Faults []FaultPoint `yaml:"faults,omitempty"`
	Points []Point      `yaml:"points,omitempty"`
}

// Defaults holds per-file defaults for points.
type Defaults struct {
	Table     string `yaml:"table,omitempty"`
	WordOrder string `yaml:"word_order,omitempty"`
	Group     string `yaml:"group,omitempty"`
}

// IsZero lets omitempty drop empty defaults when a profile is written.
func (d Defaults) IsZero() bool { return d == Defaults{} }

// Point is the YAML form of one data point.
type Point struct {
	ID        string `yaml:"id"`
	Name      string `yaml:"name,omitempty"`
	Canonical string `yaml:"canonical,omitempty"`

	Address   Address `yaml:"address,omitempty"`
	Table     string  `yaml:"table,omitempty"`
	Type      string  `yaml:"type,omitempty"`
	Count     uint16  `yaml:"count,omitempty"`
	WordOrder string  `yaml:"word_order,omitempty"`
	Scale     float64 `yaml:"scale,omitempty"`
	// Offset is added after scaling: value = raw*scale + offset.
	Offset    float64 `yaml:"offset,omitempty"`
	Precision int     `yaml:"precision,omitempty"`

	Unit           string `yaml:"unit,omitempty"`
	DeviceClass    string `yaml:"device_class,omitempty"`
	StateClass     string `yaml:"state_class,omitempty"`
	Icon           string `yaml:"icon,omitempty"`
	Component      string `yaml:"component,omitempty"`
	Entity         string `yaml:"entity,omitempty"`
	EntityCategory string `yaml:"entity_category,omitempty"`
	Section        string `yaml:"section,omitempty"`
	Group          string `yaml:"group,omitempty"`

	Synthetic bool `yaml:"synthetic,omitempty"`
	// Compute says how a synthetic point gets its value.
	Compute *Compute `yaml:"compute,omitempty"`
	// PanelOnly: written only from the web panel, never through MQTT.
	PanelOnly bool `yaml:"panel_only,omitempty"`
	RawOnly   bool `yaml:"raw_only,omitempty"`

	Enum map[int64]string `yaml:"enum,omitempty"`
	Bits map[int]string   `yaml:"bits,omitempty"`

	Writable    bool    `yaml:"writable,omitempty"`
	WriteOnly   bool    `yaml:"write_only,omitempty"`
	Min         float64 `yaml:"min,omitempty"`
	Max         float64 `yaml:"max,omitempty"`
	Step        float64 `yaml:"step,omitempty"`
	InputStep   float64 `yaml:"input_step,omitempty"`
	ButtonClass string  `yaml:"button_class,omitempty"`
	// AlsoChanges lists the points the device changes with this one.
	AlsoChanges []string `yaml:"also_changes,omitempty"`
	// Optional: a device that refuses the point does not have it.
	Optional bool `yaml:"optional,omitempty"`
}

// Address is a 16-bit register address. It is written in hexadecimal and
// read from any YAML integer notation.
type Address uint16

func (a *Address) UnmarshalYAML(node *yaml.Node) error {
	var value int64
	if err := node.Decode(&value); err != nil {
		return fmt.Errorf("line %d: address must be an integer such as 0x0100", node.Line)
	}
	if value < 0 || value > 0xFFFF {
		return fmt.Errorf("line %d: address %d is outside 0x0000-0xFFFF", node.Line, value)
	}
	*a = Address(value)
	return nil
}

func (a Address) MarshalYAML() (any, error) {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprintf("0x%04X", uint16(a))}, nil
}

func (a Address) IsZero() bool { return a == 0 }

// maxRequestPauseMS keeps a typo from stopping the bus, which all its devices
// share.
const maxRequestPauseMS = 5000

const (
	defaultComponent = "sensor"
	defaultType      = registers.TypeUint16
	defaultGroup     = registers.GroupSlow
)

// Profile is a parsed and validated profile, with its bases applied.
type Profile struct {
	Manufacturer string
	Model        string
	Description  string
	Kind         driver.Kind
	// Abstract profiles are only bases for others.
	Abstract     bool
	Protocol     driver.Protocol
	Catalog      []registers.Register
	CriticalFast []string
	// MaxReadWords is 0 when the device takes reads up to the Modbus limit.
	MaxReadWords uint16
	MaxReadGap   uint16
	RequestPause time.Duration
	WritePrepare []PrepareStep
	WriteRules   []Rule
	// WriteConditions are checked before WriteRules.
	WriteConditions []WriteCondition
	Clock           *Clock
	GridCharge      *GridCharge
	BatteryFull     *BatteryFull
	GroupMembers    *GroupMembers
	SingleBattery   bool
	Faults          []FaultPoint
	// Computes holds the compute of each synthetic point that has one.
	Computes   map[string]Compute
	writeRules []writeRule
	computes   []computeSpec
	clock      *clockSpec
}

// Parse reads and validates a profile. Unknown fields are errors, so that
// a mistyped key is not silently ignored. A base the profile extends must
// be named in full, vendor/model, and is looked up as Open looks up
// profiles.
func Parse(data []byte) (*Profile, error) {
	return parse(data, "", readProfile)
}

func parse(data []byte, vendor string, load loader) (*Profile, error) {
	file, err := decodeFile(data)
	if err != nil {
		return nil, err
	}
	merged, err := resolve(file, vendor, load, nil)
	if err != nil {
		return nil, err
	}
	return merged.build()
}

var unknownField = regexp.MustCompile(`field (\S+) not found in type \S+`)

// plainError says what is wrong in a profile without the names of Go types.
func plainError(err error) error {
	var typeError *yaml.TypeError
	if !errors.As(err, &typeError) {
		return err
	}
	return errors.New(unknownField.ReplaceAllString(strings.Join(typeError.Errors, "; "), `unknown field "$1"`))
}

func decodeFile(data []byte) (File, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	var file File
	if err := decoder.Decode(&file); err != nil {
		if errors.Is(err, io.EOF) {
			return File{}, errors.New("profile is empty")
		}
		return File{}, plainError(err)
	}
	switch file.Schema {
	case 1:
		computes := false
		for _, point := range file.Points {
			computes = computes || point.Compute != nil
		}
		if file.Extends != "" || file.Abstract || file.ReadOnly || len(file.Remove) > 0 || file.Protocol != "" || file.MaxReadWords != nil ||
			file.WritePrepare != nil || file.WriteRules != nil || file.WriteConditions != nil || file.Clock != nil || file.GridCharge != nil || file.BatteryFull != nil || file.GroupMembers != nil || file.SingleBattery || file.Faults != nil || computes {
			return File{}, errors.New("extends, abstract, read_only, remove, protocol, max_read_words, write_prepare, write_rules, write_conditions, clock, grid_charge, battery_full, single_battery, faults and compute need schema: 2")
		}
	case SchemaVersion:
	default:
		return File{}, fmt.Errorf("schema must be 1 or %d, got %d", SchemaVersion, file.Schema)
	}
	for index, step := range file.WritePrepare {
		if err := step.validate(); err != nil {
			return File{}, fmt.Errorf("write_prepare %d: %w", index+1, err)
		}
	}
	return file, nil
}

// merged is a profile file with its bases applied, before the checks that
// only the whole profile can pass.
type merged struct {
	manufacturer, model, description, kind string
	protocol                               string
	abstract                               bool
	catalog                                []registers.Register
	criticalFast                           []string
	requestPauseMS                         *int
	maxReadWords, maxReadGap               *uint16
	writePrepare                           []PrepareStep
	writeRules                             []Rule
	writeConditions                        []WriteCondition
	clock                                  *Clock
	gridCharge                             *GridCharge
	batteryFull                            *BatteryFull
	groupMembers                           *GroupMembers
	singleBattery                          bool
	faults                                 []FaultPoint
	computes                               map[string]Compute
}

// points builds the registers of the file's own points and the computes of
// those that have one.
func (f File) points() ([]registers.Register, map[string]Compute, error) {
	catalog := make([]registers.Register, 0, len(f.Points))
	computes := map[string]Compute{}
	seen := make(map[string]struct{}, len(f.Points))
	for index, point := range f.Points {
		reg, err := point.register(f.Defaults)
		if err != nil {
			return nil, nil, fmt.Errorf("point %d (%s): %w", index+1, point.ID, err)
		}
		if _, dup := seen[reg.ID]; dup {
			return nil, nil, fmt.Errorf("point id %q is used twice", reg.ID)
		}
		seen[reg.ID] = struct{}{}
		catalog = append(catalog, reg)
		if point.Compute != nil {
			computes[reg.ID] = *point.Compute
		}
	}
	return catalog, computes, nil
}

func (m merged) build() (*Profile, error) {
	if strings.TrimSpace(m.manufacturer) == "" || strings.TrimSpace(m.model) == "" {
		return nil, errors.New("manufacturer and model are required")
	}
	if len(m.catalog) == 0 {
		return nil, errors.New("profile has no points")
	}
	kind := driver.Kind(strings.TrimSpace(m.kind))
	if kind == "" {
		kind = driver.KindOther
	}
	if !slices.Contains(driver.Kinds(), kind) {
		return nil, fmt.Errorf("kind %q must be one of %v", m.kind, driver.Kinds())
	}
	if err := m.checkBatteryReadOnly(kind); err != nil {
		return nil, err
	}
	protocol, err := m.checkProtocol()
	if err != nil {
		return nil, err
	}
	words := uint16(registers.MaxReadWords)
	var maxReadWords uint16
	if m.maxReadWords != nil {
		maxReadWords = *m.maxReadWords
		if maxReadWords == 0 || maxReadWords > registers.MaxReadWords {
			return nil, fmt.Errorf("max_read_words must be from 1 to %d", registers.MaxReadWords)
		}
		words = maxReadWords
	}
	var maxReadGap uint16
	if m.maxReadGap != nil {
		maxReadGap = *m.maxReadGap
	}
	if maxReadGap >= words {
		return nil, fmt.Errorf("max_read_gap must be below %d", words)
	}
	var requestPause time.Duration
	if m.requestPauseMS != nil {
		if *m.requestPauseMS < 0 || *m.requestPauseMS > maxRequestPauseMS {
			return nil, fmt.Errorf("request_pause_ms must be from 0 to %d", maxRequestPauseMS)
		}
		requestPause = time.Duration(*m.requestPauseMS) * time.Millisecond
	}
	for _, reg := range m.catalog {
		if !reg.Synthetic && reg.Count > words {
			return nil, fmt.Errorf("point %s spans %d registers, more than max_read_words %d", reg.ID, reg.Count, words)
		}
	}
	if err := metrics.ValidateCatalog(m.catalog); err != nil {
		return nil, err
	}

	critical, err := criticalFast(m.catalog, m.criticalFast)
	if err != nil {
		return nil, err
	}
	rules, err := checkRules(m.writeRules, m.catalog)
	if err != nil {
		return nil, err
	}
	if err := checkAlsoChanges(m.catalog); err != nil {
		return nil, err
	}
	if err := checkWriteConditions(m.writeConditions, m.catalog); err != nil {
		return nil, err
	}
	clock, err := checkClock(m.clock, m.catalog)
	if err != nil {
		return nil, err
	}
	computes, err := checkComputes(m.computes, m.catalog)
	if err != nil {
		return nil, err
	}
	if err := checkGridCharge(m.gridCharge, m.catalog); err != nil {
		return nil, err
	}
	if m.singleBattery && (kind != driver.KindBattery || m.groupMembers != nil) {
		return nil, errors.New("single_battery is for a battery without group_members")
	}
	if err := checkGroupMembers(m.groupMembers, kind, m.catalog); err != nil {
		return nil, err
	}
	if err := checkBatteryFull(m.batteryFull, m.catalog); err != nil {
		return nil, err
	}
	if err := checkFaults(m.faults, m.catalog); err != nil {
		return nil, err
	}
	// Every synthetic point needs a way to get its value.
	for _, reg := range m.catalog {
		if !reg.Synthetic {
			continue
		}
		_, computed := m.computes[reg.ID]
		isDrift := clock != nil && clock.hasDrift && clock.drift.ID == reg.ID
		if !computed && !isDrift && (reg.Canonical == "" || !metrics.Derivable(reg.Canonical)) {
			return nil, fmt.Errorf("point %s: a synthetic point needs a compute, or a canonical metric HelioDash can derive, not %q", reg.ID, reg.Canonical)
		}
	}

	return &Profile{
		Manufacturer:    strings.TrimSpace(m.manufacturer),
		Model:           strings.TrimSpace(m.model),
		Description:     strings.TrimSpace(m.description),
		Kind:            kind,
		Protocol:        protocol,
		Abstract:        m.abstract,
		Catalog:         m.catalog,
		CriticalFast:    critical,
		MaxReadWords:    maxReadWords,
		MaxReadGap:      maxReadGap,
		RequestPause:    requestPause,
		WritePrepare:    m.writePrepare,
		WriteRules:      m.writeRules,
		WriteConditions: m.writeConditions,
		Clock:           m.clock,
		GridCharge:      m.gridCharge,
		BatteryFull:     m.batteryFull,
		GroupMembers:    m.groupMembers,
		SingleBattery:   m.singleBattery,
		Faults:          m.faults,
		Computes:        m.computes,
		writeRules:      rules,
		computes:        computes,
		clock:           clock,
	}, nil
}

func (p Point) register(defaults Defaults) (registers.Register, error) {
	id := strings.TrimSpace(p.ID)
	if !validID(id) {
		return registers.Register{}, fmt.Errorf("id %q must use only a-z, 0-9 and _", p.ID)
	}

	reg := registers.Register{
		ID:             id,
		Name:           strings.TrimSpace(p.Name),
		Canonical:      strings.TrimSpace(p.Canonical),
		Address:        uint16(p.Address),
		Table:          registers.Table(firstNonEmpty(p.Table, defaults.Table)),
		Count:          p.Count,
		Type:           registers.ValueType(firstNonEmpty(p.Type, string(defaultType))),
		Synthetic:      p.Synthetic,
		RawOnly:        p.RawOnly,
		Scale:          p.Scale,
		Offset:         p.Offset,
		Precision:      p.Precision,
		Unit:           p.Unit,
		DeviceClass:    p.DeviceClass,
		StateClass:     p.StateClass,
		Icon:           p.Icon,
		Component:      firstNonEmpty(p.Component, defaultComponent),
		Group:          registers.PollGroup(firstNonEmpty(p.Group, defaults.Group, string(defaultGroup))),
		Writable:       p.Writable,
		WriteOnly:      p.WriteOnly,
		PanelOnly:      p.PanelOnly,
		Entity:         p.Entity,
		EntityCategory: p.EntityCategory,
		Section:        strings.TrimSpace(p.Section),
		Enum:           p.Enum,
		Bits:           p.Bits,
		WriteMin:       p.Min,
		WriteMax:       p.Max,
		WriteStep:      p.Step,
		InputStep:      p.InputStep,
		ButtonClass:    p.ButtonClass,
		AlsoChanges:    p.AlsoChanges,
		Optional:       p.Optional,
	}
	if reg.Name == "" {
		reg.Name = id
	}
	// The holding table is stored as the empty default, as drivers written
	// in Go do.
	if reg.Table == registers.TableHolding {
		reg.Table = ""
	}
	if reg.Count == 0 {
		reg.Count = reg.Type.WordCount()
	}
	reg.WordOrder = registers.WordOrder(p.WordOrder)
	if reg.WordOrder == "" && reg.Count > 1 {
		reg.WordOrder = registers.WordOrder(defaults.WordOrder)
	}
	if p.Precision < 0 {
		return registers.Register{}, errors.New("precision must not be negative")
	}

	if p.Compute != nil && !reg.Synthetic {
		return registers.Register{}, errors.New("compute needs synthetic: true")
	}
	if p.Optional && (p.Synthetic || p.Writable || p.WriteOnly) {
		return registers.Register{}, errors.New("optional is only for a point that is read from the device and not written")
	}

	if err := reg.Validate(); err != nil {
		return registers.Register{}, err
	}
	return reg, nil
}

func criticalFast(catalog []registers.Register, listed []string) ([]string, error) {
	fast := make(map[string]bool)
	all := make([]string, 0)
	for _, reg := range catalog {
		if reg.Group == registers.GroupFast && !reg.Synthetic && !reg.WriteOnly {
			fast[reg.ID] = true
			all = append(all, reg.ID)
		}
	}
	if len(listed) == 0 {
		return all, nil
	}
	critical := make([]string, 0, len(listed))
	for _, id := range listed {
		if !fast[id] {
			return nil, fmt.Errorf("critical_fast lists %q, which is not a polled fast point", id)
		}
		critical = append(critical, id)
	}
	return critical, nil
}

// Marshal writes a profile file. Synthetic points without a compute that
// HelioDash cannot derive generically are left out, because a profile could
// not give them a value; Marshal reports their IDs.
func Marshal(p Profile) ([]byte, []string, error) {
	file := File{
		Schema:       SchemaVersion,
		Manufacturer: p.Manufacturer,
		Model:        p.Model,
		Description:  p.Description,
		Kind:         string(p.Kind),
		CriticalFast: append([]string(nil), p.CriticalFast...),
	}
	if p.Protocol != driver.ProtocolModbus {
		file.Protocol = string(p.Protocol)
	}
	if p.MaxReadWords > 0 {
		file.MaxReadWords = &p.MaxReadWords
	}
	if p.MaxReadGap > 0 {
		file.MaxReadGap = &p.MaxReadGap
	}
	if p.RequestPause > 0 {
		pause := int(p.RequestPause / time.Millisecond)
		file.RequestPauseMS = &pause
	}

	sorted := append([]registers.Register(nil), p.Catalog...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Synthetic != sorted[j].Synthetic {
			return !sorted[i].Synthetic
		}
		return sorted[i].Address < sorted[j].Address
	})

	file.WritePrepare = p.WritePrepare
	file.WriteRules = p.WriteRules
	file.WriteConditions = p.WriteConditions
	file.Clock = p.Clock
	file.GridCharge = p.GridCharge
	file.BatteryFull = p.BatteryFull
	file.GroupMembers = p.GroupMembers
	file.SingleBattery = p.SingleBattery
	file.Faults = p.Faults
	var skipped []string
	for _, reg := range sorted {
		compute, computed := p.Computes[reg.ID]
		isDrift := p.Clock != nil && p.Clock.DriftPoint == reg.ID
		if reg.Synthetic && !computed && !isDrift && !metrics.Derivable(reg.Canonical) {
			skipped = append(skipped, reg.ID)
			continue
		}
		point := PointFromRegister(reg)
		if computed {
			point.Compute = &compute
		}
		file.Points = append(file.Points, point)
	}

	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(file); err != nil {
		return nil, nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, nil, err
	}
	return buf.Bytes(), skipped, nil
}

// PointFromRegister returns the YAML form of a point, leaving out the
// fields that hold their defaults.
func PointFromRegister(reg registers.Register) Point {
	point := Point{
		ID:             reg.ID,
		Name:           reg.Name,
		Canonical:      reg.Canonical,
		Address:        Address(reg.Address),
		WordOrder:      string(reg.WordOrder),
		Scale:          reg.Scale,
		Offset:         reg.Offset,
		Precision:      reg.Precision,
		Unit:           reg.Unit,
		DeviceClass:    reg.DeviceClass,
		StateClass:     reg.StateClass,
		Icon:           reg.Icon,
		Entity:         reg.Entity,
		EntityCategory: reg.EntityCategory,
		Section:        reg.Section,
		Synthetic:      reg.Synthetic,
		RawOnly:        reg.RawOnly,
		Enum:           reg.Enum,
		Bits:           reg.Bits,
		Writable:       reg.Writable,
		WriteOnly:      reg.WriteOnly,
		PanelOnly:      reg.PanelOnly,
		Min:            reg.WriteMin,
		Max:            reg.WriteMax,
		Step:           reg.WriteStep,
		InputStep:      reg.InputStep,
		ButtonClass:    reg.ButtonClass,
		AlsoChanges:    reg.AlsoChanges,
		Optional:       reg.Optional,
	}
	if reg.Table != "" && reg.Table != registers.TableHolding {
		point.Table = string(reg.Table)
	}
	if reg.Type != defaultType {
		point.Type = string(reg.Type)
	}
	if !reg.Synthetic && reg.Count != reg.Type.WordCount() {
		point.Count = reg.Count
	}
	if reg.Component != defaultComponent {
		point.Component = reg.Component
	}
	if reg.Group != defaultGroup {
		point.Group = string(reg.Group)
	}
	return point
}

func validID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
