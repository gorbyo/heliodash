package modbusprofile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// SchemaVersion is the profile file format this package reads and writes.
const SchemaVersion = 1

// File is the YAML form of a Modbus profile.
type File struct {
	Schema       int    `yaml:"schema"`
	Manufacturer string `yaml:"manufacturer"`
	Model        string `yaml:"model"`
	Description  string `yaml:"description,omitempty"`
	// Kind is the device's role: inverter, battery, meter or other. It
	// decides, for example, which devices supply the battery in the system
	// view's custom battery mode.
	Kind string `yaml:"kind,omitempty"`
	// Defaults apply to every point that does not set the field itself.
	Defaults Defaults `yaml:"defaults,omitempty"`
	// MaxReadGap lets one read span up to this many unused registers
	// between points. Leave it 0 unless the device answers reads of
	// unused addresses.
	MaxReadGap uint16 `yaml:"max_read_gap,omitempty"`
	// CriticalFast lists the fast points read on every fast poll cycle.
	// When it is empty, every fast point is critical.
	CriticalFast []string `yaml:"critical_fast,omitempty"`
	Points       []Point  `yaml:"points"`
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

const (
	defaultComponent = "sensor"
	defaultType      = registers.TypeUint16
	defaultGroup     = registers.GroupSlow
)

// Profile is a parsed and validated profile.
type Profile struct {
	Manufacturer string
	Model        string
	Description  string
	Kind         driver.Kind
	Catalog      []registers.Register
	CriticalFast []string
	MaxReadGap   uint16
}

// Parse reads and validates a profile. Unknown fields are errors, so that
// a mistyped key is not silently ignored.
func Parse(data []byte) (*Profile, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	var file File
	if err := decoder.Decode(&file); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("profile is empty")
		}
		return nil, err
	}
	return file.build()
}

func (f File) build() (*Profile, error) {
	if f.Schema != SchemaVersion {
		return nil, fmt.Errorf("schema must be %d, got %d", SchemaVersion, f.Schema)
	}
	if strings.TrimSpace(f.Manufacturer) == "" || strings.TrimSpace(f.Model) == "" {
		return nil, errors.New("manufacturer and model are required")
	}
	if len(f.Points) == 0 {
		return nil, errors.New("profile has no points")
	}
	kind := driver.Kind(strings.TrimSpace(f.Kind))
	if kind == "" {
		kind = driver.KindOther
	}
	if !slices.Contains(driver.Kinds(), kind) {
		return nil, fmt.Errorf("kind %q must be one of %v", f.Kind, driver.Kinds())
	}
	if f.MaxReadGap >= registers.MaxReadWords {
		return nil, fmt.Errorf("max_read_gap must be below %d", registers.MaxReadWords)
	}

	catalog := make([]registers.Register, 0, len(f.Points))
	seen := make(map[string]struct{}, len(f.Points))
	for index, point := range f.Points {
		reg, err := point.register(f.Defaults)
		if err != nil {
			return nil, fmt.Errorf("point %d (%s): %w", index+1, point.ID, err)
		}
		if _, dup := seen[reg.ID]; dup {
			return nil, fmt.Errorf("point id %q is used twice", reg.ID)
		}
		seen[reg.ID] = struct{}{}
		catalog = append(catalog, reg)
	}
	if err := metrics.ValidateCatalog(catalog); err != nil {
		return nil, err
	}

	critical, err := criticalFast(catalog, f.CriticalFast)
	if err != nil {
		return nil, err
	}

	return &Profile{
		Manufacturer: strings.TrimSpace(f.Manufacturer),
		Model:        strings.TrimSpace(f.Model),
		Description:  strings.TrimSpace(f.Description),
		Kind:         kind,
		Catalog:      catalog,
		CriticalFast: critical,
		MaxReadGap:   f.MaxReadGap,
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

	if reg.Synthetic {
		if reg.Canonical == "" || !metrics.Derivable(reg.Canonical) {
			return registers.Register{}, fmt.Errorf("synthetic points must map to a metric HelioDash can derive, not %q", reg.Canonical)
		}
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

// Marshal writes a profile file. Synthetic points that HelioDash cannot
// derive generically are left out, because a profile could not give them a
// value; Marshal reports their IDs.
func Marshal(p Profile) ([]byte, []string, error) {
	file := File{
		Schema:       SchemaVersion,
		Manufacturer: p.Manufacturer,
		Model:        p.Model,
		Description:  p.Description,
		MaxReadGap:   p.MaxReadGap,
		Kind:         string(p.Kind),
		CriticalFast: append([]string(nil), p.CriticalFast...),
	}

	sorted := append([]registers.Register(nil), p.Catalog...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Synthetic != sorted[j].Synthetic {
			return !sorted[i].Synthetic
		}
		return sorted[i].Address < sorted[j].Address
	})

	var skipped []string
	for _, reg := range sorted {
		if reg.Synthetic && !metrics.Derivable(reg.Canonical) {
			skipped = append(skipped, reg.ID)
			continue
		}
		file.Points = append(file.Points, pointFromRegister(reg))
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

func pointFromRegister(reg registers.Register) Point {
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
