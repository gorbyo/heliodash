package srne

import (
	"github.com/gorbyo/solargo/internal/metrics"
	"github.com/gorbyo/solargo/internal/registers"
)

// canonicalPoints maps SRNE point IDs to canonical metrics. Every mapped point
// already matches the metric's unit and sign: SRNE reports battery current as
// positive while discharging (confirmed on an SPI H3P, see
// docs/SPI_H3P_OPERATION.md) and grid power as positive while importing.
var canonicalPoints = map[string]string{
	"battery_soc":         metrics.BatterySOC,
	"battery_voltage":     metrics.BatteryVoltage,
	"battery_current":     metrics.BatteryCurrent,
	"battery_temperature": metrics.BatteryTemperature,

	// Single-phase models have one PV input.
	"pv_voltage": metrics.PVString(1, "voltage"),
	"pv_current": metrics.PVString(1, "current"),
	"pv_power":   metrics.PVPower,

	"pv1_voltage": metrics.PVString(1, "voltage"),
	"pv1_current": metrics.PVString(1, "current"),
	"pv1_power":   metrics.PVString(1, "power"),
	"pv2_voltage": metrics.PVString(2, "voltage"),
	"pv2_current": metrics.PVString(2, "current"),
	"pv2_power":   metrics.PVString(2, "power"),

	"grid_power":     metrics.GridPower,
	"grid_voltage":   metrics.GridVoltage,
	"grid_current":   metrics.GridCurrent,
	"grid_frequency": metrics.GridFrequency,

	"load_power":          metrics.LoadPower,
	"load_current":        metrics.LoadCurrent,
	"load_apparent_power": metrics.LoadApparentPower,

	"inverter_voltage":   metrics.InverterVoltage,
	"inverter_frequency": metrics.InverterFrequency,

	"today_production":       metrics.PVEnergyToday,
	"total_production":       metrics.PVEnergyTotal,
	"today_energy_import":    metrics.GridImportEnergyToday,
	"total_energy_import":    metrics.GridImportEnergyTotal,
	"today_energy_export":    metrics.GridExportEnergyToday,
	"total_energy_export":    metrics.GridExportEnergyTotal,
	"today_load_consumption": metrics.LoadEnergyToday,
	"total_load_consumption": metrics.LoadEnergyTotal,

	// The ASP profile reads the inverter's own battery kWh counters; the
	// other profiles estimate them from the amp-hour counters.
	"total_battery_charge_energy":             metrics.BatteryChargeEnergy,
	"total_battery_discharge_energy":          metrics.BatteryDischargeEnergy,
	"battery_charge_energy_total_estimate":    metrics.BatteryChargeEnergy,
	"battery_discharge_energy_total_estimate": metrics.BatteryDischargeEnergy,
	"system_energy_losses_total":              metrics.SystemEnergyLossesTotal,
	"system_energy_efficiency_total":          metrics.SystemEfficiencyTotal,
}

func init() {
	for phase, suffix := range []string{"a", "b", "c"} {
		l := phase + 1
		canonicalPoints["grid_voltage_phase_"+suffix] = metrics.Phase(metrics.GridVoltage, l)
		canonicalPoints["grid_current_phase_"+suffix] = metrics.Phase(metrics.GridCurrent, l)
		canonicalPoints["grid_power_phase_"+suffix] = metrics.Phase(metrics.GridPower, l)
		canonicalPoints["load_current_phase_"+suffix] = metrics.Phase(metrics.LoadCurrent, l)
		canonicalPoints["load_power_phase_"+suffix] = metrics.Phase(metrics.LoadPower, l)
	}
	// The three-phase models report apparent power for phase A only.
	canonicalPoints["load_apparent_power_phase_a"] = metrics.Phase(metrics.LoadApparentPower, 1)
}

// withCanonical sets the canonical metric of every mapped point.
func withCanonical(catalog []registers.Register) []registers.Register {
	for i := range catalog {
		catalog[i].Canonical = canonicalPoints[catalog[i].ID]
	}
	return catalog
}
