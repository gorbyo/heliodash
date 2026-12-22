// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only or commercial license (see LICENSE, NOTICE, COMMERCIAL.md).

package stormcharge

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

func deviceOf(profile string) DriverProvider {
	drv, err := modbusprofile.OpenDevice(profile)
	if err != nil {
		panic(err)
	}
	return func() driver.Driver { return drv }
}

var spiDriver = deviceOf("srne/asp_sh3")

type recordedWrite struct {
	id    string
	value any
}

type recordingWriter struct {
	mu        sync.Mutex
	writes    []recordedWrite
	failID    string
	failures  int
	readWords []uint16
	// single holds one-word registers by address, as the device has them;
	// writes by point ID update it. See singleDefaults.
	single map[uint16]uint16
}

// singleDefaults is what the device answers for one-word reads: BMS
// communication on (CAN), charger source priority PV Only.
var singleDefaults = map[uint16]uint16{0xE215: 2, 0xE20F: 3}

func (w *recordingWriter) word(address uint16) uint16 {
	if value, ok := w.single[address]; ok {
		return value
	}
	return singleDefaults[address]
}

func (w *recordingWriter) ReadHoldingWords(address, count uint16) ([]uint16, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if count == 1 {
		return []uint16{w.word(address)}, nil
	}
	if len(w.readWords) == 0 {
		return make([]uint16, count), nil
	}
	return append([]uint16(nil), w.readWords...), nil
}

func (w *recordingWriter) WriteHoldingWords(address uint16, values []uint16) error {
	id := fmt.Sprintf("0x%04X", address)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writes = append(w.writes, recordedWrite{id: id, value: append([]uint16(nil), values...)})
	if id == w.failID && w.failures > 0 {
		w.failures--
		return errTestWrite
	}
	return nil
}

func (w *recordingWriter) WriteRegister(id string, value any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writes = append(w.writes, recordedWrite{id: id, value: value})
	if id == w.failID && w.failures > 0 {
		w.failures--
		return errTestWrite
	}
	if reg, ok := registers.FindByID(spiDriver().Catalog(), id); ok && reg.Count == 1 {
		if raw, err := reg.EncodeWrite(value); err == nil {
			if w.single == nil {
				w.single = map[uint16]uint16{}
			}
			w.single[reg.Address] = raw
		}
	}
	return nil
}

var errTestWrite = &testError{"test write failure"}

type testError struct{ message string }

func (e *testError) Error() string { return e.message }

func TestStartAndCancelRestoresPreviousSettings(t *testing.T) {
	t.Parallel()

	runtimeState := readyState()
	previousSchedule := []uint16{0x0600, 0x0800, 0x1200, 0x1400, 0, 0, 0}
	writer := &recordingWriter{readWords: previousSchedule}
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), writer, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	now := time.Date(2026, time.July, 31, 12, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }

	settings := testSettings()
	if err := manager.Start(settings); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if status := manager.Status(settings); !status.Active || status.Phase != PhaseCharging {
		t.Fatalf("active status = %#v", status)
	}
	if err := manager.Cancel(); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}

	status := manager.Status(settings)
	if status.Active || status.Phase != PhaseCancelled || status.Reason != "manual_cancel" {
		t.Fatalf("cancelled status = %#v", status)
	}
	if status.Deadline != nil {
		t.Fatalf("cancelled deadline = %v, want nil", status.Deadline)
	}
	assertWriteIDs(t, writer.writes, []string{
		"battery_charge_cutoff_soc",
		"mains_charge_current_limit",
		"charger_source_priority",
		"0xE026",
		"0xE027",
		"0xE028",
		"0xE029",
		"0xE02A",
		"0xE02B",
		"0xE02C",
		"0xE02C",
		"0xE026",
		"0xE027",
		"0xE028",
		"0xE029",
		"0xE02A",
		"0xE02B",
		"charger_source_priority",
		"mains_charge_current_limit",
		"battery_charge_cutoff_soc",
	})
	if got := writer.writes[2].value; got != int64(2) {
		t.Fatalf("session charger source priority = %#v, want Hybrid (2)", got)
	}
	if got := writer.writes[17].value; got != int64(3) {
		t.Fatalf("restored charger source priority = %#v, want PV Only (3)", got)
	}
	if got := writer.writes[18].value; got != float64(10) {
		t.Fatalf("restored mains current = %#v, want 10", got)
	}
	if got := writer.writes[19].value; got != 100 {
		t.Fatalf("restored charge cutoff = %#v, want 100", got)
	}
	for index, want := range []uint16{1, 0x173B, 1, 0x173B, 1, 0x173B, 1} {
		if got := writer.writes[index+3].value; !reflect.DeepEqual(got, []uint16{want}) {
			t.Fatalf("storm schedule word %d = %#v, want %d", index, got, want)
		}
	}
	for index, want := range previousSchedule[:6] {
		if got := writer.writes[index+11].value; !reflect.DeepEqual(got, []uint16{want}) {
			t.Fatalf("restored schedule word %d = %#v, want %d", index, got, want)
		}
	}
}

func TestTargetReachedCompletesAndRestores(t *testing.T) {
	t.Parallel()

	runtimeState := readyState()
	writer := &recordingWriter{}
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), writer, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	manager.now = func() time.Time { return time.Date(2026, time.July, 31, 12, 0, 0, 0, time.UTC) }
	settings := testSettings()
	if err := manager.Start(settings); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	runtimeState.UpsertTelemetry([]registers.DecodedValue{numericValue("battery_soc", 96, "%")})

	manager.evaluate()
	status := manager.Status(settings)
	if status.Active || status.Phase != PhaseCompleted || status.Reason != "target_reached" {
		t.Fatalf("completed status = %#v", status)
	}
	session := manager.Session()
	if result, detail := session.Result(); result != ResultReached || detail != "" || session.EndSOC == nil || *session.EndSOC != 96 {
		t.Fatalf("session = %+v", session)
	}
	session.Reason = "fault_code_1_19"
	if result, detail := session.Result(); result != ResultFault || detail != "fault_code_1_19" {
		t.Errorf("fault = %s %s", result, detail)
	}
	// A restore that needed a second try ends the same way.
	if phase := finalPhaseForReason("target_voltage_reached"); phase != PhaseCompleted {
		t.Errorf("phase after the voltage goal = %s", phase)
	}
}

func TestTimeoutRestoresPreviousSettings(t *testing.T) {
	t.Parallel()

	runtimeState := readyState()
	writer := &recordingWriter{}
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), writer, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	now := time.Date(2026, time.July, 31, 12, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	settings := testSettings()
	if err := manager.Start(settings); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	now = now.Add(settings.Timeout.Duration + time.Second)
	manager.evaluate()
	status := manager.Status(settings)
	if status.Active || status.Phase != PhaseTimedOut || status.Reason != "timeout" {
		t.Fatalf("timed out status = %#v", status)
	}
	if got := len(writer.writes); got != 20 {
		t.Fatalf("write count = %d, want 20", got)
	}
}

func TestStartFailureRollsBackAppliedSettings(t *testing.T) {
	t.Parallel()

	runtimeState := readyState()
	writer := &recordingWriter{failID: "0xE026", failures: 1}
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), writer, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	manager.now = func() time.Time { return time.Date(2026, time.July, 31, 12, 0, 0, 0, time.UTC) }

	if err := manager.Start(testSettings()); err == nil {
		t.Fatal("Start() expected error")
	}
	status := manager.Status(testSettings())
	if status.Active || status.Phase != PhaseError {
		t.Fatalf("failed start status = %#v", status)
	}
	if len(writer.writes) < 12 {
		t.Fatalf("write count = %d, expected start writes plus rollback", len(writer.writes))
	}
}

func TestActiveSessionIsReappliedAfterRestart(t *testing.T) {
	t.Parallel()

	statePath := filepath.Join(t.TempDir(), "runtime.yaml")
	runtimeState := readyState()
	firstWriter := &recordingWriter{}
	first, err := New(statePath, firstWriter, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("first New() error = %v", err)
	}
	now := time.Date(2026, time.July, 31, 12, 0, 0, 0, time.UTC)
	first.now = func() time.Time { return now }
	if err := first.Start(testSettings()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	secondWriter := &recordingWriter{}
	second, err := New(statePath, secondWriter, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("second New() error = %v", err)
	}
	second.now = func() time.Time { return now.Add(time.Minute) }
	second.evaluate()

	if len(secondWriter.writes) != 10 {
		t.Fatalf("recovery write count = %d, want 10", len(secondWriter.writes))
	}
	if status := second.Status(testSettings()); !status.Active || status.Phase != PhaseCharging {
		t.Fatalf("recovered status = %#v", status)
	}
}

func TestRestartWaitsForInitialModbusConnection(t *testing.T) {
	t.Parallel()

	statePath := filepath.Join(t.TempDir(), "runtime.yaml")
	runtimeState := readyState()
	first, err := New(statePath, &recordingWriter{}, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("first New() error = %v", err)
	}
	now := time.Date(2026, time.July, 31, 12, 0, 0, 0, time.UTC)
	first.now = func() time.Time { return now }
	if err := first.Start(testSettings()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	runtimeState.SetServiceStatus("modbus", "starting", false, "", time.Time{})
	secondWriter := &recordingWriter{}
	second, err := New(statePath, secondWriter, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("second New() error = %v", err)
	}
	second.now = func() time.Time { return now.Add(time.Minute) }
	second.evaluate()
	if got := len(secondWriter.writes); got != 0 {
		t.Fatalf("writes before initial Modbus connection = %d, want 0", got)
	}
	if status := second.Status(testSettings()); !status.Active || status.Phase != PhaseCharging {
		t.Fatalf("waiting status = %#v", status)
	}

	runtimeState.SetServiceStatus("modbus", "connected", true, "", time.Now().UTC())
	second.evaluate()
	if got := len(secondWriter.writes); got != 10 {
		t.Fatalf("writes after initial Modbus connection = %d, want 10", got)
	}
	if status := second.Status(testSettings()); !status.Active || status.Phase != PhaseCharging {
		t.Fatalf("resumed status = %#v", status)
	}
}

func TestStartRejectsUnavailableGrid(t *testing.T) {
	t.Parallel()

	runtimeState := readyState()
	runtimeState.UpsertTelemetry([]registers.DecodedValue{numericValue("grid_voltage_phase_b", 0, "V")})
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), &recordingWriter{}, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := manager.Start(testSettings()); err == nil {
		t.Fatal("Start() expected grid validation error")
	}
}

func TestRestoreWaitsUntilModbusReconnects(t *testing.T) {
	t.Parallel()

	runtimeState := readyState()
	writer := &recordingWriter{}
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), writer, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	manager.now = func() time.Time { return time.Date(2026, time.July, 31, 12, 0, 0, 0, time.UTC) }
	if err := manager.Start(testSettings()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	runtimeState.SetServiceStatus("modbus", "error", false, "disconnected", time.Time{})
	manager.evaluate()
	manager.evaluate()
	if got := len(writer.writes); got != 10 {
		t.Fatalf("writes while Modbus disconnected = %d, want 10 initial writes", got)
	}
	if status := manager.Status(testSettings()); !status.Active || status.Phase != PhaseRestoring {
		t.Fatalf("disconnected status = %#v", status)
	}

	runtimeState.SetServiceStatus("modbus", "connected", true, "", time.Now().UTC())
	manager.evaluate()
	if got := len(writer.writes); got != 20 {
		t.Fatalf("writes after Modbus reconnect = %d, want 20", got)
	}
	if status := manager.Status(testSettings()); status.Active || status.Phase != PhaseError || status.Reason != "modbus_lost" {
		t.Fatalf("restored status = %#v", status)
	}
}

// savedRuntime is a recovery file of an SRNE session that was charging.
const savedRuntime = `version: 2
active: true
phase: charging
driver: srne
settings:
    target_soc: 95
    max_current_a: 50
    timeout: 12h0m0s
previous:
    battery_charge_cutoff_soc: 100
    mains_charge_current_a: 10
    timed_charge_schedule:
        - 1536
        - 2048
        - 4608
        - 5120
        - 0
        - 0
        - 0
started_at: 2026-07-31T12:00:00Z
deadline: 2026-08-01T00:00:00Z
updated_at: 2026-07-31T12:00:00Z
`

func writeRuntime(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runtime.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write runtime file: %v", err)
	}
	return path
}

// wantRestoreWrites lists the restore of an inactive schedule: disable first,
// then the six slots, then the current limit and the charge cut-off.
var wantRestoreWrites = []string{
	"0xE02C",
	"0xE026",
	"0xE027",
	"0xE028",
	"0xE029",
	"0xE02A",
	"0xE02B",
	"mains_charge_current_limit",
	"battery_charge_cutoff_soc",
}

func assertRestoredValues(t *testing.T, writes []recordedWrite) {
	t.Helper()
	assertWriteIDs(t, writes, wantRestoreWrites)
	for index, want := range []uint16{0, 0x0600, 0x0800, 0x1200, 0x1400, 0, 0} {
		if got := writes[index].value; !reflect.DeepEqual(got, []uint16{want}) {
			t.Fatalf("restored schedule write %d = %#v, want %d", index, got, want)
		}
	}
	if got := writes[7].value; got != float64(10) {
		t.Fatalf("restored mains current = %#v, want float64 10", got)
	}
	if got := writes[8].value; got != 100 {
		t.Fatalf("restored charge cutoff = %#v, want int 100", got)
	}
}

func TestRecoveryFileRestores(t *testing.T) {
	t.Parallel()

	writer := &recordingWriter{}
	manager, err := New(writeRuntime(t, savedRuntime), writer, readyState(), spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := manager.Cancel(); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	assertRestoredValues(t, writer.writes)
	if status := manager.Status(testSettings()); status.Active || status.Phase != PhaseCancelled {
		t.Fatalf("status after restore = %#v", status)
	}
}

func TestRestoreAfterRestartUsesPersistedPreviousSettings(t *testing.T) {
	t.Parallel()

	statePath := filepath.Join(t.TempDir(), "runtime.yaml")
	runtimeState := readyState()
	first, err := New(statePath, &recordingWriter{readWords: []uint16{0x0600, 0x0800, 0x1200, 0x1400, 0, 0, 0}}, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("first New() error = %v", err)
	}
	if err := first.Start(testSettings()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read runtime file: %v", err)
	}
	if !strings.Contains(string(data), "driver: modbus") {
		t.Fatalf("runtime file does not record the driver:\n%s", data)
	}

	writer := &recordingWriter{}
	second, err := New(statePath, writer, runtimeState, spiDriver)
	if err != nil {
		t.Fatalf("second New() error = %v", err)
	}
	if err := second.Cancel(); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	assertRestoredValues(t, writer.writes)
}

func TestSessionOfAnotherDriverIsNotTouched(t *testing.T) {
	t.Parallel()

	content := strings.Replace(savedRuntime, "driver: srne\n", "driver: victron\n", 1)
	writer := &recordingWriter{}
	manager, err := New(writeRuntime(t, content), writer, readyState(), spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	manager.evaluate()
	if err := manager.Cancel(); err == nil || !strings.Contains(err.Error(), "victron") {
		t.Fatalf("Cancel() error = %v, want one naming the session's driver", err)
	}
	if len(writer.writes) != 0 {
		t.Fatalf("writes = %#v, want none", writer.writes)
	}
	status := manager.Status(testSettings())
	if !status.Active || !strings.Contains(status.LastError, "victron") {
		t.Fatalf("status = %#v, want an active session with the driver mismatch error", status)
	}
}

func TestStartRequiresStormChargeFeature(t *testing.T) {
	t.Parallel()

	writer := &recordingWriter{}
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), writer, readyState(), deviceOf("eastron/sdm120"))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := manager.Start(testSettings()); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("Start() error = %v, want a not supported error", err)
	}
	if len(writer.writes) != 0 {
		t.Fatalf("writes = %#v, want none", writer.writes)
	}
}

// A session cannot be restored through a profile without grid_charge, which
// does not say what to write back; it is reported and nothing is written.
// The meter stands for such a profile.
func TestSessionNeedsAProfileWithGridCharge(t *testing.T) {
	t.Parallel()

	writer := &recordingWriter{}
	manager, err := New(writeRuntime(t, savedRuntime), writer, readyState(), deviceOf("eastron/sdm120"))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := manager.Cancel(); err == nil || !strings.Contains(err.Error(), "cannot restore") {
		t.Fatalf("Cancel() error = %v, want a cannot restore error", err)
	}
	if len(writer.writes) != 0 {
		t.Fatalf("writes = %#v, want none", writer.writes)
	}
}

// A session the srne driver started before v0.7.0 is restored through the
// srne/asp_sh3 profile, which keeps its state.
func TestSessionOfTheSRNEDriverRestores(t *testing.T) {
	t.Parallel()

	if !strings.Contains(savedRuntime, "driver: srne\n") {
		t.Fatal("the saved runtime should name the srne driver")
	}
	writer := &recordingWriter{}
	manager, err := New(writeRuntime(t, savedRuntime), writer, readyState(), spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := manager.Cancel(); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	assertRestoredValues(t, writer.writes)
}

func TestMissingPreviousValueIsNotWrittenAsZero(t *testing.T) {
	t.Parallel()

	content := strings.Replace(savedRuntime, "    mains_charge_current_a: 10\n", "", 1)
	writer := &recordingWriter{}
	manager, err := New(writeRuntime(t, content), writer, readyState(), spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := manager.Cancel(); err == nil || !strings.Contains(err.Error(), "mains_charge_current_a is missing") {
		t.Fatalf("Cancel() error = %v, want a missing value error", err)
	}
	for _, write := range writer.writes {
		if write.id == "mains_charge_current_limit" {
			t.Fatalf("missing previous current was written as %#v", write.value)
		}
	}
	if status := manager.Status(testSettings()); !status.Active || status.Phase != PhaseRestoring {
		t.Fatalf("status = %#v, want an active session still restoring", status)
	}
}

func TestIsManagedPointUsesDriver(t *testing.T) {
	t.Parallel()

	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), &recordingWriter{}, readyState(), spiDriver)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if !manager.IsManagedPoint("mains_charge_current_limit") || manager.IsManagedPoint("output_source_priority") {
		t.Fatal("IsManagedPoint() does not match the SRNE managed points")
	}
}

func readyState() *state.Store {
	runtimeState := state.New()
	runtimeState.SetServiceStatus("modbus", "connected", true, "", time.Now().UTC())
	runtimeState.UpsertTelemetry([]registers.DecodedValue{
		numericValue("battery_soc", 80, "%"),
		numericValue("battery_voltage", 53.2, "V"),
		numericValue("maximum_charge_current", 150, "A"),
		numericValue("battery_charge_cutoff_soc", 100, "%"),
		numericValue("mains_charge_current_limit", 10, "A"),
		rawValue("charger_source_priority", 3, "PV Only"),
		rawValue("bms_communication_enable", 2, "CAN BMS"),
		numericValue("boost_charge_voltage", 56, "V"),
		rawValue("output_source_priority", 2, "Solar, Battery, Utility"),
		numericValue("grid_voltage_phase_a", 234, "V"),
		numericValue("grid_voltage_phase_b", 233, "V"),
		numericValue("grid_voltage_phase_c", 235, "V"),
		numericValue("grid_frequency", 50, "Hz"),
		rawValue("fault_code_1", 0, "0"),
		rawValue("fault_code_2", 0, "0"),
	})
	return runtimeState
}

// numericValue builds a decoded value with the canonical metric the SRNE
// driver gives the point, as decoding does.
func numericValue(id string, value float64, unit string) registers.DecodedValue {
	canonical := ""
	if reg, ok := registers.FindByID(spiDriver().Catalog(), id); ok {
		canonical = reg.Canonical
	}
	return registers.DecodedValue{
		ID: id, Canonical: canonical, Value: value, Raw: int64(value), Rendered: strconvFloat(value), Unit: unit,
	}
}

func rawValue(id string, raw int64, rendered string) registers.DecodedValue {
	return registers.DecodedValue{ID: id, Value: rendered, Raw: raw, Rendered: rendered}
}

func strconvFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func testSettings() Settings {
	return Settings{
		TargetSOC:   95,
		MaxCurrentA: 50,
		Timeout:     config.Duration{Duration: 12 * time.Hour},
	}
}

func assertWriteIDs(t *testing.T, writes []recordedWrite, want []string) {
	t.Helper()
	if len(writes) != len(want) {
		t.Fatalf("write count = %d, want %d: %#v", len(writes), len(want), writes)
	}
	for index, id := range want {
		if writes[index].id != id {
			t.Fatalf("write[%d] = %q, want %q", index, writes[index].id, id)
		}
	}
}

// TestStatusKeepsStartSOC checks that a session keeps the SOC it started at,
// across a restart, for the panel's progress, and gives the time left in
// seconds.
func TestStatusKeepsStartSOC(t *testing.T) {
	t.Parallel()

	statePath := filepath.Join(t.TempDir(), "runtime.yaml")
	runtimeState := readyState()
	first, err := New(statePath, &recordingWriter{}, runtimeState, spiDriver)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	first.now = func() time.Time { return now }
	if err := first.Start(testSettings()); err != nil {
		t.Fatal(err)
	}
	runtimeState.UpsertTelemetry([]registers.DecodedValue{numericValue("battery_soc", 85, "%")})

	second, err := New(statePath, &recordingWriter{}, runtimeState, spiDriver)
	if err != nil {
		t.Fatal(err)
	}
	second.now = func() time.Time { return now.Add(time.Minute + 30*time.Second) }
	status := second.Status(testSettings())
	if status.StartSOC != 80 || status.CurrentSOC != 85 {
		t.Errorf("start SOC %v, current %v; want 80 and 85", status.StartSOC, status.CurrentSOC)
	}
	want := int((testSettings().Timeout.Duration - 90*time.Second) / time.Second)
	if status.RemainingSeconds != want {
		t.Errorf("remaining %d s, want %d", status.RemainingSeconds, want)
	}
}

// TestVoltageGoalWithoutBMS follows a session without BMS communication: it
// starts although the SOC is above the target, ignores the SOC, and stops
// only once the battery has held the boost voltage, less the margin, for the
// hold time; a dip below starts the hold again.
func TestVoltageGoalWithoutBMS(t *testing.T) {
	t.Parallel()

	runtimeState := readyState()
	runtimeState.UpsertTelemetry([]registers.DecodedValue{
		rawValue("bms_communication_enable", 0, "Disabled"),
		numericValue("battery_soc", 97, "%"),
		numericValue("battery_voltage", 53.0, "V"),
	})
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), &recordingWriter{}, runtimeState, spiDriver)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	if err := manager.Start(testSettings()); err != nil {
		t.Fatalf("Start() with SOC above the target and no BMS: %v", err)
	}
	status := manager.Status(testSettings())
	if status.TargetVoltage != 56 || status.VoltageHoldSeconds != 300 || status.VoltageHeldSeconds != 0 {
		t.Fatalf("status target %v V, hold %d s, held %d s; want 56, 300, 0", status.TargetVoltage, status.VoltageHoldSeconds, status.VoltageHeldSeconds)
	}

	step := func(volts float64, after time.Duration) {
		t.Helper()
		now = now.Add(after)
		runtimeState.UpsertTelemetry([]registers.DecodedValue{numericValue("battery_voltage", volts, "V")})
		manager.evaluate()
	}
	step(55.8, time.Minute) // at the goal less the 0.2 V margin: hold starts
	step(55.9, 4*time.Minute)
	if !manager.IsActive() {
		t.Fatal("stopped before the hold time")
	}
	step(55.7, 30*time.Second) // a dip below starts the hold again
	step(55.9, 30*time.Second)
	step(56.0, 4*time.Minute+50*time.Second)
	if !manager.IsActive() {
		t.Fatal("stopped although the hold restarted after the dip")
	}
	if held := manager.Status(testSettings()).VoltageHeldSeconds; held != 290 {
		t.Errorf("held %d s, want 290", held)
	}
	step(56.0, 10*time.Second)
	status = manager.Status(testSettings())
	if status.Active || status.Phase != PhaseCompleted || status.Reason != "target_voltage_reached" {
		t.Fatalf("status = %s %s active %t, want completed by voltage", status.Phase, status.Reason, status.Active)
	}
}

// TestSOCGoalWithBMS checks that with BMS communication a session still
// stops at the target SOC and reports no voltage goal.
func TestSOCGoalWithBMS(t *testing.T) {
	t.Parallel()

	runtimeState := readyState()
	manager, err := New(filepath.Join(t.TempDir(), "runtime.yaml"), &recordingWriter{}, runtimeState, spiDriver)
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(testSettings()); err != nil {
		t.Fatal(err)
	}
	if v := manager.Status(testSettings()).TargetVoltage; v != 0 {
		t.Errorf("target voltage %v with BMS, want none", v)
	}
	runtimeState.UpsertTelemetry([]registers.DecodedValue{numericValue("battery_voltage", 57, "V")})
	manager.evaluate()
	if !manager.IsActive() {
		t.Fatal("a session with BMS stopped at a voltage")
	}
	runtimeState.UpsertTelemetry([]registers.DecodedValue{numericValue("battery_soc", float64(testSettings().TargetSOC), "%")})
	manager.evaluate()
	if status := manager.Status(testSettings()); status.Active || status.Reason != "target_reached" {
		t.Fatalf("status %s active %t, want completed at the target SOC", status.Reason, status.Active)
	}
}
