// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only or commercial license (see LICENSE, NOTICE, COMMERCIAL.md).

package modbusprofile

import (
	"strconv"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

// testStore is a store with the deriver of an SRNE profile; it fills in the
// canonical metric of each upserted value, as decoding does.
type testStore struct {
	*state.Store
	catalog []registers.Register
}

func newStore(t *testing.T, profile string) testStore {
	t.Helper()
	drv := mustDriver(t, profile)
	store := state.New()
	store.SetDeriver(driver.NewDeriver(drv))
	return testStore{store, drv.Catalog()}
}

func (s testStore) UpsertTelemetry(values []registers.DecodedValue) {
	for index := range values {
		reg, _ := registers.FindByID(s.catalog, values[index].ID)
		values[index].Canonical = reg.Canonical
	}
	s.Store.UpsertTelemetry(values)
}

func TestSnapshotIncludesDerivedEnergyMetrics(t *testing.T) {
	t.Parallel()

	// The ASP SH3 takes the grid import from 0xF048 alone; the ASP adds the
	// battery charged from the grid, see TestASPGridImportAddsBatteryGridCharge.
	store := newStore(t, ProfileASPSH3)
	now := time.Unix(1711929600, 0).UTC()
	store.UpsertTelemetry([]registers.DecodedValue{
		{
			ID:        "total_energy_import",
			Address:   0xF048,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "kWh",
			Value:     200.0,
			Rendered:  "200.0",
			UpdatedAt: now,
		},
		{
			ID:        "total_load_consumption",
			Address:   0xF03A,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "kWh",
			Value:     850.0,
			Rendered:  "850.0",
			UpdatedAt: now,
		},
		{
			ID:        "total_production",
			Address:   0xF034,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "kWh",
			Value:     800.0,
			Rendered:  "800.0",
			UpdatedAt: now,
		},
		{
			ID:        "total_energy_export",
			Address:   0xF032,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "kWh",
			Value:     50.0,
			Rendered:  "50.0",
			UpdatedAt: now,
		},
	})

	snapshot := store.Snapshot()

	values := make(map[string]registers.DecodedValue, len(snapshot.Telemetry))
	for _, value := range snapshot.Telemetry {
		values[value.ID] = value
	}

	losses, ok := values["system_energy_losses_total"]
	if !ok {
		t.Fatal("system_energy_losses_total not found")
	}
	if got, ok := losses.Value.(float64); !ok || got != 100.0 {
		t.Fatalf("unexpected losses value: %#v", losses.Value)
	}
	if losses.Rendered != "100.0" {
		t.Fatalf("unexpected losses rendered value: %q", losses.Rendered)
	}
	if !losses.Synthetic {
		t.Fatal("system_energy_losses_total should be marked synthetic")
	}

	efficiency, ok := values["system_energy_efficiency_total"]
	if !ok {
		t.Fatal("system_energy_efficiency_total not found")
	}
	if got, ok := efficiency.Value.(float64); !ok || got != 90.0 {
		t.Fatalf("unexpected efficiency value: %#v", efficiency.Value)
	}
	if efficiency.Rendered != "90.0" {
		t.Fatalf("unexpected efficiency rendered value: %q", efficiency.Rendered)
	}
	if !efficiency.Synthetic {
		t.Fatal("system_energy_efficiency_total should be marked synthetic")
	}
	if values["total_energy_import"].Synthetic {
		t.Fatal("physical Modbus telemetry should not be marked synthetic")
	}
}

func TestSnapshotIncludesBatteryEnergyEstimates(t *testing.T) {
	t.Parallel()

	// The ASP profile reads the inverter's kWh counters instead; the
	// three-phase profiles keep the estimates.
	store := newStore(t, ProfileASPSH3)
	now := time.Unix(1711929600, 0).UTC()
	store.UpsertTelemetry([]registers.DecodedValue{
		{
			ID:        "battery_type",
			Address:   0xE004,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "config",
			Raw:       6,
			Value:     "LFP x16",
			Rendered:  "LFP x16",
			UpdatedAt: now,
		},
		{
			ID:        "total_battery_charge_ah",
			Address:   0xF034,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "Ah",
			Value:     8758.0,
			Rendered:  "8758",
			UpdatedAt: now,
		},
		{
			ID:        "total_battery_discharge_ah",
			Address:   0xF036,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "Ah",
			Value:     3585.0,
			Rendered:  "3585",
			UpdatedAt: now,
		},
	})

	snapshot := store.Snapshot()
	values := make(map[string]registers.DecodedValue, len(snapshot.Telemetry))
	for _, value := range snapshot.Telemetry {
		values[value.ID] = value
	}

	charged, ok := values["battery_charge_energy_total_estimate"]
	if !ok {
		t.Fatal("battery_charge_energy_total_estimate not found")
	}
	if got, ok := charged.Value.(float64); !ok || got != 448.4 {
		t.Fatalf("unexpected charged value: %#v", charged.Value)
	}
	if charged.DeviceClass != "energy" || charged.StateClass != "total_increasing" || charged.Unit != "kWh" {
		t.Fatalf("unexpected charged metadata: %#v", charged)
	}

	discharged, ok := values["battery_discharge_energy_total_estimate"]
	if !ok {
		t.Fatal("battery_discharge_energy_total_estimate not found")
	}
	if got, ok := discharged.Value.(float64); !ok || got != 183.6 {
		t.Fatalf("unexpected discharged value: %#v", discharged.Value)
	}
	if discharged.DeviceClass != "energy" || discharged.StateClass != "total_increasing" || discharged.Unit != "kWh" {
		t.Fatalf("unexpected discharged metadata: %#v", discharged)
	}
}

func TestSnapshotSkipsBatteryEnergyEstimatesWithoutNominalVoltage(t *testing.T) {
	t.Parallel()

	store := newStore(t, ProfileASP)
	store.UpsertTelemetry([]registers.DecodedValue{
		{
			ID:        "battery_type",
			Value:     "GEL",
			Rendered:  "GEL",
			UpdatedAt: time.Unix(1711929600, 0).UTC(),
		},
		{
			ID:        "total_battery_charge_ah",
			Value:     1000.0,
			Rendered:  "1000",
			UpdatedAt: time.Unix(1711929600, 0).UTC(),
		},
	})

	snapshot := store.Snapshot()
	for _, value := range snapshot.Telemetry {
		if value.ID == "battery_charge_energy_total_estimate" || value.ID == "battery_discharge_energy_total_estimate" {
			t.Fatalf("unexpected battery energy estimate %s", value.ID)
		}
	}
}

func TestSnapshotSkipsDerivedMetricsWithoutTotals(t *testing.T) {
	t.Parallel()

	store := newStore(t, ProfileASP)
	store.UpsertTelemetry([]registers.DecodedValue{
		{
			ID:        "today_energy_import",
			Address:   0xF03D,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "kWh",
			Value:     0.9,
			Rendered:  "0.9",
			UpdatedAt: time.Unix(1711929600, 0).UTC(),
		},
	})

	snapshot := store.Snapshot()
	for _, value := range snapshot.Telemetry {
		if value.ID == "system_energy_losses_total" || value.ID == "system_energy_efficiency_total" {
			t.Fatalf("unexpected derived metric %s", value.ID)
		}
	}
}

func TestSnapshotIncludesThreePhasePowerSums(t *testing.T) {
	t.Parallel()

	store := newStore(t, ProfileASPSH3)
	now := time.Unix(1711929600, 0).UTC()
	store.UpsertTelemetry([]registers.DecodedValue{
		{ID: "pv1_power", Address: 0x0109, Group: registers.GroupFast, Component: "sensor", Entity: "diagnostic", Unit: "W", Value: int64(2873), Rendered: "2873", UpdatedAt: now},
		{ID: "pv2_power", Address: 0x0111, Group: registers.GroupFast, Component: "sensor", Entity: "diagnostic", Unit: "W", Value: int64(0), Rendered: "0", UpdatedAt: now},
		{ID: "load_power_phase_a", Address: 0x021B, Group: registers.GroupFast, Component: "sensor", Entity: "diagnostic", Unit: "W", Value: int64(6), Rendered: "6", UpdatedAt: now},
		{ID: "load_power_phase_b", Address: 0x0232, Group: registers.GroupFast, Component: "sensor", Entity: "diagnostic", Unit: "W", Value: int64(344), Rendered: "344", UpdatedAt: now},
		{ID: "load_power_phase_c", Address: 0x0233, Group: registers.GroupFast, Component: "sensor", Entity: "diagnostic", Unit: "W", Value: int64(581), Rendered: "581", UpdatedAt: now},
		{ID: "grid_power_phase_a", Address: 0x023A, Group: registers.GroupFast, Component: "sensor", Entity: "diagnostic", Unit: "W", Value: int64(0), Rendered: "0", UpdatedAt: now},
		{ID: "grid_power_phase_b", Address: 0x023B, Group: registers.GroupFast, Component: "sensor", Entity: "diagnostic", Unit: "W", Value: int64(10), Rendered: "10", UpdatedAt: now},
		{ID: "grid_power_phase_c", Address: 0x023C, Group: registers.GroupFast, Component: "sensor", Entity: "diagnostic", Unit: "W", Value: int64(20), Rendered: "20", UpdatedAt: now},
	})

	snapshot := store.Snapshot()
	values := make(map[string]registers.DecodedValue, len(snapshot.Telemetry))
	for _, value := range snapshot.Telemetry {
		values[value.ID] = value
	}

	assertPowerValue(t, values["pv_power"], 2873)
	assertPowerValue(t, values["load_power"], 931)
	assertPowerValue(t, values["grid_power"], 30)
}

func assertPowerValue(t *testing.T, value registers.DecodedValue, want int64) {
	t.Helper()
	got, ok := value.Value.(int64)
	if !ok || got != want {
		t.Fatalf("%s value = %#v, want %d", value.ID, value.Value, want)
	}
	if value.Rendered != strconv.FormatInt(want, 10) {
		t.Fatalf("%s rendered = %q, want %d", value.ID, value.Rendered, want)
	}
}

func TestSnapshotIncludesLastSourceSwitchEvents(t *testing.T) {
	t.Parallel()

	store := newStore(t, ProfileASP)
	batteryAt := time.Unix(1711929000, 0).UTC()
	gridAt := batteryAt.Add(15 * time.Minute)

	store.UpsertTelemetry([]registers.DecodedValue{
		{
			ID:        "battery_soc",
			Address:   0x0100,
			Group:     registers.GroupFast,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "%",
			Value:     36.0,
			Rendered:  "36",
			UpdatedAt: batteryAt.Add(-5 * time.Minute),
		},
		{
			ID:        "machine_state",
			Address:   0x0210,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Value:     "AC Power Operation",
			Rendered:  "AC Power Operation",
			UpdatedAt: batteryAt.Add(-5 * time.Minute),
		},
	})

	store.UpsertTelemetry([]registers.DecodedValue{
		{
			ID:        "battery_soc",
			Address:   0x0100,
			Group:     registers.GroupFast,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "%",
			Value:     35.0,
			Rendered:  "35",
			UpdatedAt: batteryAt,
		},
		{
			ID:        "machine_state",
			Address:   0x0210,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Value:     "Inverter Operation",
			Rendered:  "Inverter Operation",
			UpdatedAt: batteryAt,
		},
	})

	store.UpsertTelemetry([]registers.DecodedValue{
		{
			ID:        "battery_soc",
			Address:   0x0100,
			Group:     registers.GroupFast,
			Component: "sensor",
			Entity:    "diagnostic",
			Unit:      "%",
			Value:     25.0,
			Rendered:  "25",
			UpdatedAt: gridAt,
		},
		{
			ID:        "machine_state",
			Address:   0x0210,
			Group:     registers.GroupSlow,
			Component: "sensor",
			Entity:    "diagnostic",
			Value:     "AC Power Operation",
			Rendered:  "AC Power Operation",
			UpdatedAt: gridAt,
		},
	})

	snapshot := store.Snapshot()
	values := make(map[string]registers.DecodedValue, len(snapshot.Telemetry))
	for _, value := range snapshot.Telemetry {
		values[value.ID] = value
	}

	lastGridAt, ok := values["last_switch_to_grid_at"]
	if !ok {
		t.Fatal("last_switch_to_grid_at not found")
	}
	if got, ok := lastGridAt.Value.(string); !ok || got != gridAt.Format(time.RFC3339) {
		t.Fatalf("unexpected last_switch_to_grid_at value: %#v", lastGridAt.Value)
	}

	lastGridSOC, ok := values["last_switch_to_grid_soc"]
	if !ok {
		t.Fatal("last_switch_to_grid_soc not found")
	}
	if got, ok := lastGridSOC.Float(); !ok || got != 25 {
		t.Fatalf("unexpected last_switch_to_grid_soc value: %#v (%T)", lastGridSOC.Value, lastGridSOC.Value)
	}

	lastBatteryAt, ok := values["last_switch_to_battery_at"]
	if !ok {
		t.Fatal("last_switch_to_battery_at not found")
	}
	if got, ok := lastBatteryAt.Value.(string); !ok || got != batteryAt.Format(time.RFC3339) {
		t.Fatalf("unexpected last_switch_to_battery_at value: %#v", lastBatteryAt.Value)
	}

	lastBatterySOC, ok := values["last_switch_to_battery_soc"]
	if !ok {
		t.Fatal("last_switch_to_battery_soc not found")
	}
	if got, ok := lastBatterySOC.Float(); !ok || got != 35 {
		t.Fatalf("unexpected last_switch_to_battery_soc value: %#v", lastBatterySOC.Value)
	}
}

func energyValue(id string, kWh float64, at time.Time) registers.DecodedValue {
	return registers.DecodedValue{
		ID:        id,
		Group:     registers.GroupSlow,
		Component: "sensor",
		Unit:      "kWh",
		Value:     kWh,
		Rendered:  strconv.FormatFloat(kWh, 'f', 1, 64),
		UpdatedAt: at,
	}
}

// Live counters of the ASP main unit on 2026-12-14: 0xF048 counts only the
// load supplied from the grid, 0xF054 the battery charged from it.
func TestASPGridImportAddsBatteryGridCharge(t *testing.T) {
	t.Parallel()

	store := newStore(t, ProfileASP)
	now := time.Unix(1711929600, 0).UTC()
	store.UpsertTelemetry([]registers.DecodedValue{
		energyValue("today_energy_import", 0.1, now),
		energyValue("today_battery_grid_charge_energy", 38.4, now),
		energyValue("total_energy_import", 1352.3, now),
		energyValue("total_battery_grid_charge_energy", 1190.2, now),
		energyValue("total_production", 5620.1, now),
		energyValue("total_load_consumption", 8105.6, now),
		energyValue("total_energy_export", 0, now),
	})

	snapshot := store.Snapshot()
	for id, want := range map[string]string{
		"today_grid_import_energy": "38.5",
		"total_grid_import_energy": "2542.5",
		// (5620.1 + 2542.5) - 8105.6; with the load-only import it was
		// -1133.2 kWh, an efficiency of 116 %.
		"system_energy_losses_total":     "57.0",
		"system_energy_efficiency_total": "99.3",
	} {
		value, ok := snapshot.Value(id)
		if !ok || value.Rendered != want {
			t.Errorf("%s = %q (found %t), want %q", id, value.Rendered, ok, want)
		}
	}
	if value, _ := snapshot.Canonical(metrics.GridImportEnergyTotal); value.ID != "total_grid_import_energy" {
		t.Errorf("grid_import_energy_total comes from %q, want total_grid_import_energy", value.ID)
	}
	if value, _ := snapshot.Canonical(metrics.GridImportEnergyToday); value.ID != "today_grid_import_energy" {
		t.Errorf("grid_import_energy_today comes from %q, want today_grid_import_energy", value.ID)
	}

	// Without the battery counter there is no grid import, rather than the
	// load-only one.
	partial := newStore(t, ProfileASP)
	partial.UpsertTelemetry([]registers.DecodedValue{energyValue("total_energy_import", 1352.3, now)})
	if value, ok := partial.Snapshot().Value("total_grid_import_energy"); ok {
		t.Errorf("total_grid_import_energy = %q without the battery counter", value.Rendered)
	}
}

func TestBatteryPowerIsDerivedOnEveryProfile(t *testing.T) {
	t.Parallel()

	for _, profile := range []string{ProfileASP, ProfileASPSH3, ProfileHESPSH3} {
		store := newStore(t, profile)
		now := time.Unix(1711929600, 0).UTC()
		// Charging: SRNE reports the battery current negative.
		store.UpsertTelemetry([]registers.DecodedValue{
			{ID: "battery_voltage", Unit: "V", Value: 52.2, Rendered: "52.2", UpdatedAt: now},
			{ID: "battery_current", Unit: "A", Value: -2.6, Rendered: "-2.6", UpdatedAt: now},
		})
		value, ok := store.Snapshot().Canonical(metrics.BatteryPower)
		if !ok {
			t.Fatalf("%s: battery_power was not derived", profile)
		}
		if value.ID != "battery_power" || value.Rendered != "-136" || value.Unit != "W" {
			t.Fatalf("%s: battery_power = %s %q %s, want -136 W", profile, value.ID, value.Rendered, value.Unit)
		}
	}
}

func TestClockDriftComparesTheClockWithItsRead(t *testing.T) {
	t.Parallel()

	for _, profile := range []string{ProfileASP, ProfileASPSH3, ProfileHESPSH3} {
		store := newStore(t, profile)
		readAt := time.Date(2026, 12, 18, 21, 0, 0, 0, time.Local)
		// The inverter clock runs 90 s ahead.
		clock := readAt.Add(90 * time.Second).Format("2006-01-02 15:04:05")
		store.UpsertTelemetry([]registers.DecodedValue{
			{ID: "inverter_clock", Value: clock, Rendered: clock, UpdatedAt: readAt.UTC()},
		})
		value, ok := store.Snapshot().Value("inverter_clock_drift")
		if !ok {
			t.Fatalf("%s: inverter_clock_drift was not derived", profile)
		}
		if value.Rendered != "90" || value.Unit != "s" {
			t.Fatalf("%s: inverter_clock_drift = %q %s, want 90 s", profile, value.Rendered, value.Unit)
		}
	}

	// An invalid clock gives no drift.
	store := newStore(t, ProfileASP)
	store.UpsertTelemetry([]registers.DecodedValue{
		{ID: "inverter_clock", Rendered: "invalid raw clock (2000-0-0 0:0:0)", UpdatedAt: time.Now().UTC()},
	})
	if value, ok := store.Snapshot().Value("inverter_clock_drift"); ok {
		t.Fatalf("drift of an invalid clock = %q, want none", value.Rendered)
	}
}
