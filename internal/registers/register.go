package registers

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorbyo/solargo/internal/inverterclock"
)

type PollGroup string

const (
	GroupFast PollGroup = "fast"
	GroupSlow PollGroup = "slow"
)

type ValueType string

const (
	TypeUint16     ValueType = "uint16"
	TypeInt16      ValueType = "int16"
	TypeUint32     ValueType = "uint32"
	TypeInt32      ValueType = "int32"
	TypeDateTime   ValueType = "datetime"
	TypePackedTime ValueType = "packed_time"
)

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
	Canonical      string
	Address        uint16
	Count          uint16
	Type           ValueType
	WordOrder      WordOrder
	Synthetic      bool
	RawOnly        bool
	Scale          float64
	Precision      int
	Unit           string
	DeviceClass    string
	StateClass     string
	Icon           string
	Component      string
	Group          PollGroup
	Writable       bool
	WriteOnly      bool
	Entity         string
	EntityCategory string
	Enum           map[int64]string
	WriteMin       float64
	WriteMax       float64
	WriteStep      float64
	ButtonClass    string
}

type DecodedValue struct {
	ID             string    `json:"id"`
	Canonical      string    `json:"canonical,omitempty"`
	Name           string    `json:"name"`
	Address        uint16    `json:"address"`
	Group          PollGroup `json:"group"`
	Component      string    `json:"component"`
	Entity         string    `json:"entity"`
	EntityCategory string    `json:"entityCategory,omitempty"`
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
	Options        []Option  `json:"options,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type Option struct {
	Raw   int64  `json:"raw"`
	Label string `json:"label"`
}

type ReadRange struct {
	Start     uint16
	Count     uint16
	Registers []Register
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

	return BuildReadPlanForRegisters(filtered)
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

func BuildReadPlanForRegisters(regs []Register) []ReadRange {
	if len(regs) == 0 {
		return nil
	}

	filtered := append([]Register(nil), regs...)
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Address < filtered[j].Address
	})

	ranges := make([]ReadRange, 0)
	current := ReadRange{
		Start:     filtered[0].Address,
		Count:     filtered[0].Count,
		Registers: []Register{filtered[0]},
	}

	for _, reg := range filtered[1:] {
		currentEnd := current.Start + current.Count
		regEnd := reg.Address + reg.Count

		if reg.Address <= currentEnd {
			if regEnd > currentEnd {
				current.Count = regEnd - current.Start
			}
			current.Registers = append(current.Registers, reg)
			continue
		}

		ranges = append(ranges, current)
		current = ReadRange{
			Start:     reg.Address,
			Count:     reg.Count,
			Registers: []Register{reg},
		}
	}

	ranges = append(ranges, current)
	return ranges
}

func WordsFromBytes(data []byte, expectedWords uint16) ([]uint16, error) {
	if len(data)%2 != 0 {
		return nil, fmt.Errorf("invalid modbus payload length %d", len(data))
	}

	words := make([]uint16, len(data)/2)
	for i := 0; i < len(words); i++ {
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
	case len(r.Enum) > 0:
		value = enumValue(r.Enum, raw)
		rendered = value.(string)
	default:
		scaled := float64(raw) * scaleOrOne(r.Scale)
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
		Group:          r.Group,
		Component:      r.Component,
		Entity:         r.Entity,
		EntityCategory: r.EntityCategory,
		Writable:       r.Writable,
		WriteOnly:      r.WriteOnly,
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
		Options:        writeOptions(r),
		UpdatedAt:      now,
	}, nil
}

func (r Register) rawValue(words []uint16) (int64, error) {
	switch r.Type {
	case TypeUint16, TypeDateTime, TypePackedTime:
		return int64(words[0]), nil
	case TypeInt16:
		return int64(int16(words[0])), nil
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
		Writable:       r.Writable,
		WriteOnly:      r.WriteOnly,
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
		Writable:       r.Writable,
		WriteOnly:      r.WriteOnly,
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

	sort.Slice(merged, func(i, j int) bool {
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
	sort.Slice(keys, func(i, j int) bool {
		return keys[i] < keys[j]
	})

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

	if len(r.Enum) > 0 {
		raw, err := enumRawValue(r.Enum, input)
		if err != nil {
			return 0, err
		}
		if raw < 0 || raw > math.MaxUint16 {
			return 0, fmt.Errorf("encoded value out of uint16 range")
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
	raw := math.Round(number / scale)
	if raw < 0 || raw > math.MaxUint16 {
		return 0, fmt.Errorf("encoded value out of uint16 range")
	}

	return uint16(raw), nil
}

func enumRawValue(mapping map[int64]string, input any) (int64, error) {
	switch value := input.(type) {
	case string:
		for raw, label := range mapping {
			if strings.EqualFold(label, value) {
				return raw, nil
			}
		}
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			if _, ok := mapping[parsed]; ok {
				return parsed, nil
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
