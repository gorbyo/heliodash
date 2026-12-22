// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package metrics

import (
	"strings"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/registers"
)

func TestNumberedMetricsAreDefined(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"grid_power_l1", "load_current_l3", "pv1_voltage", "pv4_power"} {
		if _, ok := Lookup(id); !ok {
			t.Errorf("Lookup(%q) not found", id)
		}
	}
	if _, ok := Lookup("grid_power_l4"); ok {
		t.Error("Lookup(grid_power_l4) should not exist")
	}
	specs := Specs()
	for i := 1; i < len(specs); i++ {
		if specs[i-1].ID >= specs[i].ID {
			t.Fatalf("Specs() is not sorted at %s, %s", specs[i-1].ID, specs[i].ID)
		}
	}
}

func TestValidateCatalog(t *testing.T) {
	t.Parallel()

	ok := []registers.Register{
		{ID: "soc", Canonical: BatterySOC, Unit: "%"},
		{ID: "vendor_only", Unit: "A"},
	}
	if err := ValidateCatalog(ok); err != nil {
		t.Fatalf("ValidateCatalog(valid) error = %v", err)
	}

	tests := []struct {
		name    string
		catalog []registers.Register
		want    string
	}{
		{"unknown metric", []registers.Register{{ID: "x", Canonical: "battery_magic", Unit: "%"}}, "unknown metric"},
		{"wrong unit", []registers.Register{{ID: "x", Canonical: GridPower, Unit: "kW"}}, "uses unit"},
		{"duplicate", []registers.Register{
			{ID: "a", Canonical: BatterySOC, Unit: "%"},
			{ID: "b", Canonical: BatterySOC, Unit: "%"},
		}, "mapped by both"},
	}
	for _, tc := range tests {
		if err := ValidateCatalog(tc.catalog); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: ValidateCatalog() error = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func value(id, canonical string, number float64, at time.Time) registers.DecodedValue {
	return registers.DecodedValue{ID: id, Canonical: canonical, Value: number, UpdatedAt: at}
}

func TestDeriverComputesOnlyDeclaredSyntheticMetrics(t *testing.T) {
	t.Parallel()

	catalog := []registers.Register{
		{ID: "vendor_pv_total", Canonical: PVPower, Synthetic: true, Unit: "W", Group: registers.GroupFast},
		{ID: "vendor_batt_power", Canonical: BatteryPower, Synthetic: true, Unit: "W", Precision: 0},
		// A measured point is never recomputed, even if a rule exists.
		{ID: "vendor_grid_power", Canonical: GridPower, Unit: "W"},
	}
	early := time.Unix(100, 0)
	late := time.Unix(200, 0)
	current := Values{
		"s1":   value("s1", PVString(1, "power"), 1200, early),
		"s2":   value("s2", PVString(2, "power"), 300.4, late),
		"bv":   value("bv", BatteryVoltage, 52.5, early),
		"bi":   value("bi", BatteryCurrent, -10, late),
		"l1":   value("l1", Phase(GridPower, 1), 100, early),
		"grid": value("grid", GridPower, 5, early),
	}

	derived := NewDeriver(catalog).Derive(current)
	byID := map[string]registers.DecodedValue{}
	for _, v := range derived {
		byID[v.ID] = v
	}
	if len(derived) != 2 {
		t.Fatalf("derived = %#v, want only the two declared synthetic metrics", derived)
	}
	pv := byID["vendor_pv_total"]
	if pv.Value != int64(1500) || pv.Rendered != "1500" || pv.Canonical != PVPower || !pv.UpdatedAt.Equal(late) {
		t.Fatalf("pv total = %#v, want 1500 W from both strings at the newest time", pv)
	}
	if battery := byID["vendor_batt_power"]; battery.Value != int64(-525) {
		t.Fatalf("battery power = %#v, want -525 W (charging)", battery.Value)
	}
}

func TestEnergyBalanceNeedsAllTotals(t *testing.T) {
	t.Parallel()

	catalog := []registers.Register{
		{ID: "losses", Canonical: SystemEnergyLossesTotal, Synthetic: true, Unit: "kWh", Precision: 1},
		{ID: "efficiency", Canonical: SystemEfficiencyTotal, Synthetic: true, Unit: "%", Precision: 1},
	}
	at := time.Unix(0, 0)
	current := Values{
		"pv":  value("pv", PVEnergyTotal, 800, at),
		"imp": value("imp", GridImportEnergyTotal, 200, at),
		"exp": value("exp", GridExportEnergyTotal, 50, at),
	}
	if derived := NewDeriver(catalog).Derive(current); len(derived) != 0 {
		t.Fatalf("derived without load total = %#v, want none", derived)
	}

	current["load"] = value("load", LoadEnergyTotal, 850, at)
	derived := NewDeriver(catalog).Derive(current)
	if len(derived) != 2 || derived[0].Rendered != "100.0" || derived[1].Rendered != "90.0" {
		t.Fatalf("derived = %#v, want losses 100.0 and efficiency 90.0", derived)
	}
}

type countingDeriver struct{ observed int }

func (d *countingDeriver) Observe(Values) { d.observed++ }
func (d *countingDeriver) Derive(Values) []registers.DecodedValue {
	return []registers.DecodedValue{{ID: "extra"}}
}

func TestDeriverForwardsToExtraDerivers(t *testing.T) {
	t.Parallel()

	extra := &countingDeriver{}
	deriver := NewDeriver(nil, extra)
	deriver.Observe(Values{})
	derived := deriver.Derive(Values{})
	if extra.observed != 1 || len(derived) != 1 || derived[0].ID != "extra" {
		t.Fatalf("extra deriver observed %d times, derived %#v", extra.observed, derived)
	}
}
