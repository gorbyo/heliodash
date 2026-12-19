package srne

import (
	"strings"

	"github.com/gorbyo/heliodash/internal/registers"
)

// Sections of the SRNE points, in the order the web panel shows them. The
// telemetry sections come first, then the settings sections.
const (
	SectionBattery          = "Battery"
	SectionPV               = "PV"
	SectionGrid             = "Grid"
	SectionLoad             = "Load"
	SectionInverter         = "Inverter"
	SectionEnergy           = "Energy"
	SectionDevice           = "Device"
	SectionSourceSwitching  = "Source Switching"
	SectionBatteryCharging  = "Battery Charging"
	SectionBatteryDischarge = "Battery Discharge"
	SectionOutput           = "Output"
	SectionSchedule         = "Schedule"
	SectionGridExport       = "Grid Export"
	SectionMaintenance      = "Maintenance"
)

// pointSections assigns a section to the SRNE points that the prefix rules
// in sectionFor do not cover.
var pointSections = map[string]string{
	"battery_soc":                 SectionBattery,
	"battery_voltage":             SectionBattery,
	"battery_current":             SectionBattery,
	"battery_power":               SectionBattery,
	"battery_temperature":         SectionBattery,
	"charge_state":                SectionBattery,
	"battery_charge_current_grid": SectionBattery,
	"battery_charge_current_pv":   SectionBattery,

	"machine_state":           SectionInverter,
	"inverter_voltage":        SectionInverter,
	"inverter_current":        SectionInverter,
	"inverter_frequency":      SectionInverter,
	"dc_bus_voltage":          SectionInverter,
	"dc_to_dc_temperature":    SectionInverter,
	"dc_to_ac_temperature":    SectionInverter,
	"transformer_temperature": SectionInverter,

	"system_energy_losses_total":              SectionEnergy,
	"system_energy_efficiency_total":          SectionEnergy,
	"battery_charge_energy_total_estimate":    SectionEnergy,
	"battery_discharge_energy_total_estimate": SectionEnergy,

	"software_version":         SectionDevice,
	"control_panel_version":    SectionDevice,
	"protocol_version":         SectionDevice,
	"rs485_address":            SectionDevice,
	"parallel_mode":            SectionDevice,
	"inverter_clock":           SectionDevice,
	"inverter_clock_drift":     SectionDevice,
	"bms_communication_enable": SectionDevice,
	"bms_protocol":             SectionDevice,

	"output_source_priority":     SectionSourceSwitching,
	"battery_discharge_stop":     SectionSourceSwitching,
	"battery_discharge_start":    SectionSourceSwitching,
	"switch_to_utility_voltage":  SectionSourceSwitching,
	"switch_to_inverter_voltage": SectionSourceSwitching,

	"charger_source_priority":    SectionBatteryCharging,
	"pv_charge_current_setup":    SectionBatteryCharging,
	"maximum_charge_current":     SectionBatteryCharging,
	"mains_charge_current_limit": SectionBatteryCharging,
	"charge_termination_current": SectionBatteryCharging,
	"battery_charge_cutoff_soc":  SectionBatteryCharging,
	"bms_charge_limit_mode":      SectionBatteryCharging,
	"battery_type":               SectionBatteryCharging,
	"boost_charge_voltage":       SectionBatteryCharging,
	"float_charge_voltage":       SectionBatteryCharging,
	"boost_return_voltage":       SectionBatteryCharging,
	"boost_charging_time":        SectionBatteryCharging,
	"charge_overvoltage":         SectionBatteryCharging,
	"charge_limit_voltage":       SectionBatteryCharging,
	"equalizing_charge_voltage":  SectionBatteryCharging,

	"battery_discharge_cutoff_soc": SectionBatteryDischarge,
	"battery_low_soc_alarm":        SectionBatteryDischarge,
	"battery_undervoltage_alarm":   SectionBatteryDischarge,
	"over_discharge_voltage":       SectionBatteryDischarge,
	"over_discharge_delay":         SectionBatteryDischarge,
	"discharge_limit_voltage":      SectionBatteryDischarge,
	"battery_recovery_voltage":     SectionBatteryDischarge,
	"maximum_discharge_current":    SectionBatteryDischarge,

	"power_saving_mode":            SectionOutput,
	"overload_auto_restart":        SectionOutput,
	"overtemperature_auto_restart": SectionOutput,
	"buzzer_alarm":                 SectionOutput,
	"source_change_alert":          SectionOutput,
	"overload_bypass":              SectionOutput,
	"ac_input_range":               SectionOutput,
	"output_voltage":               SectionOutput,
	"output_frequency":             SectionOutput,

	"timed_utility_charging": SectionSchedule,
	"timed_discharging":      SectionSchedule,

	"grid_operating_mode": SectionGridExport,
	"on_grid_max_power":   SectionGridExport,
	"zero_export_power":   SectionGridExport,

	"reset_machine": SectionMaintenance,
}

// sectionFor returns the section of an SRNE point, or "" if it has none.
func sectionFor(id string) string {
	if section, ok := pointSections[id]; ok {
		return section
	}
	switch {
	case strings.HasPrefix(id, "pv"):
		return SectionPV
	case strings.HasPrefix(id, "grid_"):
		return SectionGrid
	case strings.HasPrefix(id, "load_"):
		return SectionLoad
	case strings.HasPrefix(id, "fault_code_"), strings.HasPrefix(id, "last_switch_"):
		return SectionInverter
	case strings.HasPrefix(id, "today_"), strings.HasPrefix(id, "total_"):
		return SectionEnergy
	case strings.HasPrefix(id, "timed_charge_slot_"), strings.HasPrefix(id, "timed_discharge_slot_"):
		return SectionSchedule
	default:
		return ""
	}
}

// withSections sets the section of every SRNE point.
func withSections(catalog []registers.Register) []registers.Register {
	for i := range catalog {
		catalog[i].Section = sectionFor(catalog[i].ID)
	}
	return catalog
}
