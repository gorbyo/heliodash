// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package modbusprofile implements the generic "modbus" driver: a device
// described entirely by a YAML profile of Modbus registers. It needs no Go
// code per device. Vendor behaviour comes from blocks a profile switches on,
// such as writes before every write and rules between settings.
package modbusprofile

import (
	"embed"
	"fmt"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// Name is what Driver.Name returns for every profile.
const Name = "modbus"

const fileExt = ".yaml"

//go:embed profiles/*/*.yaml
var builtin embed.FS

var (
	dirMu sync.RWMutex
	dir   string
)

// SetDir sets the directory searched for user profiles. A profile there
// takes precedence over a built-in profile of the same name.
func SetDir(path string) {
	dirMu.Lock()
	defer dirMu.Unlock()
	dir = path
}

// Dir returns the directory searched for user profiles.
func Dir() string {
	dirMu.RLock()
	defer dirMu.RUnlock()
	return dir
}

// Driver is a device described by a profile.
type Driver struct {
	name    string
	profile *Profile
}

var (
	_ driver.Driver           = (*Driver)(nil)
	_ driver.ProtocolTeller   = (*Driver)(nil)
	_ driver.ReadPlanner      = (*Driver)(nil)
	_ driver.ReadSizeLimiter  = (*Driver)(nil)
	_ driver.RequestPacer     = (*Driver)(nil)
	_ driver.WritePreparer    = (*Driver)(nil)
	_ driver.WriteValidator   = (*Driver)(nil)
	_ driver.TelemetryDeriver = (*Driver)(nil)
	_ driver.ClockController  = (*Driver)(nil)
	_ driver.ClockSyncLimiter = (*Driver)(nil)

	_ driver.ClockDriftReporter = (*Driver)(nil)
)

// Open loads the profile called name, vendor/model, from the user
// directory or the built-in profiles, with the profiles it extends.
// Abstract profiles are refused: they are only bases for others.
func Open(name string) (*Driver, error) {
	normalized, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	profile, err := Resolve(normalized)
	if err != nil {
		return nil, err
	}
	return newDriver(normalized, profile)
}

func newDriver(name string, profile *Profile) (*Driver, error) {
	if profile.Abstract {
		return nil, fmt.Errorf("profile %s is only a base for other profiles; available: %s", name, availableText())
	}
	return &Driver{name: name, profile: profile}, nil
}

func (d *Driver) Name() string    { return Name }
func (d *Driver) Profile() string { return d.name }

func (d *Driver) Info() driver.Info {
	info := driver.Info{Manufacturer: d.profile.Manufacturer, Model: d.profile.Model, Kind: d.profile.Kind}
	if members := d.profile.GroupMembers; members != nil {
		info.Members, info.FirstIsRemainder = members.Profile, members.FirstIsRemainder
	}
	return info
}

// Protocol returns what the device speaks.
func (d *Driver) Protocol() driver.Protocol { return d.profile.Protocol }

// Catalog returns a copy of the profile's points.
func (d *Driver) Catalog() []registers.Register {
	return append([]registers.Register(nil), d.profile.Catalog...)
}

func (d *Driver) CriticalFastIDs() []string {
	return append([]string(nil), d.profile.CriticalFast...)
}

// MaxReadWords returns the profile's max_read_words, 0 when it sets none.
func (d *Driver) MaxReadWords() uint16 { return d.profile.MaxReadWords }

// MaxReadGap returns the profile's max_read_gap.
func (d *Driver) MaxReadGap() uint16 { return d.profile.MaxReadGap }

// RequestPause returns the profile's request_pause_ms.
func (d *Driver) RequestPause() time.Duration { return d.profile.RequestPause }

// Resolve returns the profile called name with its bases merged in, built
// in or in the user's profile folder, abstract ones included.
func Resolve(name string) (*Profile, error) {
	normalized, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	data, source, err := readProfile(normalized)
	if err != nil {
		return nil, err
	}
	profile, err := parse(data, vendorOf(normalized), readProfile)
	if err != nil {
		return nil, fmt.Errorf("profile %s (%s): %w", normalized, source, err)
	}
	return profile, nil
}

// OpenDevice opens the profile called name and returns the driver the core
// uses for a device.
func OpenDevice(name string) (driver.Driver, error) {
	d, err := Open(name)
	if err != nil {
		return nil, err
	}
	return d.Device(), nil
}

// Device returns the driver the core uses: d itself, or, when the profile
// has grid_charge, d with driver.GridChargeController.
func (d *Driver) Device() driver.Driver {
	if d.profile.GridCharge != nil {
		return &gridChargeDriver{Driver: d}
	}
	return d
}

// Features lists clock and storm_charge when the profile has their blocks.
func (d *Driver) Features() []driver.Feature {
	var features []driver.Feature
	if d.profile.clock != nil {
		features = append(features, driver.FeatureClock)
	}
	if d.profile.GridCharge != nil {
		features = append(features, driver.FeatureStormCharge)
	}
	return features
}
