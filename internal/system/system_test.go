package system

import (
	"testing"
	"time"

	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/registers"
)

func value(canonical, rendered string, number any) registers.DecodedValue {
	return registers.DecodedValue{ID: "x_" + canonical, Name: "N " + canonical, Canonical: canonical, Value: number, Rendered: rendered, UpdatedAt: time.Unix(10, 0)}
}

func byID(values []registers.DecodedValue) map[string]registers.DecodedValue {
	out := map[string]registers.DecodedValue{}
	for _, v := range values {
		out[v.ID] = v
	}
	return out
}

func TestCombineSumsFlowsAndAveragesLevels(t *testing.T) {
	devices := []Device{
		{ID: "inv1", Telemetry: []registers.DecodedValue{
			value("pv_power", "1200", int64(1200)),
			value("battery_soc", "50", int64(50)),
			value("battery_voltage", "52.4", 52.4),
			value("load_power", "800", int64(800)),
			value("grid_power", "100", int64(100)),
			value("inverter_voltage", "230.1", 230.1),
			{ID: "machine_state", Value: "Inverter Operation", Rendered: "Inverter Operation"},
		}},
		{ID: "inv2", Telemetry: []registers.DecodedValue{
			value("pv_power", "300", int64(300)),
			value("battery_soc", "60", int64(60)),
			value("battery_voltage", "52.6", 52.6),
			value("load_power", "200", int64(200)),
			value("grid_power", "50", int64(50)),
		}},
	}
	got := byID(Combine(devices, config.SystemConfig{}))

	check := func(id, rendered string) {
		t.Helper()
		v, ok := got[id]
		if !ok || v.Rendered != rendered || !v.Synthetic || v.Canonical != id {
			t.Errorf("%s = %+v, want %s", id, v, rendered)
		}
	}
	check("pv_power", "1500")
	check("load_power", "1000")
	check("grid_power", "150")
	check("battery_soc", "55")
	check("battery_voltage", "52.5")
	if _, ok := got["inverter_voltage"]; ok {
		t.Error("inverter output is per device and must not be combined")
	}
	if len(got) != 5 {
		t.Errorf("combined %d metrics, want 5: %v", len(got), got)
	}
	if got["pv_power"].Unit != "W" || got["pv_power"].Value != int64(1500) {
		t.Errorf("pv_power = %+v", got["pv_power"])
	}
}

func TestCombineUsesConfiguredSources(t *testing.T) {
	devices := []Device{
		{ID: "inverter", Telemetry: []registers.DecodedValue{
			value("grid_power", "900", int64(900)),
			value("pv_power", "400", int64(400)),
		}},
		{ID: "meter", Telemetry: []registers.DecodedValue{
			value("grid_power", "-250", int64(-250)),
			value("grid_voltage", "231.4", 231.4),
		}},
	}
	got := byID(Combine(devices, config.SystemConfig{Grid: []string{"meter"}}))
	if got["grid_power"].Rendered != "-250" || got["grid_power"].Name != "N grid_power" {
		t.Fatalf("grid_power = %+v, want the meter's value only", got["grid_power"])
	}
	if got["pv_power"].Rendered != "400" {
		t.Fatalf("pv_power = %+v; parts without sources use every device", got["pv_power"])
	}
}
