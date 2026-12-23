// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package metrics defines HelioDash's canonical metrics: vendor-neutral IDs with
// a fixed unit and sign convention. Drivers map their points to these IDs
// (registers.Register.Canonical), and the core, the web panel and automations
// read telemetry through them, so they work with any driver.
//
// Sign convention: a positive value means energy flows from the source into
// the home system. This matches Home Assistant.
//
//   - grid: positive when importing, negative when exporting;
//   - battery: positive when discharging, negative when charging;
//   - PV and load: never negative.
//
// AC and PV currents are RMS magnitudes; only the battery current is signed.
// Phases are numbered l1..l3 and PV strings pv1..pvN.
package metrics

import (
	"fmt"
	"sort"

	"github.com/gorbyo/heliodash/internal/registers"
)

// Canonical metric IDs used directly by the core.
const (
	BatterySOC         = "battery_soc"
	BatteryVoltage     = "battery_voltage"
	BatteryCurrent     = "battery_current"
	BatteryPower       = "battery_power"
	BatteryTemperature = "battery_temperature"

	// Battery management system metrics, reported by BMSes rather than
	// inverters.
	BatterySOH                   = "battery_soh"
	BatteryRemainingCapacity     = "battery_remaining_capacity"
	BatteryFullCapacity          = "battery_full_capacity"
	BatteryCycles                = "battery_cycles"
	BatteryCellVoltageMax        = "battery_cell_voltage_max"
	BatteryCellVoltageMin        = "battery_cell_voltage_min"
	BatteryChargeCurrentLimit    = "battery_charge_current_limit"
	BatteryDischargeCurrentLimit = "battery_discharge_current_limit"

	PVPower = "pv_power"

	GridPower     = "grid_power"
	GridVoltage   = "grid_voltage"
	GridCurrent   = "grid_current"
	GridFrequency = "grid_frequency"

	LoadPower         = "load_power"
	LoadCurrent       = "load_current"
	LoadApparentPower = "load_apparent_power"

	InverterVoltage   = "inverter_voltage"
	InverterFrequency = "inverter_frequency"

	PVEnergyToday         = "pv_energy_today"
	PVEnergyTotal         = "pv_energy_total"
	GridImportEnergyToday = "grid_import_energy_today"
	GridImportEnergyTotal = "grid_import_energy_total"
	GridExportEnergyToday = "grid_export_energy_today"
	GridExportEnergyTotal = "grid_export_energy_total"
	LoadEnergyToday       = "load_energy_today"
	LoadEnergyTotal       = "load_energy_total"
	// The energies of the month so far, of the system view only: the
	// totals less what they read when the month began.
	PVEnergyMonth           = "pv_energy_month"
	GridImportEnergyMonth   = "grid_import_energy_month"
	GridExportEnergyMonth   = "grid_export_energy_month"
	LoadEnergyMonth         = "load_energy_month"
	BatteryChargeEnergy     = "battery_charge_energy_total"
	BatteryDischargeEnergy  = "battery_discharge_energy_total"
	SystemEnergyLossesTotal = "system_energy_losses_total"
	SystemEfficiencyTotal   = "system_efficiency_total"

	// Battery runtime estimates of the system view; no device reports them.
	BatteryRuntime      = "battery_runtime"
	BatteryTimeToFull   = "battery_time_to_full"
	BatteryUsableEnergy = "battery_usable_energy"

	// Tariff values of the system view: the zone now, and the cost of the
	// grid import in the tariff's currency.
	TariffZone    = "tariff_zone"
	GridCostToday = "grid_cost_today"
	GridCostMonth = "grid_cost_month"

	// Whether the grid is there now, by the inverters' grid voltage (on or
	// off), and when that last changed.
	GridAvailable = "grid_available"
	GridChanged   = "grid_changed"
	// The planned outage schedule: whether the grid is scheduled off now,
	// and when the next or current outage starts and ends.
	OutageScheduled = "outage_scheduled"
	OutageStart     = "outage_start"
	OutageEnd       = "outage_end"
	// WeatherWarning is the most severe weather warning in force or within
	// a day, none without one.
	WeatherWarning = "weather_warning"
)

// MaxPhases and MaxPVStrings bound the numbered metrics.
const (
	MaxPhases    = 3
	MaxPVStrings = 4
)

// Phase returns the per-phase ID of a metric, such as grid_power_l1.
func Phase(id string, phase int) string { return fmt.Sprintf("%s_l%d", id, phase) }

// PVString returns the per-string ID of a PV metric, such as pv1_power for
// field "power".
func PVString(n int, field string) string { return fmt.Sprintf("pv%d_%s", n, field) }

// Spec describes one canonical metric.
type Spec struct {
	ID          string `json:"id"`
	Unit        string `json:"unit"`
	Description string `json:"description"`
}

var specs = buildSpecs()

func buildSpecs() map[string]Spec {
	list := []Spec{
		{BatterySOC, "%", "Battery state of charge"},
		{BatteryVoltage, "V", "Battery voltage"},
		{BatteryCurrent, "A", "Battery current; positive when discharging"},
		{BatteryPower, "W", "Battery power; positive when discharging"},
		{BatteryTemperature, "°C", "Battery temperature"},
		{BatterySOH, "%", "Battery state of health"},
		{BatteryRemainingCapacity, "Ah", "Battery remaining capacity"},
		{BatteryFullCapacity, "Ah", "Battery full-charge capacity"},
		{BatteryCycles, "", "Battery charge cycles"},
		{BatteryCellVoltageMax, "V", "Highest cell voltage"},
		{BatteryCellVoltageMin, "V", "Lowest cell voltage"},
		{BatteryChargeCurrentLimit, "A", "Charge current limit requested by the BMS"},
		{BatteryDischargeCurrentLimit, "A", "Discharge current limit requested by the BMS"},
		{PVPower, "W", "Total PV power"},
		{GridPower, "W", "Total grid power; positive when importing"},
		{GridVoltage, "V", "Grid voltage of a single-phase system"},
		{GridCurrent, "A", "Grid RMS current of a single-phase system"},
		{GridFrequency, "Hz", "Grid frequency"},
		{LoadPower, "W", "Total load power"},
		{LoadCurrent, "A", "Load RMS current of a single-phase system"},
		{LoadApparentPower, "VA", "Load apparent power of a single-phase system"},
		{InverterVoltage, "V", "Inverter output voltage"},
		{InverterFrequency, "Hz", "Inverter output frequency"},
		{PVEnergyToday, "kWh", "PV energy produced today"},
		{PVEnergyTotal, "kWh", "PV energy produced in total"},
		{GridImportEnergyToday, "kWh", "Energy imported from the grid today"},
		{GridImportEnergyTotal, "kWh", "Energy imported from the grid in total"},
		{GridExportEnergyToday, "kWh", "Energy exported to the grid today"},
		{GridExportEnergyTotal, "kWh", "Energy exported to the grid in total"},
		{LoadEnergyToday, "kWh", "Energy consumed by the load today"},
		{LoadEnergyTotal, "kWh", "Energy consumed by the load in total"},
		{PVEnergyMonth, "kWh", "PV energy produced this month"},
		{GridImportEnergyMonth, "kWh", "Energy imported from the grid this month"},
		{GridExportEnergyMonth, "kWh", "Energy exported to the grid this month"},
		{LoadEnergyMonth, "kWh", "Energy consumed by the load this month"},
		{BatteryChargeEnergy, "kWh", "Energy charged into the battery in total"},
		{BatteryDischargeEnergy, "kWh", "Energy discharged from the battery in total"},
		{SystemEnergyLossesTotal, "kWh", "PV plus import minus load plus export, in total"},
		{SystemEfficiencyTotal, "%", "Load plus export as a share of PV plus import, in total"},
		{BatteryRuntime, "min", "Estimated time the battery carries the load down to the reserve"},
		{BatteryTimeToFull, "min", "Estimated time until the battery is full, while it charges"},
		{BatteryUsableEnergy, "kWh", "Battery energy above the reserve"},
		{TariffZone, "", "Tariff zone now: day or night"},
		{GridCostToday, "", "Cost of the grid import today, in the tariff's currency"},
		{GridCostMonth, "", "Cost of the grid import this month, in the tariff's currency"},
		{GridAvailable, "", "Grid there now, by the inverters' grid voltage: on or off"},
		{GridChanged, "", "When the grid last came or went, ISO 8601"},
		{OutageScheduled, "", "Planned outage now by the schedule: on or off"},
		{OutageStart, "", "Start of the current or next planned outage, ISO 8601"},
		{OutageEnd, "", "End of the current or next planned outage, ISO 8601"},
		{WeatherWarning, "", "Most severe weather warning in force or within a day, none without one"},
	}
	for phase := 1; phase <= MaxPhases; phase++ {
		list = append(list,
			Spec{Phase(GridVoltage, phase), "V", fmt.Sprintf("Grid voltage of phase L%d", phase)},
			Spec{Phase(GridCurrent, phase), "A", fmt.Sprintf("Grid RMS current of phase L%d", phase)},
			Spec{Phase(GridPower, phase), "W", fmt.Sprintf("Grid power of phase L%d; positive when importing", phase)},
			Spec{Phase(LoadCurrent, phase), "A", fmt.Sprintf("Load RMS current of phase L%d", phase)},
			Spec{Phase(LoadPower, phase), "W", fmt.Sprintf("Load power of phase L%d", phase)},
			Spec{Phase(LoadApparentPower, phase), "VA", fmt.Sprintf("Load apparent power of phase L%d", phase)},
		)
	}
	for n := 1; n <= MaxPVStrings; n++ {
		list = append(list,
			Spec{PVString(n, "voltage"), "V", fmt.Sprintf("PV string %d voltage", n)},
			Spec{PVString(n, "current"), "A", fmt.Sprintf("PV string %d current", n)},
			Spec{PVString(n, "power"), "W", fmt.Sprintf("PV string %d power", n)},
		)
	}

	byID := make(map[string]Spec, len(list))
	for _, spec := range list {
		if _, dup := byID[spec.ID]; dup {
			panic("metrics: duplicate spec " + spec.ID)
		}
		byID[spec.ID] = spec
	}
	return byID
}

// Lookup returns the spec of a canonical metric.
func Lookup(id string) (Spec, bool) {
	spec, ok := specs[id]
	return spec, ok
}

// Specs lists every canonical metric, sorted by ID.
func Specs() []Spec {
	list := make([]Spec, 0, len(specs))
	for _, spec := range specs {
		list = append(list, spec)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list
}

// ValidateCatalog checks a driver catalog's canonical mapping: every mapped
// point names a known metric, uses its unit, and no metric is mapped twice.
func ValidateCatalog(catalog []registers.Register) error {
	owners := make(map[string]string)
	for _, reg := range catalog {
		if reg.Canonical == "" {
			continue
		}
		spec, ok := Lookup(reg.Canonical)
		if !ok {
			return fmt.Errorf("point %s maps to unknown metric %q", reg.ID, reg.Canonical)
		}
		if reg.Unit != spec.Unit {
			return fmt.Errorf("point %s uses unit %q, but metric %s uses %q", reg.ID, reg.Unit, spec.ID, spec.Unit)
		}
		if owner, dup := owners[reg.Canonical]; dup {
			return fmt.Errorf("metric %s is mapped by both %s and %s", reg.Canonical, owner, reg.ID)
		}
		owners[reg.Canonical] = reg.ID
	}
	return nil
}
