package srne

import "github.com/gorbyo/solargo/internal/registers"

// aspPhaseCAddresses moves the single-phase AC points to the phase C (L3)
// registers. ASF and ASP single-phase inverters use the three-phase register
// map but report their one AC phase as phase C and leave phases A and B at
// zero; checked on a live ASP unit, see docs/ASP_OPERATION.md.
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

// aspBatteryVoltageScale converts the battery voltage settings, which the
// protocol expresses for a 12 V battery, to the 48 V battery that every ASF
// and ASP model uses: 0.1 V × 48 / 12.
const aspBatteryVoltageScale = 0.4

func aspCatalog(catalog []registers.Register) []registers.Register {
	out := make([]registers.Register, 0, len(catalog))
	for _, reg := range catalog {
		if address, ok := aspPhaseCAddresses[reg.ID]; ok {
			reg.Address = address
		}
		switch reg.ID {
		case "machine_state":
			reg.Enum = aspMachineStates
		case "boost_charge_voltage", "float_charge_voltage", "boost_return_voltage":
			reg.Scale = aspBatteryVoltageScale
			reg.Precision = 1
		}
		out = append(out, reg)
	}
	return out
}
