package modbusprofile

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/srne"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestBuiltinSDM120(t *testing.T) {
	drv, err := driver.Open(Name, "eastron_sdm120")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if info := drv.Info(); info.Manufacturer != "Eastron" || info.Model != "SDM120-Modbus" {
		t.Fatalf("Info() = %+v", info)
	}
	if len(drv.Features()) != 0 {
		t.Fatalf("Features() = %v, want none", drv.Features())
	}

	catalog := drv.Catalog()
	power, ok := registers.FindByID(catalog, "grid_power")
	if !ok {
		t.Fatal("grid_power missing")
	}
	if power.ReadTable() != registers.TableInput || power.Type != registers.TypeFloat32 ||
		power.Count != 2 || power.WordOrder != registers.WordOrderHighLow || power.Canonical != "grid_power" {
		t.Fatalf("grid_power = %+v", power)
	}

	plan := registers.BuildReadPlanForIDs(catalog, registers.GroupFast, drv.CriticalFastIDs())
	// Gaps between points are not read through: three input reads.
	if len(plan) != 3 || plan[0].Table != registers.TableInput || plan[2].Start != 0x000C || plan[2].Count != 2 {
		t.Fatalf("fast plan = %+v, want three input ranges", plan)
	}

	// 230.5 V as float32 0x43668000.
	voltage, _ := registers.FindByID(catalog, "grid_voltage")
	value, err := voltage.Decode([]uint16{0x4366, 0x8000}, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if value.Value != 230.5 || value.Rendered != "230.5" || value.Canonical != "grid_voltage" {
		t.Fatalf("decoded %+v", value)
	}
}

func TestParseRejectsBadProfiles(t *testing.T) {
	const head = "schema: 1\nmanufacturer: Acme\nmodel: X\npoints:\n"
	cases := map[string]string{
		"unknown field":     head + "  - {id: a, address: 1, colour: red}\n",
		"schema":            "schema: 2\nmanufacturer: Acme\nmodel: X\npoints:\n  - {id: a, address: 1}\n",
		"no model":          "schema: 1\nmanufacturer: Acme\npoints:\n  - {id: a, address: 1}\n",
		"no points":         head,
		"bad id":            head + "  - {id: A-1, address: 1}\n",
		"duplicate":         head + "  - {id: a, address: 1}\n  - {id: a, address: 2}\n",
		"unknown type":      head + "  - {id: a, address: 1, type: double}\n",
		"wrong count":       head + "  - {id: a, address: 1, type: float32, count: 1}\n",
		"address range":     head + "  - {id: a, address: 0x10000}\n",
		"address past end":  head + "  - {id: a, address: 0xFFFF, type: uint32}\n",
		"writable input":    head + "  - {id: a, address: 1, table: input, writable: true, max: 5}\n",
		"writable float":    head + "  - {id: a, address: 1, type: float32, writable: true, max: 5}\n",
		"bits on uint16":    head + "  - {id: a, address: 1, bits: {0: x}}\n",
		"bit outside":       head + "  - {id: a, address: 1, type: bitfield, bits: {16: x}}\n",
		"unknown group":     head + "  - {id: a, address: 1, group: medium}\n",
		"unknown metric":    head + "  - {id: a, address: 1, canonical: nonsense}\n",
		"wrong unit":        head + "  - {id: a, address: 1, canonical: grid_power, unit: kW}\n",
		"synthetic plain":   head + "  - {id: a, synthetic: true}\n",
		"synthetic metered": head + "  - {id: a, synthetic: true, canonical: grid_voltage, unit: V}\n",
		"critical slow":     head + "  - {id: a, address: 1}\ncritical_fast: [a]\n",
		"write only":        head + "  - {id: a, address: 1, write_only: true}\n",
	}
	for name, text := range cases {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: Parse() accepted\n%s", name, text)
		}
	}
}

func TestParseAppliesDefaults(t *testing.T) {
	profile, err := Parse([]byte(`schema: 1
manufacturer: Acme
model: X
defaults: {table: input, word_order: low-high, group: fast}
points:
  - {id: serial, address: 0x10, type: string, count: 4, group: slow}
  - {id: status, address: 0x20, type: bitfield, bits: {0: Fault, 3: Overheat}}
  - {id: energy, address: 0x30, type: uint32}
  - {id: mode, address: 0x40, table: holding, writable: true, enum: {0: Off, 1: On}}
  - {id: pv1_power, address: 0x50, unit: W, canonical: pv1_power}
  - {id: pv_power, synthetic: true, canonical: pv_power, unit: W}
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	byID := map[string]registers.Register{}
	for _, reg := range profile.Catalog {
		byID[reg.ID] = reg
	}

	serial := byID["serial"]
	if serial.Name != "serial" || serial.Component != "sensor" || serial.Group != registers.GroupSlow ||
		serial.Table != registers.TableInput || serial.Count != 4 || serial.WordOrder != registers.WordOrderLowHigh {
		t.Fatalf("serial = %+v", serial)
	}
	if status := byID["status"]; status.Count != 1 || status.WordOrder != "" || status.Group != registers.GroupFast {
		t.Fatalf("status = %+v", status)
	}
	if energy := byID["energy"]; energy.Count != 2 || energy.WordOrder != registers.WordOrderLowHigh {
		t.Fatalf("energy = %+v", energy)
	}
	if mode := byID["mode"]; mode.Table != "" || !mode.Writable {
		t.Fatalf("mode = %+v", mode)
	}
	// Every polled fast point is critical, writable ones included.
	want := []string{"status", "energy", "mode", "pv1_power"}
	if !reflect.DeepEqual(profile.CriticalFast, want) {
		t.Fatalf("CriticalFast = %v, want %v", profile.CriticalFast, want)
	}
}

// TestSRNECatalogRoundTrip checks that the schema can express a full driver
// catalog: every SRNE profile exported as YAML loads back unchanged.
func TestSRNECatalogRoundTrip(t *testing.T) {
	for _, name := range srne.Profiles() {
		drv, err := srne.New(name)
		if err != nil {
			t.Fatal(err)
		}
		data, skipped, err := Marshal(Profile{
			Manufacturer: "SRNE", Model: "SRNE Inverter",
			Catalog: drv.Catalog(), CriticalFast: drv.CriticalFastIDs(),
		})
		if err != nil {
			t.Fatalf("%s: Marshal() error = %v", name, err)
		}
		profile, err := Parse(data)
		if err != nil {
			t.Fatalf("%s: Parse(exported) error = %v\n%s", name, err, data)
		}

		skip := map[string]bool{}
		for _, id := range skipped {
			skip[id] = true
		}
		want := map[string]registers.Register{}
		for _, reg := range drv.Catalog() {
			if !skip[reg.ID] {
				want[reg.ID] = normalize(reg)
			}
		}
		if len(profile.Catalog) != len(want) {
			t.Fatalf("%s: %d points loaded, want %d", name, len(profile.Catalog), len(want))
		}
		for _, reg := range profile.Catalog {
			if got := normalize(reg); !reflect.DeepEqual(got, want[reg.ID]) {
				t.Errorf("%s: %s\n got %+v\nwant %+v", name, reg.ID, got, want[reg.ID])
			}
		}
		if !reflect.DeepEqual(profile.CriticalFast, drv.CriticalFastIDs()) {
			t.Errorf("%s: critical fast points differ", name)
		}
		for _, id := range skipped {
			reg, _ := registers.FindByID(drv.Catalog(), id)
			if !reg.Synthetic {
				t.Errorf("%s: measured point %s was skipped", name, id)
			}
		}
	}
}

// normalize clears differences that do not change behaviour: the size of
// synthetic points and empty versus nil maps.
func normalize(reg registers.Register) registers.Register {
	if reg.Synthetic {
		reg.Count = 0
	}
	if len(reg.Enum) == 0 {
		reg.Enum = nil
	}
	if len(reg.Bits) == 0 {
		reg.Bits = nil
	}
	if reg.Scale == 0 {
		reg.Scale = 0
	}
	return reg
}

func TestUserDirectoryProfiles(t *testing.T) {
	userDir := t.TempDir()
	SetDir(userDir)
	t.Cleanup(func() { SetDir("") })

	custom := "schema: 1\nmanufacturer: Acme\nmodel: Custom\npoints:\n  - {id: a, address: 1}\n"
	if err := os.WriteFile(filepath.Join(userDir, "acme_custom.yaml"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	override := strings.Replace(custom, "Custom", "Override", 1)
	if err := os.WriteFile(filepath.Join(userDir, "eastron_sdm120.yml"), []byte(override), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := Profiles(); !reflect.DeepEqual(got, []string{"acme_custom", "eastron_sdm120", "rfn_bms", "seplos_bms_v3", "seplos_bms_v3_system"}) {
		t.Fatalf("Profiles() = %v", got)
	}
	drv, err := Open("Acme_Custom.yaml")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if drv.Profile() != "acme_custom" || drv.Info().Model != "Custom" {
		t.Fatalf("opened %s %+v", drv.Profile(), drv.Info())
	}
	if drv, err := Open("eastron_sdm120"); err != nil || drv.Info().Model != "Override" {
		t.Fatalf("user profile should override the built-in one: %v", err)
	}

	for _, name := range []string{"", "../etc/passwd", "/etc/passwd", "..", "missing"} {
		if _, err := Open(name); err == nil {
			t.Errorf("Open(%q) succeeded", name)
		}
	}
}

func TestAddressIsWrittenInHex(t *testing.T) {
	data, _, err := Marshal(Profile{Manufacturer: "Acme", Model: "X", MaxReadGap: 4, Catalog: []registers.Register{{
		ID: "a", Name: "A", Address: 0xE20A, Count: 1, Type: registers.TypeUint16,
		Component: "sensor", Group: registers.GroupSlow, Scale: math.Pi,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "address: 0xE20A") || !strings.Contains(string(data), "max_read_gap: 4") {
		t.Fatalf("exported profile:\n%s", data)
	}
}
