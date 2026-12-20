package modbusprofile

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	gomodbus "github.com/goburrow/modbus"
	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/srne"
	"github.com/gorbyo/heliodash/internal/registers"
)

type recordedWrite struct {
	address, value uint16
	timeout        time.Duration
}

type recordingWriter struct {
	writes  []recordedWrite
	timeout time.Duration
	err     error
}

func (w *recordingWriter) WriteSingleRegister(address, value uint16) ([]byte, error) {
	w.writes = append(w.writes, recordedWrite{address, value, w.timeout})
	return nil, w.err
}

func (w *recordingWriter) within(d time.Duration, step func()) {
	w.timeout = d
	step()
	w.timeout = 0
}

// TestSRNEWritePrepareMatchesDriver checks that srne/* send the unlock the
// srne driver sends, with the same timeout.
func TestSRNEWritePrepareMatchesDriver(t *testing.T) {
	for _, name := range srne.Profiles() {
		goDriver, _ := srne.New(name)
		profile, err := Open("srne/" + name)
		if err != nil {
			t.Fatal(err)
		}
		want := &recordingWriter{err: &gomodbus.ModbusError{FunctionCode: 6, ExceptionCode: 5}}
		goDriver.PrepareWrite(want, want.within)
		got := &recordingWriter{err: &gomodbus.ModbusError{FunctionCode: 6, ExceptionCode: 5}}
		start := time.Now()
		profile.PrepareWrite(got, got.within)
		if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
			t.Errorf("srne/%s: prepare took %v, want the 100 ms pause", name, elapsed)
		}
		if fmt.Sprint(got.writes) != fmt.Sprint(want.writes) {
			t.Errorf("srne/%s: prepare writes %v, want %v", name, got.writes, want.writes)
		}
	}
}

// TestSRNEWriteRulesMatchDriver writes every value from 0 to 300 to every
// writable point of each SRNE profile and checks that the profile refuses
// exactly what the srne driver refuses. The one intended difference: a write
// of charge_overvoltage itself is checked by the profile only.
func TestSRNEWriteRulesMatchDriver(t *testing.T) {
	currents := []map[string]uint16{
		{
			"battery_discharge_cutoff_soc": 15, "battery_low_soc_alarm": 20,
			"battery_discharge_stop": 10, "battery_discharge_start": 25,
			"boost_return_voltage": 135, "float_charge_voltage": 136,
			"boost_charge_voltage": 136, "charge_overvoltage": 143,
			"discharge_limit_voltage": 115, "over_discharge_voltage": 118,
			"battery_undervoltage_alarm": 121, "battery_recovery_voltage": 131,
		},
		{
			"battery_discharge_cutoff_soc": 5, "battery_low_soc_alarm": 50,
			"battery_discharge_stop": 40, "battery_discharge_start": 90,
			"boost_return_voltage": 130, "float_charge_voltage": 138,
			"boost_charge_voltage": 142, "charge_overvoltage": 146,
			"discharge_limit_voltage": 105, "over_discharge_voltage": 112,
			"battery_undervoltage_alarm": 125, "battery_recovery_voltage": 133,
		},
	}
	for _, name := range srne.Profiles() {
		goDriver, _ := srne.New(name)
		profile, err := Open("srne/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, values := range currents {
			current := func(id string) (uint16, error) {
				if value, ok := values[id]; ok {
					return value, nil
				}
				return 0, fmt.Errorf("unexpected lookup %q", id)
			}
			for _, reg := range profile.Catalog() {
				if !reg.Writable || reg.WriteOnly {
					continue
				}
				for encoded := uint16(0); encoded <= 300; encoded++ {
					wantErr := goDriver.ValidateWrite(reg, encoded, current)
					gotErr := profile.ValidateWrite(reg, encoded, current)
					if reg.ID == "charge_overvoltage" && wantErr == nil {
						continue
					}
					if (gotErr == nil) != (wantErr == nil) {
						t.Fatalf("srne/%s: %s = %d with %v: profile error %v, driver error %v",
							name, reg.ID, encoded, values, gotErr, wantErr)
					}
				}
			}
		}
	}
}

func TestSRNEWriteRuleMessages(t *testing.T) {
	profile, err := Open("srne/asp")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]uint16{"battery_low_soc_alarm": 20, "boost_charge_voltage": 136, "float_charge_voltage": 136}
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
