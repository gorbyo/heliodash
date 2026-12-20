package modbusprofile

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/srne"
	"github.com/gorbyo/heliodash/internal/registers"
)

func TestBuiltinSDM120(t *testing.T) {
	drv, err := driver.Open(Name, "eastron/sdm120")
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
		"schema":            "schema: 3\nmanufacturer: Acme\nmodel: X\npoints:\n  - {id: a, address: 1}\n",
		"schema 1 extends":  "schema: 1\nextends: eastron/sdm120\nmodel: X\n",
		"schema 1 words":    head + "  - {id: a, address: 1}\nmax_read_words: 32\n",
		"words zero":        "schema: 2\nmanufacturer: Acme\nmodel: X\nmax_read_words: 0\npoints:\n  - {id: a, address: 1}\n",
		"words over limit":  "schema: 2\nmanufacturer: Acme\nmodel: X\nmax_read_words: 126\npoints:\n  - {id: a, address: 1}\n",
		"gap over words":    "schema: 2\nmanufacturer: Acme\nmodel: X\nmax_read_words: 8\nmax_read_gap: 8\npoints:\n  - {id: a, address: 1}\n",
		"point over words":  "schema: 2\nmanufacturer: Acme\nmodel: X\nmax_read_words: 4\npoints:\n  - {id: a, address: 1, type: string, count: 8}\n",
		"remove alone":      "schema: 2\nmanufacturer: Acme\nmodel: X\nremove: [a]\npoints:\n  - {id: b, address: 1}\n",
		"extends no vendor": "schema: 2\nextends: sdm120\nmodel: X\n",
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

// TestSRNEProfilesMatchDriver checks that the YAML profiles of the SRNE
// inverters describe what the Go driver does: the same points with every
// field, the same critical fast points, read limits and features.
func TestSRNEProfilesMatchDriver(t *testing.T) {
	for _, name := range srne.Profiles() {
		drv, err := srne.New(name)
		if err != nil {
			t.Fatal(err)
		}
		profile, err := Open("srne/" + name)
		if err != nil {
			t.Fatalf("Open(srne/%s) error = %v", name, err)
		}

		want := map[string]registers.Register{}
		for _, reg := range drv.Catalog() {
			want[reg.ID] = normalize(reg)
		}
		got := profile.Catalog()
		if len(got) != len(want) {
			t.Errorf("srne/%s: %d points, want %d", name, len(got), len(want))
		}
		for _, reg := range got {
			if w, ok := want[reg.ID]; !ok {
				t.Errorf("srne/%s: %s is not in the driver", name, reg.ID)
			} else if g := normalize(reg); !reflect.DeepEqual(g, w) {
				t.Errorf("srne/%s: %s\n got %+v\nwant %+v", name, reg.ID, g, w)
			}
		}
		if !reflect.DeepEqual(profile.CriticalFastIDs(), drv.CriticalFastIDs()) {
			t.Errorf("srne/%s: critical fast %v, want %v", name, profile.CriticalFastIDs(), drv.CriticalFastIDs())
		}
		if profile.MaxReadGap() != drv.MaxReadGap() || profile.MaxReadWords() != drv.MaxReadWords() {
			t.Errorf("srne/%s: read gap %d words %d, want %d and %d", name,
				profile.MaxReadGap(), profile.MaxReadWords(), drv.MaxReadGap(), drv.MaxReadWords())
		}
		// The driver offered storm charge on asp_sh3 only; the profiles offer
		// it on every model.
		wantFeatures := drv.Features()
		if !slices.Contains(wantFeatures, driver.FeatureStormCharge) {
			wantFeatures = append(wantFeatures, driver.FeatureStormCharge)
		}
		if !reflect.DeepEqual(profile.Features(), wantFeatures) {
			t.Errorf("srne/%s: features %v, want %v", name, profile.Features(), wantFeatures)
		}
		if info := profile.Info(); info.Manufacturer != "SRNE" || info.Kind != driver.KindInverter {
			t.Errorf("srne/%s: Info() = %+v", name, info)
		}
	}
	if _, err := Open("srne/base"); err == nil {
		t.Error("srne/base is abstract and must not open")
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

func writeProfile(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestUserDirectoryProfiles(t *testing.T) {
	userDir := t.TempDir()
	SetDir(userDir)
	t.Cleanup(func() { SetDir("") })

	custom := "schema: 2\nmanufacturer: Acme\nmodel: Custom\npoints:\n  - {id: a, address: 1}\n"
	writeProfile(t, userDir, "acme/custom.yaml", custom)
	writeProfile(t, userDir, "eastron/sdm120.yml", strings.Replace(custom, "Custom", "Override", 1))
	writeProfile(t, userDir, "acme/base.yaml", "schema: 2\nabstract: true\nmanufacturer: Acme\nmodel: Base\npoints:\n  - {id: a, address: 1}\n")
	// A file outside a vendor folder is not a profile.
	writeProfile(t, userDir, "loose.yaml", custom)
	// Names are lower case: files in another case are not listed.
	writeProfile(t, userDir, "acme/Upper.yaml", custom)
	writeProfile(t, userDir, "Mixed/x.yaml", custom)

	if got := Profiles(); !reflect.DeepEqual(got, []string{"acme/custom", "eastron/sdm120", "rfn/bms", "seplos/bms_v3", "seplos/bms_v3_system", "srne/asp", "srne/asp_sh3", "srne/hesp_sh3"}) {
		t.Fatalf("Profiles() = %v", got)
	}
	drv, err := Open("Acme/Custom.yaml")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if drv.Profile() != "acme/custom" || drv.Info().Model != "Custom" {
		t.Fatalf("opened %s %+v", drv.Profile(), drv.Info())
	}
	if drv, err := Open("eastron/sdm120"); err != nil || drv.Info().Model != "Override" {
		t.Fatalf("user profile should override the built-in one: %v", err)
	}
	if _, err := Open("acme/base"); err == nil || !strings.Contains(err.Error(), "only a base") {
		t.Fatalf("Open(abstract) error = %v", err)
	}

	for _, name := range []string{"", "../etc/passwd", "/etc/passwd", "..", "acme/../eastron/sdm120", "acme/custom/x", "missing/x", "loose", "acme/"} {
		if _, err := Open(name); err == nil {
			t.Errorf("Open(%q) succeeded", name)
		}
	}
}

func TestOldProfileNamesAreRefused(t *testing.T) {
	_, err := Open("rfn_bms")
	if err == nil || !strings.Contains(err.Error(), `"rfn/bms"`) {
		t.Fatalf("Open(rfn_bms) error = %v, want the new name", err)
	}
	_, err = Open("acme_custom")
	if err == nil || !strings.Contains(err.Error(), "profiles/<vendor>/acme_custom.yaml") {
		t.Fatalf("Open(acme_custom) error = %v, want where the file goes", err)
	}
}

func TestExtends(t *testing.T) {
	userDir := t.TempDir()
	SetDir(userDir)
	t.Cleanup(func() { SetDir("") })

	writeProfile(t, userDir, "acme/base.yaml", `schema: 2
abstract: true
manufacturer: Acme
model: Base
kind: inverter
max_read_words: 32
max_read_gap: 4
defaults: {table: input}
critical_fast: [a]
points:
  - {id: a, address: 1, group: fast}
  - {id: b, address: 2, name: Base B}
  - {id: c, address: 3}
  - {id: d, address: 4}
`)
	writeProfile(t, userDir, "acme/x1.yaml", `schema: 2
extends: base
model: X1
remove: [c]
max_read_gap: 0
points:
  - {id: e, address: 0x10}
  - {id: b, address: 2, name: X1 B}
`)
	// A brand profile that only renames a model of another vendor.
	writeProfile(t, userDir, "brand/y.yaml", "schema: 2\nextends: acme/x1\nmanufacturer: Brand\nmodel: Y\n")

	drv, err := Open("brand/y")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if info := drv.Info(); info.Manufacturer != "Brand" || info.Model != "Y" || info.Kind != driver.KindInverter {
		t.Fatalf("Info() = %+v", info)
	}
	var ids []string
	for _, reg := range drv.Catalog() {
		ids = append(ids, reg.ID)
	}
	if !reflect.DeepEqual(ids, []string{"a", "b", "d", "e"}) {
		t.Fatalf("points = %v, want base order with b replaced, c removed, e appended", ids)
	}
	b, _ := registers.FindByID(drv.Catalog(), "b")
	e, _ := registers.FindByID(drv.Catalog(), "e")
	// The base's defaults apply to its points only.
	if b.Name != "X1 B" || b.Table != "" || e.Table != "" {
		t.Fatalf("b = %+v, e = %+v", b, e)
	}
	a, _ := registers.FindByID(drv.Catalog(), "a")
	if a.Table != registers.TableInput {
		t.Fatalf("a = %+v, want the base's default table", a)
	}
	if drv.MaxReadWords() != 32 || drv.MaxReadGap() != 0 || !reflect.DeepEqual(drv.CriticalFastIDs(), []string{"a"}) {
		t.Fatalf("words %d gap %d critical %v", drv.MaxReadWords(), drv.MaxReadGap(), drv.CriticalFastIDs())
	}

	bad := map[string]string{
		"acme/cycle1.yaml":  "schema: 2\nextends: cycle2\nmodel: C1\n",
		"acme/cycle2.yaml":  "schema: 2\nextends: cycle1\nmodel: C2\n",
		"acme/unknown.yaml": "schema: 2\nextends: base\nmodel: U\nremove: [zz]\n",
		"acme/both.yaml":    "schema: 2\nextends: base\nmodel: B\nremove: [b]\npoints:\n  - {id: b, address: 2}\n",
		"acme/missing.yaml": "schema: 2\nextends: nothing\nmodel: M\n",
		"acme/dup.yaml":     "schema: 2\nextends: base\nmodel: D\npoints:\n  - {id: e, address: 9}\n  - {id: e, address: 10}\n",
		"acme/nofast.yaml":  "schema: 2\nextends: base\nmodel: F\nremove: [a]\n",
	}
	for name, text := range bad {
		writeProfile(t, userDir, name, text)
	}
	for name := range bad {
		profile := strings.TrimSuffix(name, ".yaml")
		if _, err := Open(profile); err == nil {
			t.Errorf("Open(%s) succeeded", profile)
		}
	}
}

func TestParseFileFindsBaseNextToIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "acme")
	writeProfile(t, dir, "base.yaml", "schema: 2\nabstract: true\nmanufacturer: Acme\nmodel: Base\npoints:\n  - {id: a, address: 1}\n")
	writeProfile(t, dir, "x1.yaml", "schema: 2\nextends: base\nmodel: X1\npoints:\n  - {id: b, address: 2}\n")
	profile, err := ParseFile(filepath.Join(dir, "x1.yaml"))
	if err != nil {
		t.Fatalf("ParseFile() error = %v", err)
	}
	if profile.Manufacturer != "Acme" || len(profile.Catalog) != 2 || profile.Abstract {
		t.Fatalf("profile = %+v", profile)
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
