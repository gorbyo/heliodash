// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	gomodbus "github.com/goburrow/modbus"
	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestSRNEWriteRuleMessages(t *testing.T) {
	profile, err := Open("srne/asp")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]uint16{"battery_low_soc_alarm": 20, "boost_charge_voltage": 136, "float_charge_voltage": 136, "bms_communication_enable": 2}
	current := func(id string) (uint16, error) { return values[id], nil }
	find := func(id string) registers.Register {
		reg, ok := registers.FindByID(profile.Catalog(), id)
		if !ok {
			t.Fatalf("%s missing", id)
		}
		return reg
	}
	for _, tc := range []struct {
		id      string
		encoded uint16
		want    string
	}{
		{"battery_discharge_cutoff_soc", 16, "battery_discharge_cutoff_soc must be at least 5 percentage points below battery_low_soc_alarm (20%)"},
		{"float_charge_voltage", 137, "float_charge_voltage must not exceed boost_charge_voltage (54.4 V)"},
		{"boost_charge_voltage", 135, "boost_charge_voltage must not be below float_charge_voltage (54.4 V)"},
	} {
		err := profile.ValidateWrite(find(tc.id), tc.encoded, current)
		if err == nil || err.Error() != tc.want {
			t.Errorf("%s = %d: error %v, want %q", tc.id, tc.encoded, err, tc.want)
		}
	}
}

func TestWriteRulesCompareSignedValues(t *testing.T) {
	profile, err := Parse([]byte(`schema: 2
manufacturer: Acme
model: X
write_rules:
  - [low, "<", high]
points:
  - {id: low, address: 1, type: int16, writable: true, min: -100, max: 100}
  - {id: high, address: 2, type: int16, writable: true, min: -100, max: 100}
`))
	if err != nil {
		t.Fatal(err)
	}
	drv := &Driver{name: "acme/x", profile: profile}
	low, _ := registers.FindByID(profile.Catalog, "low")
	minusFive := uint16(0xFFFB)
	current := func(string) (uint16, error) { return 0, nil }
	if err := drv.ValidateWrite(low, minusFive, current); err != nil {
		t.Fatalf("-5 < 0 refused: %v", err)
	}
	if err := drv.ValidateWrite(low, 1, current); err == nil {
		t.Fatal("1 < 0 accepted")
	}
}

func TestParseRejectsBadWriteBlocks(t *testing.T) {
	const head = "schema: 2\nmanufacturer: Acme\nmodel: X\npoints:\n  - {id: a, address: 1, writable: true, max: 100}\n  - {id: b, address: 2, writable: true, max: 100}\n  - {id: c, address: 3, scale: 0.1, writable: true, max: 100}\n  - {id: f, address: 4, type: float32}\n"
	cases := map[string]string{
		"schema 1 rules":  strings.Replace(head, "schema: 2", "schema: 1", 1) + "write_rules: [[a, \"<\", b]]\n",
		"bad operator":    head + "write_rules: [[a, \">\", b]]\n",
		"missing point":   head + "write_rules: [[a, \"<\", z]]\n",
		"same point":      head + "write_rules: [[a, \"<\", a]]\n",
		"scale mismatch":  head + "write_rules: [[a, \"<\", c]]\n",
		"float point":     head + "write_rules: [[a, \"<\", f]]\n",
		"short rule":      head + "write_rules: [[a, \"<\"]]\n",
		"unknown option":  head + "write_rules: [[a, \"<\", b, {space: 5}]]\n",
		"negative gap":    head + "write_rules: [[a, \"<\", b, {gap: -1}]]\n",
		"fractional gap":  head + "write_rules: [[a, \"<\", b, {gap: 0.5}]]\n",
		"bad accept":      head + "write_prepare: [{address: 0xE203, value: 0, accept: [ack]}]\n",
		"long timeout":    head + "write_prepare: [{address: 0xE203, value: 0, timeout_ms: 60000}]\n",
		"negative delay":  head + "write_prepare: [{address: 0xE203, value: 0, delay_ms: -1}]\n",
		"unknown prepare": head + "write_prepare: [{address: 0xE203, value: 0, wait: 5}]\n",
	}
	for name, text := range cases {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: Parse() accepted\n%s", name, text)
		}
	}
}

func TestPrepareStepAcceptsListedOutcomes(t *testing.T) {
	cases := map[string]error{
		"exception_5": &gomodbus.ModbusError{FunctionCode: 6, ExceptionCode: 5},
		"exception_2": errors.New("modbus: exception '2' (illegal data address), function '6'"),
		"timeout":     fmt.Errorf("read: %w", os.ErrDeadlineExceeded),
		"":            errors.New("connection refused"),
	}
	for want, err := range cases {
		if got := outcome(err); got != want {
			t.Errorf("outcome(%v) = %q, want %q", err, got, want)
		}
	}
	if got := outcome(errors.New("serial: timeout")); got != "timeout" {
		t.Errorf("serial timeout = %q", got)
	}
}

func TestWriteRulesRoundTrip(t *testing.T) {
	rules := []Rule{{Low: "a", Op: "<", High: "b", Gap: 5}, {Low: "c", Op: "<=", High: "d"}}
	data, err := yaml.Marshal(map[string][]Rule{"write_rules": rules})
	if err != nil {
		t.Fatal(err)
	}
	if want := "write_rules:\n    - [a, \"<\", b, {gap: 5}]\n    - [c, \"<=\", d]\n"; string(data) != want {
		t.Fatalf("marshalled\n%s\nwant\n%s", data, want)
	}
	var back map[string][]Rule
	if err := yaml.Unmarshal(data, &back); err != nil || fmt.Sprint(back["write_rules"]) != fmt.Sprint(rules) {
		t.Fatalf("round trip %v, %v", back, err)
	}
}

var _ driver.WritePreparer = (*Driver)(nil)

// TestSRNESOCSettingsNeedBMS checks that every SRNE profile refuses SOC
// settings without BMS communication, before any rule and without a word to
// the device, and lets them through with RS485 or CAN BMS.
func TestSRNESOCSettingsNeedBMS(t *testing.T) {
	soc := []string{"battery_discharge_cutoff_soc", "battery_charge_cutoff_soc", "battery_low_soc_alarm", "battery_discharge_stop", "battery_discharge_start"}
	for _, name := range srneProfiles() {
		profile, err := openSRNE(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, bms := range []uint16{0, 1, 2} {
			values := map[string]uint16{
				"bms_communication_enable": bms, "battery_discharge_cutoff_soc": 5, "battery_charge_cutoff_soc": 100,
				"battery_low_soc_alarm": 15, "battery_discharge_stop": 10, "battery_discharge_start": 100,
			}
			current := func(id string) (uint16, error) {
				value, ok := values[id]
				if !ok {
					return 0, fmt.Errorf("unexpected lookup %q", id)
				}
				return value, nil
			}
			for _, id := range soc {
				reg, _ := registers.FindByID(profile.Catalog(), id)
				err := profile.ValidateWrite(reg, values[id], current)
				want := ""
				if bms == 0 {
					want = id + ": SOC settings work only with BMS communication (bms_communication_enable is Disabled)"
				}
				if (err == nil && want != "") || (err != nil && err.Error() != want) {
					t.Errorf("srne/%s %s with BMS %d: error %v, want %q", name, id, bms, err, want)
				}
			}
		}
		// Voltage settings do not need BMS communication.
		reg, _ := registers.FindByID(profile.Catalog(), "charge_termination_current")
		if err := profile.ValidateWrite(reg, 20, func(id string) (uint16, error) { return 0, nil }); err != nil {
			t.Errorf("srne/%s charge_termination_current without BMS: %v", name, err)
		}
	}
}

func TestParseRejectsBadWriteConditions(t *testing.T) {
	const head = "schema: 2\nmanufacturer: Acme\nmodel: X\npoints:\n  - {id: soc, address: 1, writable: true, max: 100}\n  - {id: mode, address: 2, writable: true, max: 3}\n  - {id: wide, address: 3, type: uint32}\n  - {id: ro, address: 5}\n  - {id: input, address: 6, table: input}\n"
	cases := map[string]string{
		"no message":     head + "write_conditions: [{points: [soc], require: {point: mode, not: [0]}}]\n",
		"no points":      head + "write_conditions: [{points: [], require: {point: mode, not: [0]}, message: m}]\n",
		"unknown point":  head + "write_conditions: [{points: [nothing], require: {point: mode, not: [0]}, message: m}]\n",
		"read-only":      head + "write_conditions: [{points: [ro], require: {point: mode, not: [0]}, message: m}]\n",
		"unknown mode":   head + "write_conditions: [{points: [soc], require: {point: nothing, not: [0]}, message: m}]\n",
		"two words":      head + "write_conditions: [{points: [soc], require: {point: wide, not: [0]}, message: m}]\n",
		"input register": head + "write_conditions: [{points: [soc], require: {point: input, not: [0]}, message: m}]\n",
		"neither":        head + "write_conditions: [{points: [soc], require: {point: mode}, message: m}]\n",
		"both":           head + "write_conditions: [{points: [soc], require: {point: mode, in: [1], not: [0]}, message: m}]\n",
		"schema 1":       "schema: 1\nmanufacturer: Acme\nmodel: X\npoints:\n  - {id: soc, address: 1, writable: true, max: 100}\n  - {id: mode, address: 2}\nwrite_conditions: [{points: [soc], require: {point: mode, not: [0]}, message: m}]\n",
	}
	for name, text := range cases {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: Parse() accepted\n%s", name, text)
		}
	}
	ok := head + "write_conditions: [{points: [soc], require: {point: mode, in: [1, 2]}, message: needs mode 1 or 2}]\n"
	if _, err := Parse([]byte(ok)); err != nil {
		t.Errorf("valid condition refused: %v", err)
	}
}
