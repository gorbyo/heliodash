// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package registers

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/inverterclock"
)

type PollGroup string

const (
	GroupFast PollGroup = "fast"
	GroupSlow PollGroup = "slow"
)

type ValueType string

const (
	TypeUint16 ValueType = "uint16"
	TypeInt16  ValueType = "int16"
	// TypeUint8High and TypeUint8Low are one byte of a register, for
	// devices that keep two values in one.
	TypeUint8High  ValueType = "uint8_high"
	TypeUint8Low   ValueType = "uint8_low"
	TypeUint32     ValueType = "uint32"
	TypeInt32      ValueType = "int32"
	TypeDateTime   ValueType = "datetime"
	TypePackedTime ValueType = "packed_time"
	// TypeFloat32 is an IEEE 754 single-precision number in two registers.
	TypeFloat32 ValueType = "float32"
	// TypeString is ASCII text, two characters per register, high byte
	// first. Trailing NUL bytes and spaces are trimmed.
	TypeString ValueType = "string"
	// TypeBitfield is a set of flags in one or two registers. Bits names
	// the flags; the value lists the names of the bits that are set.
	TypeBitfield ValueType = "bitfield"
)

// Table names the Modbus data table a point lives in, which selects the
// function code used to read it.
type Table string

const (
	// TableHolding is read with function code 3 and is the only writable
	// table. It is the default when a register names no table.
	TableHolding Table = "holding"
	// TableInput is read-only and read with function code 4.
	TableInput Table = "input"
)

// MaxReadWords is the largest number of registers one Modbus read request
// may return.
const MaxReadWords = 125

// NoFlags is the value of a bitfield with no bit set.
const NoFlags = "None"

type WordOrder string

const (
	WordOrderHighLow WordOrder = "high-low"
	WordOrderLowHigh WordOrder = "low-high"
)

type Register struct {
	ID   string
	Name string
	// Canonical names the vendor-neutral metric this point represents, if
	// any. The decoded value must already use the metric's unit and sign
	// convention; see package metrics.
	Canonical string
	Address   uint16
	// Table selects the Modbus table; empty means TableHolding.
	Table     Table
	Count     uint16
	Type      ValueType
	WordOrder WordOrder
	Synthetic bool
	RawOnly   bool
	Scale     float64
	// Offset is added after scaling: value = raw*Scale + Offset, such as
	// -273.1 for a temperature in tenths of a kelvin.
	Offset      float64
	Precision   int
	Unit        string
	DeviceClass string
	StateClass  string
	Icon        string
	Component   string
	Group       PollGroup
	Writable    bool
	WriteOnly   bool
	// PanelOnly keeps a write in the web panel, behind its confirmation:
	// MQTT publishes no control for the point and takes no command for it,
	// for an action too risky for a dashboard button, such as a reset.
	PanelOnly      bool
	Entity         string
	EntityCategory string
	// Section names the part of the device a point belongs to, such as
	// "Battery" or "Source Switching". The web panel groups points by it;
	// it does not change MQTT topics or Home Assistant entities.
	Section string
	Enum    map[int64]string
	// Bits names the flags of a TypeBitfield point by bit index, 0 being
	// the least significant bit.
	Bits      map[int]string
	WriteMin  float64
	WriteMax  float64
	WriteStep float64
	// InputStep, when set, is the coarser step the web panel and Home
	// Assistant offer, such as the inverter menu's; writes are still
	// checked against WriteStep, so finer values stay writable.
	InputStep   float64
	ButtonClass string
	// AlsoChanges lists the points the device changes along with a write to
	// this one: they are read again after it, and the panel warns of them.
	AlsoChanges []string
	// Optional marks a point that only some devices of the profile have: one
	// that refuses it is not at fault, and the point is left out.
	Optional bool
}

type DecodedValue struct {
	ID             string    `json:"id"`
	Canonical      string    `json:"canonical,omitempty"`
	Name           string    `json:"name"`
	Address        uint16    `json:"address"`
	Table          Table     `json:"table,omitempty"`
	Group          PollGroup `json:"group"`
	Component      string    `json:"component"`
	Entity         string    `json:"entity"`
	EntityCategory string    `json:"entityCategory,omitempty"`
	Section        string    `json:"section,omitempty"`
	ValueType      ValueType `json:"valueType,omitempty"`
	Writable       bool      `json:"writable"`
	WriteOnly      bool      `json:"writeOnly,omitempty"`
	Synthetic      bool      `json:"synthetic,omitempty"`
	RawOnly        bool      `json:"rawOnly,omitempty"`
	Unit           string    `json:"unit,omitempty"`
	DeviceClass    string    `json:"deviceClass,omitempty"`
	StateClass     string    `json:"stateClass,omitempty"`
	Icon           string    `json:"icon,omitempty"`
	Raw            int64     `json:"raw"`
	RawWords       []uint16  `json:"rawWords,omitempty"`
	Value          any       `json:"value"`
	Rendered       string    `json:"rendered"`
	WriteMin       float64   `json:"writeMin,omitempty"`
	WriteMax       float64   `json:"writeMax,omitempty"`
	WriteStep      float64   `json:"writeStep,omitempty"`
	InputStep      float64   `json:"inputStep,omitempty"`
	Options        []Option  `json:"options,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt"`

	// ButtonClass is the Home Assistant button class of a write-only
	// action; the panel asks more than a click for a "restart".
	ButtonClass string `json:"buttonClass,omitempty"`
	// AlsoChanges lists the points a write to this one changes too.
	AlsoChanges []string `json:"alsoChanges,omitempty"`
}

type Option struct {
	Raw   int64  `json:"raw"`
	Label string `json:"label"`
}

type ReadRange struct {
	Table     Table
	Start     uint16
	Count     uint16
	Registers []Register
	// Optional is set for a range of optional points; they never share one
	// with others, which a refusal would take along.
	Optional bool
}

// ReadTable returns the table the register is read from.
func (r Register) ReadTable() Table {
	if r.Table == "" {
		return TableHolding
	}
	return r.Table
}

// WordCount returns the number of registers a value of type t occupies, or
// 0 when the type has a variable size (strings) or is unknown.
func (t ValueType) WordCount() uint16 {
	switch t {
	case TypeUint16, TypeInt16, TypeUint8High, TypeUint8Low, TypePackedTime, TypeBitfield:
		return 1
	case TypeUint32, TypeInt32, TypeFloat32:
		return 2
	case TypeDateTime:
		return 3
	default:
		return 0
	}
}

// Validate checks that the register's type, size, table and write settings
// are consistent. Drivers built from data files use it to reject bad
// definitions before polling starts.
func (r Register) Validate() error {
	if r.ID == "" {
		return fmt.Errorf("register at 0x%04X has no id", r.Address)
	}
	switch r.ReadTable() {
	case TableHolding, TableInput:
	default:
		return fmt.Errorf("register %s: unknown table %q", r.ID, r.Table)
	}
	switch r.Group {
	case GroupFast, GroupSlow:
	default:
		return fmt.Errorf("register %s: unknown poll group %q", r.ID, r.Group)
	}
	switch r.WordOrder {
	case "", WordOrderHighLow, WordOrderLowHigh:
	default:
		return fmt.Errorf("register %s: unknown word order %q", r.ID, r.WordOrder)
	}

	if r.Synthetic {
		// Synthetic points are computed, never read: their type and size
		// only matter for rendering.
		if r.Writable {
			return fmt.Errorf("register %s: synthetic points cannot be writable", r.ID)
		}
		return nil
	}

	switch r.Type {
	case TypeString:
		if r.Count == 0 || r.Count > MaxReadWords {
			return fmt.Errorf("register %s: string count must be between 1 and %d", r.ID, MaxReadWords)
		}
	case TypeBitfield:
		if r.Count != 1 && r.Count != 2 {
			return fmt.Errorf("register %s: bitfield count must be 1 or 2", r.ID)
		}
		for bit := range r.Bits {
			if bit < 0 || bit >= int(r.Count)*16 {
				return fmt.Errorf("register %s: bit %d is outside the field", r.ID, bit)
			}
		}
	default:
		want := r.Type.WordCount()
		if want == 0 {
			return fmt.Errorf("register %s: unknown type %q", r.ID, r.Type)
		}
		if r.Count != want {
			return fmt.Errorf("register %s: type %s needs count %d, got %d", r.ID, r.Type, want, r.Count)
		}
	}
	if r.Type != TypeBitfield && len(r.Bits) > 0 {
		return fmt.Errorf("register %s: bits are only allowed on bitfield points", r.ID)
	}
	if uint32(r.Address)+uint32(r.Count) > 0x10000 {
		return fmt.Errorf("register %s: address range 0x%04X/%d is past 0xFFFF", r.ID, r.Address, r.Count)
	}

	if r.WriteOnly && !r.Writable {
		return fmt.Errorf("register %s: write_only requires writable", r.ID)
	}
	if r.Writable {
		if r.ReadTable() != TableHolding {
			return fmt.Errorf("register %s: only holding registers are writable", r.ID)
		}
		if (r.Type != TypeUint16 && r.Type != TypeInt16 && r.Type != TypePackedTime) || r.Count != 1 {
			return fmt.Errorf("register %s: only single uint16, int16 or packed_time registers are writable", r.ID)
		}
		if r.Type == TypePackedTime && len(r.Enum) > 0 {
			return fmt.Errorf("register %s: a packed_time point cannot have an enum", r.ID)
		}
		if len(r.Enum) == 0 && r.WriteMax < r.WriteMin {
			return fmt.Errorf("register %s: write max is below write min", r.ID)
		}
	}
	return nil
}

// ByGroup returns the polled registers of catalog in group, sorted by address.
// Write-only and synthetic registers are never read from the device.
func ByGroup(catalog []Register, group PollGroup) []Register {
	filtered := make([]Register, 0, len(catalog))
	for _, reg := range catalog {
		if reg.Group == group && !reg.WriteOnly && !reg.Synthetic {
			filtered = append(filtered, reg)
		}
	}

	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Address < filtered[j].Address
	})

	return filtered
}

// BuildReadPlan groups the polled registers of catalog in group into
// contiguous read ranges.
func BuildReadPlan(catalog []Register, group PollGroup) []ReadRange {
	return BuildReadPlanForRegisters(ByGroup(catalog, group))
}

// BuildReadPlanForIDs builds a read plan for the polled registers of catalog
// in group whose IDs are listed in ids.
func BuildReadPlanForIDs(catalog []Register, group PollGroup, ids []string) []ReadRange {
	return BuildReadPlanForRegisters(ByIDs(catalog, group, ids))
}

// ByIDs returns the polled registers of catalog in group whose IDs are
// listed in ids, sorted by address.
func ByIDs(catalog []Register, group PollGroup, ids []string) []Register {
	wanted := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		wanted[id] = struct{}{}
	}

	filtered := make([]Register, 0, len(ids))
	for _, reg := range ByGroup(catalog, group) {
		if _, ok := wanted[reg.ID]; ok {
			filtered = append(filtered, reg)
		}
	}
	return filtered
}

// FindByID returns the register with the given ID from catalog.
func FindByID(catalog []Register, id string) (Register, bool) {
	for _, reg := range catalog {
		if reg.ID == id {
			return reg, true
		}
	}
	return Register{}, false
}

// BuildReadPlanForRegisters groups regs into read ranges of contiguous or
// overlapping registers.
func BuildReadPlanForRegisters(regs []Register) []ReadRange {
	return BuildReadPlanWithGap(regs, 0)
}

// BuildReadPlanWithGap groups regs into read ranges, also merging registers
// separated by at most maxGap unused registers. Use a gap only for devices
// that answer reads of unused addresses. No range exceeds MaxReadWords.
func BuildReadPlanWithGap(regs []Register, maxGap uint16) []ReadRange {
	return BuildReadPlanWithLimits(regs, maxGap, MaxReadWords)
}

// BuildReadPlanWithLimits is BuildReadPlanWithGap for devices that answer at
// most maxWords registers per read. A point longer than maxWords still gets
// a read of its own.
func BuildReadPlanWithLimits(regs []Register, maxGap, maxWords uint16) []ReadRange {
	if maxWords == 0 || maxWords > MaxReadWords {
		maxWords = MaxReadWords
	}
	if len(regs) == 0 {
		return nil
	}

	filtered := append([]Register(nil), regs...)
	sort.SliceStable(filtered, func(i, j int) bool {
		ti, tj := filtered[i].ReadTable(), filtered[j].ReadTable()
		if ti != tj {
			// Holding registers first, as before tables existed.
			return ti == TableHolding
		}
		return filtered[i].Address < filtered[j].Address
	})

	newRange := func(reg Register) ReadRange {
		return ReadRange{
			Table:     reg.ReadTable(),
			Start:     reg.Address,
			Count:     reg.Count,
			Registers: []Register{reg},
			Optional:  reg.Optional,
		}
	}

	ranges := make([]ReadRange, 0)
	current := newRange(filtered[0])

	for _, reg := range filtered[1:] {
		currentEnd := uint32(current.Start) + uint32(current.Count)
		regEnd := uint32(reg.Address) + uint32(reg.Count)

		if reg.ReadTable() == current.Table && reg.Optional == current.Optional && uint32(reg.Address) <= currentEnd+uint32(maxGap) &&
			regEnd-uint32(current.Start) <= uint32(maxWords) {
			if regEnd > currentEnd {
				current.Count = uint16(regEnd - uint32(current.Start))
			}
			current.Registers = append(current.Registers, reg)
			continue
		}

		ranges = append(ranges, current)
		current = newRange(reg)
	}

	ranges = append(ranges, current)
	return ranges
}

func WordsFromBytes(data []byte, expectedWords uint16) ([]uint16, error) {
	if len(data)%2 != 0 {
		return nil, fmt.Errorf("invalid modbus payload length %d", len(data))
	}

	words := make([]uint16, len(data)/2)
	for i := range words {
		words[i] = binary.BigEndian.Uint16(data[i*2 : i*2+2])
	}

	if len(words) < int(expectedWords) {
		return nil, fmt.Errorf("short payload: got %d words, expected %d", len(words), expectedWords)
	}

	return words, nil
}

func (r Register) Decode(words []uint16, now time.Time) (DecodedValue, error) {
	if len(words) < int(r.Count) {
		return DecodedValue{}, fmt.Errorf("register %s expected %d words, got %d", r.ID, r.Count, len(words))
	}

	raw, err := r.rawValue(words[:r.Count])
	if err != nil {
		return DecodedValue{}, err
	}

	var value any
	var rendered string

	switch {
	case r.Type == TypeDateTime:
		clock, decodeErr := inverterclock.Decode(words[:r.Count])
		if decodeErr != nil {
			return DecodedValue{}, decodeErr
		}
		value = clock.Formatted
		rendered = clock.Formatted
	case r.Type == TypePackedTime:
		hour := int(raw >> 8)
		minute := int(raw & 0xFF)
		if hour > 23 || minute > 59 {
			value = fmt.Sprintf("Invalid (%d)", raw)
		} else {
			value = fmt.Sprintf("%02d:%02d", hour, minute)
		}
		rendered = value.(string)
	case r.Type == TypeString:
		value = decodeString(words[:r.Count])
		rendered = value.(string)
	case r.Type == TypeBitfield:
		value = bitfieldValue(r.Bits, raw, int(r.Count)*16)
		rendered = value.(string)
	case len(r.Enum) > 0:
		value = enumValue(r.Enum, raw)
		rendered = value.(string)
	default:
		number := float64(raw)
		if r.Type == TypeFloat32 {
			number = float64(math.Float32frombits(uint32(raw)))
			if math.IsNaN(number) || math.IsInf(number, 0) {
				return DecodedValue{}, fmt.Errorf("register %s is not a finite number", r.ID)
			}
		}
		scaled := number*scaleOrOne(r.Scale) + r.Offset
		if r.Precision == 0 && math.Abs(scaled-math.Round(scaled)) < 0.000001 {
			rounded := int64(math.Round(scaled))
			value = rounded
			rendered = strconv.FormatInt(rounded, 10)
		} else {
			value = roundFloat(scaled, r.Precision)
			rendered = strconv.FormatFloat(value.(float64), 'f', r.Precision, 64)
		}
	}

	return DecodedValue{
		ID:             r.ID,
		Canonical:      r.Canonical,
		Name:           r.Name,
		Address:        r.Address,
		Table:          r.Table,
		Group:          r.Group,
		Component:      r.Component,
		Entity:         r.Entity,
		EntityCategory: r.EntityCategory,
		Section:        r.Section,
		ValueType:      r.Type,
		Writable:       r.Writable,
		WriteOnly:      r.WriteOnly,
		ButtonClass:    r.ButtonClass,
		AlsoChanges:    r.AlsoChanges,
		Synthetic:      r.Synthetic,
		RawOnly:        r.RawOnly,
		Unit:           r.Unit,
		DeviceClass:    r.DeviceClass,
		StateClass:     r.StateClass,
		Icon:           r.Icon,
		Raw:            raw,
		RawWords:       append([]uint16(nil), words[:r.Count]...),
		Value:          value,
		Rendered:       rendered,
		WriteMin:       r.WriteMin,
		WriteMax:       r.WriteMax,
		WriteStep:      r.WriteStep,
		InputStep:      r.InputStep,
		Options:        writeOptions(r),
		UpdatedAt:      now,
	}, nil
}

// signExtend16 reads a register word as a two's complement int16.
func signExtend16(word uint16) int64 {
	value := int64(word)
	if value >= 1<<15 {
		value -= 1 << 16
	}
	return value
}

func (r Register) rawValue(words []uint16) (int64, error) {
	switch r.Type {
	case TypeUint16, TypeDateTime, TypePackedTime:
		return int64(words[0]), nil
	case TypeUint8High:
		return int64(words[0] >> 8), nil
	case TypeUint8Low:
		return int64(words[0] & 0xFF), nil
	case TypeString:
		return 0, nil
	case TypeBitfield:
		if r.Count == 2 {
			return int64(joinWords32(words[0], words[1], r.WordOrder)), nil
		}
		return int64(words[0]), nil
	case TypeFloat32:
		if len(words) < 2 {
			return 0, fmt.Errorf("register %s needs 2 words", r.ID)
		}
		return int64(joinWords32(words[0], words[1], r.WordOrder)), nil
	case TypeInt16:
		return signExtend16(words[0]), nil
	case TypeUint32:
		if len(words) < 2 {
			return 0, fmt.Errorf("register %s needs 2 words", r.ID)
		}
		return int64(joinWords32(words[0], words[1], r.WordOrder)), nil
	case TypeInt32:
		if len(words) < 2 {
			return 0, fmt.Errorf("register %s needs 2 words", r.ID)
		}
		return int64(int32(joinWords32(words[0], words[1], r.WordOrder))), nil
	default:
		return 0, fmt.Errorf("unsupported value type %s", r.Type)
	}
}

func joinWords32(first uint16, second uint16, order WordOrder) uint32 {
	if order == WordOrderLowHigh {
		return uint32(second)<<16 | uint32(first)
	}

	return uint32(first)<<16 | uint32(second)
}

// Synthesize builds the value of a synthetic register from a computed result,
// with the register's metadata.
func (r Register) Synthesize(value any, rendered string, updatedAt time.Time) DecodedValue {
	return DecodedValue{
		ID:             r.ID,
		Canonical:      r.Canonical,
		Name:           r.Name,
		Address:        r.Address,
		Group:          r.Group,
		Component:      r.Component,
		Entity:         r.Entity,
		EntityCategory: r.EntityCategory,
		Section:        r.Section,
		ValueType:      r.Type,
		Writable:       r.Writable,
		WriteOnly:      r.WriteOnly,
		ButtonClass:    r.ButtonClass,
		AlsoChanges:    r.AlsoChanges,
		Synthetic:      r.Synthetic,
		RawOnly:        r.RawOnly,
		Unit:           r.Unit,
		DeviceClass:    r.DeviceClass,
		StateClass:     r.StateClass,
		Icon:           r.Icon,
		Value:          value,
		Rendered:       rendered,
		UpdatedAt:      updatedAt,
	}
}

// SynthesizeNumber builds the value of a synthetic register from a computed
// number. A register without decimals gets a rounded int64 that is also its
// raw value; otherwise the number is rounded to the register's precision.
func (r Register) SynthesizeNumber(number float64, updatedAt time.Time) DecodedValue {
	if r.Precision == 0 {
		rounded := int64(math.Round(number))
		value := r.Synthesize(rounded, strconv.FormatInt(rounded, 10), updatedAt)
		value.Raw = rounded
		return value
	}
	rounded := roundFloat(number, r.Precision)
	return r.Synthesize(rounded, strconv.FormatFloat(rounded, 'f', r.Precision, 64), updatedAt)
}

// Float returns the value as a number. Numeric values are converted directly;
// any other value is parsed from its rendered text.
func (v DecodedValue) Float() (float64, bool) {
	switch typed := v.Value.(type) {
	case float64:
		return typed, true
	case int64:
		return float64(typed), true
	case int:
		return float64(typed), true
	}
	parsed, err := strconv.ParseFloat(v.Rendered, 64)
	return parsed, err == nil
}

func (r Register) ControlValue(now time.Time) DecodedValue {
	rendered := ""
	var value any
	options := writeOptions(r)
	if r.WriteOnly && len(options) == 1 {
		rendered = options[0].Label
		value = options[0].Label
	}

	return DecodedValue{
		ID:             r.ID,
		Canonical:      r.Canonical,
		Name:           r.Name,
		Address:        r.Address,
		Group:          r.Group,
		Component:      r.Component,
		Entity:         r.Entity,
		EntityCategory: r.EntityCategory,
		Section:        r.Section,
		ValueType:      r.Type,
		Writable:       r.Writable,
		WriteOnly:      r.WriteOnly,
		ButtonClass:    r.ButtonClass,
		AlsoChanges:    r.AlsoChanges,
		Synthetic:      r.Synthetic,
		RawOnly:        r.RawOnly,
		Unit:           r.Unit,
		DeviceClass:    r.DeviceClass,
		StateClass:     r.StateClass,
		Icon:           r.Icon,
		Value:          value,
		Rendered:       rendered,
		WriteMin:       r.WriteMin,
		WriteMax:       r.WriteMax,
		WriteStep:      r.WriteStep,
		InputStep:      r.InputStep,
		Options:        options,
		UpdatedAt:      now,
	}
}

// MergeWriteOnlyControls appends a placeholder value for every write-only
// control in catalog that has no polled value yet.
func MergeWriteOnlyControls(values []DecodedValue, now time.Time, catalog []Register) []DecodedValue {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		seen[value.ID] = struct{}{}
	}

	merged := append([]DecodedValue(nil), values...)
	for _, reg := range catalog {
		if !reg.Writable || !reg.WriteOnly {
			continue
		}
		if _, ok := seen[reg.ID]; ok {
			continue
		}
		merged = append(merged, reg.ControlValue(now))
	}

	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].Group == merged[j].Group {
			return merged[i].Address < merged[j].Address
		}
		return merged[i].Group < merged[j].Group
	})

	return merged
}

func roundFloat(value float64, precision int) float64 {
	pow := math.Pow10(precision)
	return math.Round(value*pow) / pow
}

func scaleOrOne(scale float64) float64 {
	if scale == 0 {
		return 1
	}
	return scale
}

// decodeString reads two ASCII characters per word, high byte first, and
// trims trailing NUL bytes and spaces.
func decodeString(words []uint16) string {
	data := make([]byte, 0, len(words)*2)
	for _, word := range words {
		data = append(data, byte(word>>8), byte(word))
	}
	return strings.TrimRight(string(data), "\x00 ")
}

// bitfieldValue lists the names of the set bits, lowest bit first. Set bits
// without a name are reported as "Bit N".
func bitfieldValue(names map[int]string, raw int64, width int) string {
	set := make([]string, 0)
	for bit := range width {
		if raw&(1<<bit) == 0 {
			continue
		}
		if name, ok := names[bit]; ok {
			set = append(set, name)
		} else {
			set = append(set, fmt.Sprintf("Bit %d", bit))
		}
	}
	if len(set) == 0 {
		return NoFlags
	}
	return strings.Join(set, ", ")
}

func enumValue(mapping map[int64]string, raw int64) string {
	if value, ok := mapping[raw]; ok {
		return value
	}
	return fmt.Sprintf("Unknown (%d)", raw)
}

func enumOptions(mapping map[int64]string) []Option {
	if len(mapping) == 0 {
		return nil
	}

	keys := make([]int64, 0, len(mapping))
	for key := range mapping {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	options := make([]Option, 0, len(keys))
	for _, key := range keys {
		options = append(options, Option{
			Raw:   key,
			Label: mapping[key],
		})
	}

	return options
}

func writeOptions(r Register) []Option {
	if !r.Writable {
		return nil
	}
	return enumOptions(r.Enum)
}

func (r Register) EncodeWrite(input any) (uint16, error) {
	if !r.Writable {
		return 0, fmt.Errorf("register %s is not writable", r.ID)
	}
	if r.Count != 1 {
		return 0, fmt.Errorf("register %s write encoding supports single-register writes only", r.ID)
	}

	if r.Type == TypePackedTime {
		return encodePackedTime(r.ID, input)
	}

	if len(r.Enum) > 0 {
		raw, err := enumRawValue(r.Enum, input)
		if err != nil {
			return 0, err
		}
		if raw < 0 || raw > math.MaxUint16 {
			return 0, fmt.Errorf("encoded value out of uint16 range")
		}
		// A value past the maximum is one the device may show and HelioDash
		// does not set.
		if r.WriteMax > 0 && float64(raw) > r.WriteMax {
			return 0, fmt.Errorf("%s: %s is not set from here", r.ID, r.Enum[raw])
		}
		return uint16(raw), nil
	}

	number, err := numericInput(input)
	if err != nil {
		return 0, err
	}
	if err := validateWriteBounds(r, number); err != nil {
		return 0, err
	}

	scale := scaleOrOne(r.Scale)
	raw := math.Round((number - r.Offset) / scale)
	if r.Type == TypeInt16 {
		if raw < math.MinInt16 || raw > math.MaxInt16 {
			return 0, fmt.Errorf("encoded value out of int16 range")
		}
		return uint16(int16(raw)), nil
	}
	if raw < 0 || raw > math.MaxUint16 {
		return 0, fmt.Errorf("encoded value out of uint16 range")
	}

	return uint16(raw), nil
}

// encodePackedTime encodes "HH:MM" as hour*256+minute. Seconds, as sent by
// some time pickers, are accepted only when they are zero.
func encodePackedTime(id string, input any) (uint16, error) {
	text, ok := input.(string)
	if !ok {
		return 0, fmt.Errorf("%s must be a time as HH:MM", id)
	}
	parts := strings.Split(strings.TrimSpace(text), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("%s must be a time as HH:MM, got %q", id, text)
	}
	numbers := make([]int, len(parts))
	for i, part := range parts {
		if part == "" || len(part) > 2 {
			return 0, fmt.Errorf("%s must be a time as HH:MM, got %q", id, text)
		}
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return 0, fmt.Errorf("%s must be a time as HH:MM, got %q", id, text)
		}
		numbers[i] = number
	}
	if numbers[0] > 23 || numbers[1] > 59 || (len(numbers) == 3 && numbers[2] != 0) {
		return 0, fmt.Errorf("%s must be a time between 00:00 and 23:59, got %q", id, text)
	}
	return uint16(numbers[0]<<8 | numbers[1]), nil
}

func enumRawValue(mapping map[int64]string, input any) (int64, error) {
	switch value := input.(type) {
	case string:
		for raw, label := range mapping {
			if strings.EqualFold(label, value) {
				return raw, nil
			}
		}
		// A raw value given as text, such as "3": compare with the keys
		// instead of parsing it, so only a key of the mapping comes back.
		text := strings.TrimSpace(value)
		for raw := range mapping {
			if strconv.FormatInt(raw, 10) == text {
				return raw, nil
			}
		}
		return 0, fmt.Errorf("unsupported enum value %q", value)
	case float64:
		raw := int64(value)
		if _, ok := mapping[raw]; !ok {
			return 0, fmt.Errorf("unsupported enum value %.0f", value)
		}
		return raw, nil
	case int64:
		if _, ok := mapping[value]; !ok {
			return 0, fmt.Errorf("unsupported enum value %d", value)
		}
		return value, nil
	case int:
		raw := int64(value)
		if _, ok := mapping[raw]; !ok {
			return 0, fmt.Errorf("unsupported enum value %d", value)
		}
		return raw, nil
	default:
		return 0, fmt.Errorf("unsupported enum input type %T", input)
	}
}

func numericInput(input any) (float64, error) {
	switch value := input.(type) {
	case float64:
		return value, nil
	case int64:
		return float64(value), nil
	case int:
		return float64(value), nil
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid numeric value %q", value)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("unsupported numeric input type %T", input)
	}
}

func validateWriteBounds(r Register, value float64) error {
	if r.WriteMin != 0 || r.WriteMax != 0 {
		if value < r.WriteMin || value > r.WriteMax {
			return fmt.Errorf("%s must be between %.3f and %.3f", r.ID, r.WriteMin, r.WriteMax)
		}
	}

	if r.WriteStep > 0 {
		base := r.WriteMin
		steps := math.Round((value - base) / r.WriteStep)
		expected := base + steps*r.WriteStep
		if math.Abs(expected-value) > 0.000001 {
			return fmt.Errorf("%s must follow step %.3f", r.ID, r.WriteStep)
		}
	}

	return nil
}
