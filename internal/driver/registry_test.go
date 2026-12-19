package driver

import (
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/registers"
)

type stubDriver struct{ profile string }

func (d stubDriver) Name() string                  { return "stub" }
func (d stubDriver) Profile() string               { return d.profile }
func (d stubDriver) Info() Info                    { return Info{} }
func (d stubDriver) Catalog() []registers.Register { return nil }
func (d stubDriver) CriticalFastIDs() []string     { return nil }
func (d stubDriver) Features() []Feature           { return []Feature{FeatureClock} }

func TestRegisterAndOpen(t *testing.T) {
	Register(" Stub ", func(profile string) (Driver, error) {
		return stubDriver{profile: profile}, nil
	})

	drv, err := Open("STUB", "basic")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if drv.Profile() != "basic" {
		t.Fatalf("Profile() = %q, want %q", drv.Profile(), "basic")
	}
	if !HasFeature(drv, FeatureClock) || HasFeature(drv, FeatureStormCharge) {
		t.Fatalf("unexpected features %v", FeatureNames(drv))
	}

	RegisterProfiles("stub", func() []string { return []string{"basic"} })
	var found bool
	for _, entry := range List() {
		if entry.Name == "stub" {
			found = len(entry.Profiles) == 1 && entry.Profiles[0] == "basic"
		}
	}
	if !found {
		t.Fatalf("List() = %#v, want stub with profile basic", List())
	}

	_, err = Open("missing", "")
	if err == nil || !strings.Contains(err.Error(), "stub") {
		t.Fatalf("Open(missing) error = %v, want one listing the available drivers", err)
	}

	defer func() {
		if recover() == nil {
			t.Fatal("duplicate Register() should panic")
		}
	}()
	Register("stub", func(string) (Driver, error) { return stubDriver{}, nil })
}

func TestFeatureHelpersHandleNilDriver(t *testing.T) {
	if HasFeature(nil, FeatureClock) {
		t.Fatal("HasFeature(nil) = true")
	}
	if names := FeatureNames(nil); names == nil || len(names) != 0 {
		t.Fatalf("FeatureNames(nil) = %#v, want an empty slice", names)
	}
}
