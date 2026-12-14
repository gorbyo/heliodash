package srne

import (
	"testing"
	"time"

	"github.com/gorbyo/solargo/internal/driver"
	"github.com/gorbyo/solargo/internal/registers"
)

func TestASPReadsTheACPhaseFromPhaseC(t *testing.T) {
	t.Parallel()

	for id, want := range map[string]uint16{
		"grid_voltage":        0x022B,
		"grid_current":        0x0239,
		"grid_power":          0x023C,
		"grid_frequency":      0x0215,
		"inverter_voltage":    0x022D,
		"inverter_frequency":  0x0218,
		"load_current":        0x0231,
		"load_power":          0x0233,
		"load_apparent_power": 0x0235,
	} {
		reg, ok := findInProfile(id, ProfileASP)
		if !ok {
			t.Fatalf("%s missing from the ASP profile", id)
		}
		if reg.Address != want || reg.Synthetic {
			t.Errorf("%s at 0x%04X (synthetic %t), want measured at 0x%04X", id, reg.Address, reg.Synthetic, want)
		}
	}

	// The single-phase profile keeps the original phase A map.
	if reg, _ := findInProfile("load_power", ProfileSinglePhase); reg.Address != 0x021B {
		t.Fatalf("single_phase load_power moved to 0x%04X", reg.Address)
	}
}

func TestASPCriticalFastPlanReadsPhaseCLoad(t *testing.T) {
	t.Parallel()

	ranges := criticalFastPlan(ProfileASP)
	want := []struct{ start, count uint16 }{
		{0x0100, 3}, {0x0107, 3}, {0x022B, 1}, {0x0233, 1}, {0x0239, 1}, {0xE20A, 1},
	}
	if len(ranges) != len(want) {
		t.Fatalf("critical fast plan has %d ranges, want %d: %+v", len(ranges), len(want), ranges)
	}
	for i, w := range want {
		if ranges[i].Start != w.start || ranges[i].Count != w.count {
			t.Errorf("range %d = 0x%04X/%d, want 0x%04X/%d", i, ranges[i].Start, ranges[i].Count, w.start, w.count)
		}
	}
}

// ASP firmware does not answer reads that include 0x0240-0x0242, so no
// read may reach them.
func TestASPReadPlanAvoidsUnsupportedRegisters(t *testing.T) {
	t.Parallel()

	drv := mustDriver(t, ProfileASP)
	for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
		for _, r := range driver.ReadPlan(drv, group) {
			end := uint32(r.Start) + uint32(r.Count)
			if uint32(r.Start) < 0x0243 && end > 0x0240 {
				t.Errorf("%s read 0x%04X/%d reaches 0x0240-0x0242", group, r.Start, r.Count)
			}
		}
	}
}

func TestASPDecodesMachineStateAndBatteryVoltages(t *testing.T) {
	t.Parallel()

	now := time.Unix(0, 0)
	state, _ := findInProfile("machine_state", ProfileASP)
	for raw, want := range map[uint16]string{2: "AC Power Operation", 3: "Inverter Operation"} {
		value, err := state.Decode([]uint16{raw}, now)
		if err != nil || value.Rendered != want {
			t.Errorf("machine_state %d = %q, %v; want %q", raw, value.Rendered, err, want)
		}
	}

	// 13.8 V per 12 V block, read from a live ASP with a 16-cell LFP battery.
	boost, _ := findInProfile("boost_charge_voltage", ProfileASP)
	value, err := boost.Decode([]uint16{138}, now)
	if err != nil || value.Rendered != "55.2" {
		t.Fatalf("boost_charge_voltage = %q, %v; want 55.2", value.Rendered, err)
	}
}

func TestASPProfileAliases(t *testing.T) {
	t.Parallel()

	for _, alias := range []string{"asp", "ASF", "asf_asp", "asp-asf"} {
		got, err := NormalizeProfile(alias)
		if err != nil || got != ProfileASP {
			t.Errorf("NormalizeProfile(%q) = %q, %v", alias, got, err)
		}
	}
	features := mustDriver(t, ProfileASP).Features()
	if len(features) != 1 || features[0] != "clock" {
		t.Fatalf("ASP features = %v, want only clock", features)
	}
}

// Every polled point is read in some cycle: fast points outside the
// critical list go to the slow cycle.
func TestEveryPolledPointIsRead(t *testing.T) {
	t.Parallel()

	for _, profile := range Profiles() {
		drv := mustDriver(t, profile)
		read := map[string]bool{}
		for _, group := range []registers.PollGroup{registers.GroupFast, registers.GroupSlow} {
			for _, r := range driver.ReadPlan(drv, group) {
				for _, reg := range r.Registers {
					read[reg.ID] = true
				}
			}
		}
		for _, reg := range drv.Catalog() {
			if !reg.Synthetic && !reg.WriteOnly && !read[reg.ID] {
				t.Errorf("%s: %s is never read", profile, reg.ID)
			}
		}
	}
}
