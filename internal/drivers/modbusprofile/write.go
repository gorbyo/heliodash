// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	gomodbus "github.com/goburrow/modbus"
	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// maxPrepareDelay bounds delay_ms and timeout_ms, which hold the bus.
const maxPrepareDelay = 5 * time.Second

// PrepareStep is a write sent to the device before every write, such as an
// unlock command.
type PrepareStep struct {
	Address Address `yaml:"address"`
	Value   uint16  `yaml:"value"`
	// TimeoutMS bounds the wait for the answer; 0 keeps the bus timeout.
	TimeoutMS int `yaml:"timeout_ms,omitempty"`
	// DelayMS is the pause after the write.
	DelayMS int `yaml:"delay_ms,omitempty"`
	// Accept lists outcomes that are not logged as failures:
	// exception_<code> and timeout.
	Accept []string `yaml:"accept,omitempty"`
}

func (p PrepareStep) validate() error {
	if p.TimeoutMS < 0 || time.Duration(p.TimeoutMS)*time.Millisecond > maxPrepareDelay {
		return fmt.Errorf("timeout_ms must be from 0 to %d", maxPrepareDelay.Milliseconds())
	}
	if p.DelayMS < 0 || time.Duration(p.DelayMS)*time.Millisecond > maxPrepareDelay {
		return fmt.Errorf("delay_ms must be from 0 to %d", maxPrepareDelay.Milliseconds())
	}
	for _, outcome := range p.Accept {
		if outcome == "timeout" {
			continue
		}
		code, ok := strings.CutPrefix(outcome, "exception_")
		if n, err := strconv.Atoi(code); !ok || err != nil || n < 1 || n > 255 {
			return fmt.Errorf("accept lists %q; use exception_<code>, such as exception_5, or timeout", outcome)
		}
	}
	return nil
}

// outcome names the failure err for accept: exception_<code>, timeout or "".
func outcome(err error) string {
	var modbusErr *gomodbus.ModbusError
	if errors.As(err, &modbusErr) {
		return fmt.Sprintf("exception_%d", modbusErr.ExceptionCode)
	}
	text := err.Error()
	// Transports that do not return a ModbusError still name the code.
	if _, after, ok := strings.Cut(text, "exception '"); ok {
		if code, _, ok := strings.Cut(after, "'"); ok {
			if n, err := strconv.Atoi(code); err == nil {
				return fmt.Sprintf("exception_%d", n)
			}
		}
	}
	var netErr net.Error
	if errors.Is(err, os.ErrDeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout() ||
		strings.Contains(strings.ToLower(text), "timeout") {
		return "timeout"
	}
	return ""
}

// run sends the step. A failure is logged only: the write that follows
// reports the real outcome.
func (p PrepareStep) run(w driver.SingleRegisterWriter, within driver.StepTimeout) {
	within(time.Duration(p.TimeoutMS)*time.Millisecond, func() {
		_, err := w.WriteSingleRegister(uint16(p.Address), p.Value)
		if err == nil {
			return
		}
		if name := outcome(err); name != "" {
			for _, accepted := range p.Accept {
				if accepted == name {
					log.Printf("modbus write prepare accepted address=0x%04X outcome=%s", uint16(p.Address), name)
					return
				}
			}
		}
		log.Printf("modbus write prepare failed address=0x%04X err=%v", uint16(p.Address), err)
	})
	if p.DelayMS > 0 {
		time.Sleep(time.Duration(p.DelayMS) * time.Millisecond)
	}
}

// Rule orders two points: Low Op High, where Op is < or <=. With a Gap, in
// the points' units, Low + Gap <= High.
type Rule struct {
	Low  string
	Op   string
	High string
	Gap  float64
}

// UnmarshalYAML reads [low, op, high] or [low, op, high, {gap: n}].
func (r *Rule) UnmarshalYAML(node *yaml.Node) error {
	bad := fmt.Errorf(`line %d: a write rule is [point, "<" or "<=", point], with an optional {gap: n}`, node.Line)
	if node.Kind != yaml.SequenceNode || len(node.Content) < 3 || len(node.Content) > 4 {
		return bad
	}
	parts := make([]string, 3)
	for i := range parts {
		if node.Content[i].Kind != yaml.ScalarNode {
			return bad
		}
		parts[i] = strings.TrimSpace(node.Content[i].Value)
	}
	r.Low, r.Op, r.High = parts[0], parts[1], parts[2]
	if len(node.Content) == 4 {
		var options struct {
			Gap float64 `yaml:"gap"`
		}
		optionNode := node.Content[3]
		if optionNode.Kind != yaml.MappingNode {
			return bad
		}
		// Unknown keys are errors here too.
		for i := 0; i < len(optionNode.Content); i += 2 {
			if optionNode.Content[i].Value != "gap" {
				return fmt.Errorf("line %d: unknown write rule option %q", optionNode.Content[i].Line, optionNode.Content[i].Value)
			}
		}
		if err := optionNode.Decode(&options); err != nil {
			return fmt.Errorf("line %d: %w", node.Line, err)
		}
		r.Gap = options.Gap
	}
	return nil
}

// MarshalYAML writes the rule in its short form.
func (r Rule) MarshalYAML() (any, error) {
	node := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, part := range []string{r.Low, r.Op, r.High} {
		node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: part, Style: quoteOp(part)})
	}
	if r.Gap != 0 {
		node.Content = append(node.Content, &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle, Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Value: "gap"},
			{Kind: yaml.ScalarNode, Value: strconv.FormatFloat(r.Gap, 'f', -1, 64)},
		}})
	}
	return node, nil
}

func quoteOp(part string) yaml.Style {
	if part == "<" || part == "<=" {
		return yaml.DoubleQuotedStyle
	}
	return 0
}

// writeRule is a rule checked against a catalog: the points it orders and
// the gap in raw steps.
type writeRule struct {
	Rule
	low, high registers.Register
	rawGap    int64
}

// checkRules resolves rules against the catalog of the whole profile.
func checkRules(rules []Rule, catalog []registers.Register) ([]writeRule, error) {
	checked := make([]writeRule, 0, len(rules))
	for index, rule := range rules {
		wrapped := func(err error) error {
			return fmt.Errorf("write rule %d [%s %s %s]: %w", index+1, rule.Low, rule.Op, rule.High, err)
		}
		if rule.Op != "<" && rule.Op != "<=" {
			return nil, wrapped(errors.New(`the operator must be "<" or "<="`))
		}
		if rule.Low == rule.High {
			return nil, wrapped(errors.New("a rule needs two different points"))
		}
		low, err := rulePoint(catalog, rule.Low)
		if err != nil {
			return nil, wrapped(err)
		}
		high, err := rulePoint(catalog, rule.High)
		if err != nil {
			return nil, wrapped(err)
		}
		if low.Scale != high.Scale || low.Offset != high.Offset {
			return nil, wrapped(errors.New("both points must share scale and offset"))
		}
		if rule.Gap < 0 {
			return nil, wrapped(errors.New("gap must not be negative"))
		}
		steps := rule.Gap / scaleOf(low)
		rawGap := math.Round(steps)
		if math.Abs(steps-rawGap) > 1e-6 {
			return nil, wrapped(fmt.Errorf("gap %v is not a whole number of steps of %v", rule.Gap, scaleOf(low)))
		}
		checked = append(checked, writeRule{Rule: rule, low: low, high: high, rawGap: int64(rawGap)})
	}
	return checked, nil
}

func rulePoint(catalog []registers.Register, id string) (registers.Register, error) {
	reg, ok := registers.FindByID(catalog, id)
	if !ok {
		return registers.Register{}, fmt.Errorf("the profile has no point %q", id)
	}
	if reg.Synthetic || reg.WriteOnly || reg.Count != 1 ||
		(reg.Type != registers.TypeUint16 && reg.Type != registers.TypeInt16) {
		return registers.Register{}, fmt.Errorf("%s must be a readable uint16 or int16 point", id)
	}
	if reg.Scale < 0 {
		return registers.Register{}, fmt.Errorf("%s has a negative scale, which turns its order around", id)
	}
	return reg, nil
}

func scaleOf(reg registers.Register) float64 {
	if reg.Scale == 0 {
		return 1
	}
	return reg.Scale
}

// signedRaw reads a raw register value as the point's integer.
func signedRaw(reg registers.Register, raw uint16) int64 {
	if reg.Type == registers.TypeInt16 {
		return int64(int16(raw))
	}
	return int64(raw)
}

// check fails when writing encoded to reg breaks the rule.
func (r writeRule) check(reg registers.Register, encoded uint16, current driver.RawLookup) error {
	var low, high int64
	var other registers.Register
	switch reg.ID {
	case r.low.ID:
		other = r.high
	case r.high.ID:
		other = r.low
	default:
		return nil
	}
	otherRaw, err := current(other.ID)
	if err != nil {
		return err
	}
	if reg.ID == r.low.ID {
		low, high = signedRaw(reg, encoded), signedRaw(other, otherRaw)
	} else {
		low, high = signedRaw(other, otherRaw), signedRaw(reg, encoded)
	}

	ok := low+r.rawGap <= high
	if r.Op == "<" && r.rawGap == 0 {
		ok = low < high
	}
	if ok {
		return nil
	}

	value := units(other, otherRaw)
	switch {
	case r.rawGap > 0 && reg.ID == r.low.ID:
		return fmt.Errorf("%s must be at least %s below %s (%s)", reg.ID, gapText(reg, r.Gap), other.ID, value)
	case r.rawGap > 0:
		return fmt.Errorf("%s must be at least %s above %s (%s)", reg.ID, gapText(reg, r.Gap), other.ID, value)
	case r.Op == "<" && reg.ID == r.low.ID:
		return fmt.Errorf("%s must be below %s (%s)", reg.ID, other.ID, value)
	case r.Op == "<":
		return fmt.Errorf("%s must be above %s (%s)", reg.ID, other.ID, value)
	case reg.ID == r.low.ID:
		return fmt.Errorf("%s must not exceed %s (%s)", reg.ID, other.ID, value)
	default:
		return fmt.Errorf("%s must not be below %s (%s)", reg.ID, other.ID, value)
	}
}

// units renders a raw value in the point's units, such as "54.4 V".
func units(reg registers.Register, raw uint16) string {
	value := float64(signedRaw(reg, raw))*scaleOf(reg) + reg.Offset
	text := strconv.FormatFloat(value, 'f', reg.Precision, 64)
	switch reg.Unit {
	case "":
		return text
	case "%":
		return text + "%"
	default:
		return text + " " + reg.Unit
	}
}

func gapText(reg registers.Register, gap float64) string {
	text := strconv.FormatFloat(gap, 'f', -1, 64)
	switch reg.Unit {
	case "":
		return text
	case "%":
		return text + " percentage points"
	default:
		return text + " " + reg.Unit
	}
}

// PrepareWrite sends the profile's write_prepare steps in order.
func (d *Driver) PrepareWrite(w driver.SingleRegisterWriter, within driver.StepTimeout) {
	for _, step := range d.profile.WritePrepare {
		step.run(w, within)
	}
}

// ValidateWrite checks the profile's write_rules that involve reg, in file
// order, and reports the first one the write would break.
func (d *Driver) ValidateWrite(reg registers.Register, encoded uint16, current driver.RawLookup) error {
	if err := d.checkConditions(reg, current); err != nil {
		return err
	}
	for _, rule := range d.profile.writeRules {
		if err := rule.check(reg, encoded, current); err != nil {
			return err
		}
	}
	return nil
}

// checkAlsoChanges checks the also_changes lists: each is on a writable
// point and names other points read from the device.
func checkAlsoChanges(catalog []registers.Register) error {
	for _, reg := range catalog {
		if len(reg.AlsoChanges) > 0 && !reg.Writable {
			return fmt.Errorf("point %s: also_changes needs a writable point", reg.ID)
		}
		for _, id := range reg.AlsoChanges {
			index := slices.IndexFunc(catalog, func(other registers.Register) bool { return other.ID == id })
			if index < 0 {
				return fmt.Errorf("point %s: also_changes names an unknown point %q", reg.ID, id)
			}
			if other := catalog[index]; id == reg.ID || other.Synthetic || other.WriteOnly {
				return fmt.Errorf("point %s: also_changes cannot name %q, which is not another point read from the device", reg.ID, id)
			}
		}
	}
	return nil
}
