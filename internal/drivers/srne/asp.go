package srne

import (
	"github.com/gorbyo/solargo/internal/metrics"
	"github.com/gorbyo/solargo/internal/registers"
)

// aspPhaseCAddresses moves the single-phase AC points to the phase C (L3)
// registers. ASF and ASP single-phase inverters use the three-phase register
// map but report their one AC phase as phase C and leave phases A and B at
// zero; checked on a live ASP unit, see docs/inverters/srne/ASP.md.
var aspPhaseCAddresses = map[string]uint16{
	"grid_voltage":        0x022B,
	"grid_current":        0x0239,
	"grid_power":          0x023C,
	"inverter_voltage":    0x022D,
	"load_current":        0x0231,
	"load_power":          0x0233,
	"load_apparent_power": 0x0235,
}

// aspMachineStates is the 0x0210 state list the protocol gives for
// European-standard single-phase 8-12 kW and split-phase models. The labels
// match the other models', so source switch tracking works unchanged.
var aspMachineStates = map[int64]string{
	0: "Initialization",
	1: "Standby",
	2: "AC Power Operation",
	3: "Inverter Operation",
}

// aspOutputSourcePriorities adds SUB, which the ASP manual offers as option
// 3 of menu item [01] although the protocol table stops at SBU.
var aspOutputSourcePriorities = map[int64]string{
	0: "Solar",
	1: "Utility",
	2: "Solar, Battery, Utility",
	3: "Solar, Utility, Battery",
}

// aspBatteryVoltageScale converts the battery voltage settings, which the
// protocol expresses for a 12 V battery, to the 48 V battery that every ASF
// and ASP model uses: 0.1 V × 48 / 12.
const aspBatteryVoltageScale = 0.4

// aspMaxReadGap is the most unused registers an ASP read may span. Every
// read the ASP plan forms with it lies inside aspCheckedBlocks; together
// they cut the slow cycle from 40-odd reads to nine.
const aspMaxReadGap = 8

// aspCheckedBlocks are the register blocks two live ASP units answered in
// full on 2026-12-14. The firmware rejects a read that includes any
// unsupported register, such as 0x0240-0x0242, 0xE03E-0xE04D or 0xF056, so
// an ASP read must stay inside one of these blocks.
var aspCheckedBlocks = []struct{ start, end uint16 }{
	{0x000B, 0x001C},
	{0x0100, 0x0111},
	{0x0204, 0x023F},
	{0xE000, 0xE03B},
	{0xE200, 0xE21B},
	{0xF02C, 0xF055},
}

// aspChargeVoltageBounds are the setting ranges of the writable charge
// voltages in the ASP manual.
var aspChargeVoltageBounds = map[string][2]float64{
	"boost_charge_voltage": {48, 58.4},
	"float_charge_voltage": {48, 58.4},
	"boost_return_voltage": {44, 54},
}

// aspRetiredPoints are the base points the ASP profile replaces: the
// inverter counts battery energy in kWh itself, so the estimates from the
// amp-hour counters are dropped, and the single PV input points give way to
// the two MPPT inputs, see aspPVRegisters.
var aspRetiredPoints = map[string]bool{
	"battery_charge_energy_total_estimate":    true,
	"battery_discharge_energy_total_estimate": true,
	"pv_voltage": true,
	"pv_current": true,
}

// aspPVRegisters are the two MPPT inputs of the ASP (PV1+ PV1- PV2+ PV2- in
// the manual) and their sum. The base catalog read PV1 alone as the PV
// input, so the power of a second string was lost; pv_power keeps its ID but
// is now the sum of both inputs.
func aspPVRegisters() []registers.Register {
	return []registers.Register{
		powerSumRegister("pv_power", "PV Power", 0xFFFA, "mdi:white-balance-sunny"),
		pvVoltageRegister("pv1_voltage", "PV1 Voltage", 0x0107),
		pvCurrentRegister("pv1_current", "PV1 Current", 0x0108),
		pvPowerRegister("pv1_power", "PV1 Power", 0x0109),
		pvVoltageRegister("pv2_voltage", "PV2 Voltage", 0x010F),
		pvCurrentRegister("pv2_current", "PV2 Current", 0x0110),
		pvPowerRegister("pv2_power", "PV2 Power", 0x0111),
	}
}

func aspCatalog(catalog []registers.Register) []registers.Register {
	out := make([]registers.Register, 0, len(catalog)+48)
	for _, reg := range catalog {
		if aspRetiredPoints[reg.ID] || reg.ID == "pv_power" {
			continue
		}
		if address, ok := aspPhaseCAddresses[reg.ID]; ok {
			reg.Address = address
		}
		reg = aspFamily(reg)
		switch reg.ID {
		case "machine_state":
			reg.Enum = aspMachineStates
		case "grid_power":
			// Unlike the protocol table, the ASP phase C register is
			// positive while importing: a unit charging its battery from
			// the grid read +4849 W.
			reg.Scale = 1
		case "boost_charge_voltage", "float_charge_voltage", "boost_return_voltage":
			// Writable to tune charging to the PV, for example a lower
			// boost voltage on a unit that charges only from the sun.
			// Ranges are the manual's, menu items [09], [11] and [37];
			// ValidateWrite keeps them in order.
			bounds := aspChargeVoltageBounds[reg.ID]
			reg.Writable = true
			reg.WriteMin = bounds[0]
			reg.WriteMax = bounds[1]
			reg.WriteStep = aspBatteryVoltageScale
		case "pv_charge_current_setup", "maximum_charge_current":
			// Menu item [07]: up to 200 A on the 10 kW models; both live
			// units report a 200 A PV charge limit.
			reg.WriteMax = 200
		case "mains_charge_current_limit":
			// Menu item [28]: up to 120 A on the 10 kW models.
			reg.WriteMax = 120
		case "today_energy_import":
			// 0xF03D and 0xF048 count only the load supplied from the
			// grid; the grid import adds the battery charging, see
			// aspGridImportParts.
			reg.Name = "Today Load Energy from Grid"
		case "total_energy_import":
			reg.Name = "Total Load Energy from Grid"
		}
		out = append(out, reg)
	}
	out = append(out, aspPVRegisters()...)
	return append(out, aspExtraRegisters()...)
}

// aspFamily applies what every ASP model shares, single-phase or three-phase
// (ASP SH3): a 48 V battery, so the battery voltage settings, which the
// protocol expresses for 12 V, read ×0.4; and SUB as output source priority
// 3, which both manuals offer in menu item [01].
func aspFamily(reg registers.Register) registers.Register {
	switch reg.ID {
	case "boost_charge_voltage", "float_charge_voltage", "boost_return_voltage":
		reg.Scale = aspBatteryVoltageScale
		reg.Precision = 1
	case "output_source_priority":
		reg.Enum = aspOutputSourcePriorities
		reg.WriteMax = 3
	}
	return reg
}

// aspSH3Catalog is the catalog of the ASP SH3 three-phase inverters: the
// three-phase register map without the HESP grid controls, with what the
// ASP family shares. The single-phase additions (versions, fault codes,
// kWh counters, writable battery voltages, time-slot discharging) are left
// out until a three-phase unit is checked: the firmware rejects a whole read
// that includes one register it does not support.
func aspSH3Catalog(catalog []registers.Register) []registers.Register {
	catalog = threePhaseCatalog(catalog, false)
	for i := range catalog {
		catalog[i] = aspFamily(catalog[i])
	}
	return catalog
}

// aspGridImportParts lists, for each grid import energy point of the ASP
// profile, the counters it adds: the load supplied from the grid and the
// battery charged from the grid. The inverter counts these separately, and
// neither alone is the energy taken from the grid.
var aspGridImportParts = map[string][2]string{
	"today_grid_import_energy": {"today_energy_import", "today_battery_grid_charge_energy"},
	"total_grid_import_energy": {"total_energy_import", "total_battery_grid_charge_energy"},
}

// aspGridImportCanonical moves the grid import metrics from the load-only
// counters to the summed grid import points. It runs after withCanonical.
func aspGridImportCanonical(catalog []registers.Register) []registers.Register {
	for i := range catalog {
		switch catalog[i].ID {
		case "today_energy_import", "total_energy_import":
			catalog[i].Canonical = ""
		case "today_grid_import_energy":
			catalog[i].Canonical = metrics.GridImportEnergyToday
		case "total_grid_import_energy":
			catalog[i].Canonical = metrics.GridImportEnergyTotal
		}
	}
	return catalog
}

// aspRetired returns the points older releases published for the ASP
// profile and this one no longer does.
func aspRetired() []registers.Register {
	retired := make([]registers.Register, 0, len(aspRetiredPoints))
	for _, reg := range baseCatalog() {
		if aspRetiredPoints[reg.ID] {
			retired = append(retired, reg)
		}
	}
	return retired
}

// aspExtraRegisters are the points only the ASP profile reads. Every one was
// read from two live ASP units, and every read range they form answers; the
// firmware rejects reads that include 0xE03E-0xE04D or 0xF056 and later, so
// no point lies there.
func aspExtraRegisters() []registers.Register {
	return []registers.Register{
		versionRegister("software_version", "Software Version", 0x0014),
		versionRegister("control_panel_version", "Control Panel Version", 0x0016),
		versionRegister("protocol_version", "Protocol Version", 0x001C),
		{
			ID:             "rs485_address",
			Name:           "RS485 Address",
			Address:        0xE200,
			Count:          1,
			Type:           registers.TypeUint16,
			Precision:      0,
			Icon:           "mdi:identifier",
			Component:      "sensor",
			Group:          registers.GroupSlow,
			Entity:         "diagnostic",
			EntityCategory: "diagnostic",
		},
		{
			ID:             "parallel_mode",
			Name:           "Parallel Mode",
			Address:        0xE201,
			Count:          1,
			Type:           registers.TypeUint16,
			Precision:      0,
			Icon:           "mdi:server-network",
			Component:      "sensor",
			Group:          registers.GroupSlow,
			Entity:         "diagnostic",
			EntityCategory: "diagnostic",
			Enum: map[int64]string{
				0: "Single",
				1: "Single-phase Parallel",
				2: "Two-phase Parallel",
				3: "Two-phase Parallel 120",
				4: "Two-phase Parallel 180",
				5: "Three-phase A",
				6: "Three-phase B",
				7: "Three-phase C",
			},
		},
		inverterClockRegister(),

		measuredRegister("battery_charge_current_grid", "Battery Charge Current from Grid", 0x021E, 0.1, 1, "A", "current", "mdi:transmission-tower-export"),
		measuredRegister("battery_charge_current_pv", "Battery Charge Current from PV", 0x0224, 0.1, 1, "A", "current", "mdi:solar-power"),

		faultCodeRegister("fault_code_3", "Fault Code 3", 0x0206),
		faultCodeRegister("fault_code_4", "Fault Code 4", 0x0207),
		measuredRegister("dc_bus_voltage", "DC Bus Voltage", 0x0212, 0.1, 1, "V", "voltage", "mdi:flash-triangle-outline"),
		measuredRegister("inverter_current", "Inverter Current", 0x022F, 0.1, 1, "A", "current", "mdi:current-ac"),
		phaseApparentPowerRegister("grid_apparent_power", "Grid Apparent Power", 0x023F),
		measuredRegister("load_ratio", "Load Ratio", 0x0237, 1, 0, "%", "", "mdi:gauge"),

		// Battery voltage settings in the ASP menu order; read-only like the
		// base charge voltages. Ranges are the manual's.
		batteryVoltageSetting("charge_overvoltage", "Charge Overvoltage Protection", 0xE005),
		batteryVoltageSetting("charge_limit_voltage", "Charge Limit Voltage", 0xE006),
		batteryVoltageSetting("equalizing_charge_voltage", "Equalizing Charge Voltage", 0xE007),
		// Discharge protection, writable like the charge voltages. Ranges
		// are the manual's, menu items [35], [14], [12], [15] and [13];
		// ValidateWrite keeps limit < over-discharge < alarm < recovery.
		writableBatteryVoltage("battery_recovery_voltage", "Under-voltage Recovery Voltage", 0xE00B, 44, 54.4),
		writableBatteryVoltage("battery_undervoltage_alarm", "Under-voltage Alarm Voltage", 0xE00C, 40, 52),
		writableBatteryVoltage("over_discharge_voltage", "Over-discharge Voltage", 0xE00D, 40, 48),
		writableBatteryVoltage("discharge_limit_voltage", "Discharge Limit Voltage", 0xE00E, 40, 52),
		{
			ID:        "over_discharge_delay",
			Name:      "Over-discharge Delay",
			Address:   0xE010,
			Count:     1,
			Type:      registers.TypeUint16,
			Scale:     1,
			Precision: 0,
			Unit:      "s",
			Icon:      "mdi:timer-outline",
			Component: "sensor",
			Group:     registers.GroupSlow,
			Entity:    "config",
			Writable:  true,
			WriteMin:  5,
			WriteMax:  50,
			WriteStep: 5,
		},
		// Protocol V1.99. The table gives a magnification of 1 but a range
		// of 0-200 A, and the main unit reads 1000, so the unit is 0.1 A as
		// for the other currents; the charger unit reads 0. The ASP menu
		// has no such item, so it stays read-only.
		{
			ID:          "maximum_discharge_current",
			Name:        "Maximum Discharge Current",
			Address:     0xE021,
			Count:       1,
			Type:        registers.TypeUint16,
			Scale:       0.1,
			Precision:   1,
			Unit:        "A",
			DeviceClass: "current",
			Icon:        "mdi:battery-arrow-down",
			Component:   "sensor",
			Group:       registers.GroupSlow,
			Entity:      "config",
		},
		// With the battery connected by voltage only, these two thresholds
		// switch SBU and SOL mode between battery and utility; the SOC
		// thresholds apply only with BMS communication. Menu items [04]
		// and [05].
		writableBatteryVoltage("switch_to_utility_voltage", "Switch to Utility Voltage", 0xE01B, 40, 52),
		writableBatteryVoltage("switch_to_inverter_voltage", "Switch to Inverter Voltage", 0xE022, 48, 60),

		{
			ID:        "ac_input_range",
			Name:      "AC Input Range",
			Address:   0xE20B,
			Count:     1,
			Type:      registers.TypeUint16,
			Precision: 0,
			Icon:      "mdi:sine-wave",
			Component: "sensor",
			Group:     registers.GroupSlow,
			Entity:    "config",
			Enum: map[int64]string{
				0: "APL",
				1: "UPS",
			},
		},
		{
			ID:          "output_voltage",
			Name:        "Output Voltage",
			Address:     0xE208,
			Count:       1,
			Type:        registers.TypeUint16,
			Scale:       0.1,
			Precision:   0,
			Unit:        "V",
			DeviceClass: "voltage",
			Icon:        "mdi:sine-wave",
			Component:   "sensor",
			Group:       registers.GroupSlow,
			Entity:      "config",
		},
		{
			ID:          "output_frequency",
			Name:        "Output Frequency",
			Address:     0xE209,
			Count:       1,
			Type:        registers.TypeUint16,
			Scale:       0.01,
			Precision:   0,
			Unit:        "Hz",
			DeviceClass: "frequency",
			Icon:        "mdi:sine-wave",
			Component:   "sensor",
			Group:       registers.GroupSlow,
			Entity:      "config",
		},

		// Time-slot charging and discharging, menu items [40]-[53].
		// Writable: slots as HH:MM, the functions as Disabled/Enabled.
		// Enabling either one switches the output source mode, see
		// docs/inverters/srne/ASP.md.
		writableSchedule(timedChargeRegister("timed_charge_slot_1_start", "Timed Utility Charge Slot 1 Start", 0xE026)),
		writableSchedule(timedChargeRegister("timed_charge_slot_1_end", "Timed Utility Charge Slot 1 End", 0xE027)),
		writableSchedule(timedChargeRegister("timed_charge_slot_2_start", "Timed Utility Charge Slot 2 Start", 0xE028)),
		writableSchedule(timedChargeRegister("timed_charge_slot_2_end", "Timed Utility Charge Slot 2 End", 0xE029)),
		writableSchedule(timedChargeRegister("timed_charge_slot_3_start", "Timed Utility Charge Slot 3 Start", 0xE02A)),
		writableSchedule(timedChargeRegister("timed_charge_slot_3_end", "Timed Utility Charge Slot 3 End", 0xE02B)),
		writableSchedule(timedChargeEnabledRegister()),
		writableSchedule(timedChargeRegister("timed_discharge_slot_1_start", "Timed Discharge Slot 1 Start", 0xE02D)),
		writableSchedule(timedChargeRegister("timed_discharge_slot_1_end", "Timed Discharge Slot 1 End", 0xE02E)),
		writableSchedule(timedChargeRegister("timed_discharge_slot_2_start", "Timed Discharge Slot 2 Start", 0xE02F)),
		writableSchedule(timedChargeRegister("timed_discharge_slot_2_end", "Timed Discharge Slot 2 End", 0xE030)),
		writableSchedule(timedChargeRegister("timed_discharge_slot_3_start", "Timed Discharge Slot 3 Start", 0xE031)),
		writableSchedule(timedChargeRegister("timed_discharge_slot_3_end", "Timed Discharge Slot 3 End", 0xE032)),
		writableSchedule(timedDischargeEnabledRegister()),

		// Battery energy in kWh (protocol V2.00). 0xF04C is the battery
		// energy charged from the grid; its unit is missing from the
		// protocol table, but it follows the 0.1 kWh of the total.
		energyRegister("today_battery_grid_charge_energy", "Today Battery Grid Charge Energy", 0xF04C, 1, "mdi:transmission-tower-export"),
		energyRegister("today_battery_charge_energy", "Today Battery Charge Energy", 0xF04D, 1, "mdi:battery-plus"),
		energyRegister("today_battery_discharge_energy", "Today Battery Discharge Energy", 0xF04E, 1, "mdi:battery-minus"),
		energyRegister("total_battery_charge_energy", "Total Battery Charge Energy", 0xF050, 2, "mdi:battery-plus"),
		energyRegister("total_battery_discharge_energy", "Total Battery Discharge Energy", 0xF052, 2, "mdi:battery-minus"),
		energyRegister("total_battery_grid_charge_energy", "Total Battery Grid Charge Energy", 0xF054, 2, "mdi:transmission-tower-export"),

		gridImportRegister("today_grid_import_energy", "Today Grid Import Energy", 0xFFFB),
		gridImportRegister("total_grid_import_energy", "Total Grid Import Energy", 0xFFFC),

		// 0xF031 (work days) and 0xF03E-0xF03F (work time today) read 0 on
		// both units while they run, so only the totals are read.
		workTimeRegister("total_inverter_work_time", "Total Inverter Work Time", 0xF04A, "h"),
		workTimeRegister("total_utility_work_time", "Total Utility Work Time", 0xF04B, "h"),
	}
}

// versionRegister reads a firmware or protocol version, such as 818 for
// V8.18.
func versionRegister(id, name string, address uint16) registers.Register {
	return registers.Register{
		ID:             id,
		Name:           name,
		Address:        address,
		Count:          1,
		Type:           registers.TypeUint16,
		Scale:          0.01,
		Precision:      2,
		Icon:           "mdi:chip",
		Component:      "sensor",
		Group:          registers.GroupSlow,
		Entity:         "diagnostic",
		EntityCategory: "diagnostic",
	}
}

func measuredRegister(id, name string, address uint16, scale float64, precision int, unit, deviceClass, icon string) registers.Register {
	return registers.Register{
		ID:          id,
		Name:        name,
		Address:     address,
		Count:       1,
		Type:        registers.TypeUint16,
		Scale:       scale,
		Precision:   precision,
		Unit:        unit,
		DeviceClass: deviceClass,
		StateClass:  "measurement",
		Icon:        icon,
		Component:   "sensor",
		Group:       registers.GroupSlow,
		Entity:      "diagnostic",
	}
}

func faultCodeRegister(id, name string, address uint16) registers.Register {
	return registers.Register{
		ID:        id,
		Name:      name,
		Address:   address,
		Count:     1,
		Type:      registers.TypeUint16,
		Precision: 0,
		Icon:      "mdi:alert-circle-outline",
		Component: "sensor",
		Group:     registers.GroupSlow,
		Entity:    "diagnostic",
	}
}

// batteryVoltageSetting reads a battery voltage setting, which the protocol
// stores for a 12 V battery.
func batteryVoltageSetting(id, name string, address uint16) registers.Register {
	return registers.Register{
		ID:          id,
		Name:        name,
		Address:     address,
		Count:       1,
		Type:        registers.TypeUint16,
		Scale:       aspBatteryVoltageScale,
		Precision:   1,
		Unit:        "V",
		DeviceClass: "voltage",
		Icon:        "mdi:car-battery",
		Component:   "sensor",
		Group:       registers.GroupSlow,
		Entity:      "config",
	}
}

func writableBatteryVoltage(id, name string, address uint16, min, max float64) registers.Register {
	reg := batteryVoltageSetting(id, name, address)
	reg.Writable = true
	reg.WriteMin = min
	reg.WriteMax = max
	reg.WriteStep = aspBatteryVoltageScale
	return reg
}

// writableSchedule makes a time-slot point a setting: slots are written as
// HH:MM, the enable flags as Disabled/Enabled.
func writableSchedule(reg registers.Register) registers.Register {
	reg.Writable = true
	reg.Entity = "config"
	reg.EntityCategory = "config"
	reg.RawOnly = false
	return reg
}

func timedDischargeEnabledRegister() registers.Register {
	reg := timedChargeEnabledRegister()
	reg.ID = "timed_discharging"
	reg.Name = "Timed Discharging"
	reg.Address = 0xE033
	reg.Icon = "mdi:battery-clock"
	return reg
}

func energyRegister(id, name string, address, count uint16, icon string) registers.Register {
	reg := registers.Register{
		ID:          id,
		Name:        name,
		Address:     address,
		Count:       count,
		Type:        registers.TypeUint16,
		Scale:       0.1,
		Precision:   1,
		Unit:        "kWh",
		DeviceClass: "energy",
		StateClass:  "total_increasing",
		Icon:        icon,
		Component:   "sensor",
		Group:       registers.GroupSlow,
		Entity:      "diagnostic",
	}
	if count == 2 {
		reg.Type = registers.TypeUint32
		reg.WordOrder = registers.WordOrderLowHigh
	}
	return reg
}

func workTimeRegister(id, name string, address uint16, unit string) registers.Register {
	return registers.Register{
		ID:             id,
		Name:           name,
		Address:        address,
		Count:          1,
		Type:           registers.TypeUint16,
		Scale:          1,
		Precision:      0,
		Unit:           unit,
		DeviceClass:    "duration",
		StateClass:     "total_increasing",
		Icon:           "mdi:timer-outline",
		Component:      "sensor",
		Group:          registers.GroupSlow,
		Entity:         "diagnostic",
		EntityCategory: "diagnostic",
	}
}

// gridImportRegister is a synthetic point that sums the grid counters listed
// in aspGridImportParts.
func gridImportRegister(id, name string, address uint16) registers.Register {
	return registers.Register{
		ID:          id,
		Name:        name,
		Address:     address,
		Count:       0,
		Type:        registers.TypeUint16,
		Synthetic:   true,
		Scale:       1,
		Precision:   1,
		Unit:        "kWh",
		DeviceClass: "energy",
		StateClass:  "total_increasing",
		Icon:        "mdi:transmission-tower-export",
		Component:   "sensor",
		Group:       registers.GroupSlow,
		Entity:      "diagnostic",
	}
}
