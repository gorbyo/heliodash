// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/httpapi"
	"github.com/gorbyo/heliodash/internal/registers"
)

var (
	errProfileCharging = errors.New("Profiles cannot be changed while a storm charge is active.")
	errProfileBuiltIn  = errors.New("This name belongs to a built-in profile: confirm that yours takes its place, or choose another name.")
)

// OwnProfiles lists the profiles in the user's folder.
func (a *App) OwnProfiles() []httpapi.OwnProfile {
	cfg := a.GetConfig()
	list := []httpapi.OwnProfile{}
	for _, own := range modbusprofile.OwnProfiles() {
		item := httpapi.OwnProfile{Name: own.Name, Saved: own.Saved, HasPrevious: own.HasPrevious, BuiltIn: own.BuiltIn, Devices: []string{}}
		if own.Saved {
			if profile, err := modbusprofile.Resolve(own.Name); err != nil {
				item.Error = err.Error()
			} else {
				item.Manufacturer, item.Model, item.Abstract = profile.Manufacturer, profile.Model, profile.Abstract
			}
			for _, dev := range cfg.Devices {
				if dev.Profile == own.Name {
					item.Devices = append(item.Devices, dev.Name)
				}
			}
		}
		list = append(list, item)
	}
	return list
}

// ProfileText returns the user's profile as it is, or a built-in one with
// its bases merged in.
func (a *App) ProfileText(name string) ([]byte, error) {
	if text := modbusprofile.UserSource(name); text != "" {
		return []byte(text), nil
	}
	return modbusprofile.Export(name)
}

// PreviousProfileText returns the user's profile before its last change, or
// before its removal.
func (a *App) PreviousProfileText(name string) ([]byte, error) {
	return modbusprofile.Previous(name)
}

// CheckProfile says what a change to a profile would do. It saves nothing.
func (a *App) CheckProfile(change httpapi.ProfileChange) (httpapi.ProfileReport, error) {
	if err := a.writable(); err != nil {
		return httpapi.ProfileReport{}, err
	}
	draft, err := profileDraft(change)
	if err != nil {
		return httpapi.ProfileReport{}, err
	}
	report, _, err := inspectDraft(draft, a.GetConfig())
	return report, err
}

func profileDraft(change httpapi.ProfileChange) (modbusprofile.Draft, error) {
	switch change.Action {
	case httpapi.ProfileSave:
		return modbusprofile.NewDraft(change.Name, []byte(change.Text))
	case httpapi.ProfileRemove:
		return modbusprofile.NewRemoval(change.Name)
	}
	return modbusprofile.Draft{}, fmt.Errorf("unknown action %q", change.Action)
}

// inspectDraft reports what draft does with the devices of cfg, and returns
// the new drivers of those it reaches by device ID.
func inspectDraft(draft modbusprofile.Draft, cfg config.Config) (httpapi.ProfileReport, map[string]driver.Driver, error) {
	own := modbusprofile.OwnProfile(draft.Name)
	report := httpapi.ProfileReport{
		Name:            draft.Name,
		Unchanged:       !draft.Removes() && own.Version == draft.Version(),
		ReplacesBuiltIn: !draft.Removes() && own.BuiltIn && !own.Saved,
		Writable:        []modbusprofile.WritablePoint{},
		Features:        []string{},
		Devices:         []string{},
		Breaks:          []httpapi.ProfileBreak{},
	}
	if draft.Removes() && !own.Saved {
		return report, nil, fmt.Errorf("there is no profile %s of your own", draft.Name)
	}
	if !draft.Removes() || own.BuiltIn {
		profile, err := draft.Resolve(draft.Name)
		if err != nil {
			return report, nil, err
		}
		describeProfile(&report, profile, draft.Name)
	}

	drivers := map[string]driver.Driver{}
	used := map[string]bool{}
	for _, dev := range cfg.Devices {
		if !draft.Affects(dev.Profile) {
			continue
		}
		used[dev.Profile] = true
		report.Devices = append(report.Devices, dev.Name)
		opened, err := draft.Open(dev.Profile)
		if err != nil {
			report.Breaks = append(report.Breaks, httpapi.ProfileBreak{Name: dev.Profile, Error: err.Error(), Device: dev.Name})
			continue
		}
		drivers[dev.ID] = opened.Device()
	}
	for _, name := range modbusprofile.Profiles() {
		if used[name] || name == draft.Name || !draft.Affects(name) {
			continue
		}
		if _, err := modbusprofile.Resolve(name); err != nil {
			continue // it does not load as it is
		}
		if _, err := draft.Open(name); err != nil {
			report.Breaks = append(report.Breaks, httpapi.ProfileBreak{Name: name, Error: err.Error()})
		}
	}
	return report, drivers, nil
}

// describeProfile fills in what the profile reads and may write, compared
// with the one saved under its name now.
func describeProfile(report *httpapi.ProfileReport, profile *modbusprofile.Profile, name string) {
	current, err := modbusprofile.Resolve(name)
	if err != nil {
		current = nil
	}
	report.Manufacturer, report.Model, report.Kind = profile.Manufacturer, profile.Model, profile.Kind
	report.Abstract = profile.Abstract
	report.Points = len(profile.Catalog)
	report.Writable = profile.Writable(current)
	if len(report.Writable) > 0 {
		report.WritesBefore = len(profile.WritePrepare)
	}
	if profile.Clock != nil {
		report.Features = append(report.Features, string(driver.FeatureClock))
	}
	if profile.GridCharge != nil {
		report.Features = append(report.Features, string(driver.FeatureStormCharge))
	}
	words := uint16(registers.MaxReadWords)
	if profile.MaxReadWords > 0 {
		words = profile.MaxReadWords
	}
	reads := func(points []registers.Register) int {
		return len(registers.BuildReadPlanWithLimits(points, profile.MaxReadGap, words))
	}
	report.FastReads = reads(registers.ByIDs(profile.Catalog, registers.GroupFast, profile.CriticalFast))
	report.SlowReads = reads(registers.ByGroup(profile.Catalog, registers.GroupSlow))
}

// ApplyProfile makes a change to a profile and has the devices that use it
// go by it at once. A change that would leave a device without a profile is
// refused before any file is touched.
func (a *App) ApplyProfile(change httpapi.ProfileChange) (httpapi.ProfileReport, error) {
	if err := a.writable(); err != nil {
		return httpapi.ProfileReport{}, err
	}
	a.profilesMu.Lock()
	defer a.profilesMu.Unlock()
	draft, err := profileDraft(change)
	if err != nil {
		return httpapi.ProfileReport{}, err
	}
	if draft.Removes() && change.Forever && !modbusprofile.OwnProfile(draft.Name).Saved {
		return httpapi.ProfileReport{Name: draft.Name}, a.forgetProfile(draft.Name)
	}
	report, drivers, err := inspectDraft(draft, a.GetConfig())
	if err != nil {
		return report, err
	}
	for _, broken := range report.Breaks {
		if broken.Device != "" {
			return report, fmt.Errorf("device %s: %s", broken.Device, broken.Error)
		}
	}
	if report.ReplacesBuiltIn && !change.ReplaceBuiltIn {
		return report, errProfileBuiltIn
	}
	if a.stormActive() {
		return report, errProfileCharging
	}
	if report.Unchanged {
		return report, nil
	}

	before := profileState(modbusprofile.OwnProfile(draft.Name))
	if err := draft.Save(); err != nil {
		return report, fmt.Errorf("save profile %s: %w", draft.Name, err)
	}
	after := profileState(modbusprofile.OwnProfile(draft.Name))
	a.useDrivers(drivers)
	if draft.Removes() && change.Forever {
		// The profile is gone by now, so a version left behind is no reason
		// to report a failure of the whole.
		if err := modbusprofile.Forget(draft.Name); err != nil {
			log.Printf("profile %s: the kept version was not deleted: %v", draft.Name, err)
		} else if after == "" {
			after = profileDeleted
		}
	}
	a.recordProfile(draft.Name, before, after)
	return report, nil
}

// profileDeleted stands in the audit log for a profile without a version
// left to restore.
const profileDeleted = "deleted"

// forgetProfile deletes the version kept of a removed profile.
func (a *App) forgetProfile(name string) error {
	kept, err := modbusprofile.Previous(name)
	if err != nil {
		return err
	}
	draft, err := modbusprofile.NewDraft(name, kept)
	if err != nil {
		return err
	}
	if err := modbusprofile.Forget(name); err != nil {
		return err
	}
	a.recordProfile(name, "own "+draft.Version(), profileDeleted)
	return nil
}

func (a *App) recordProfile(name, before, after string) {
	log.Printf("profile %s: %s -> %s", name, before, after)
	a.record([]history.Change{{Time: time.Now(), Kind: history.ChangeConfig, Source: history.System,
		ChangeData: history.ChangeData{Origin: string(originPanel), Item: "profiles[" + name + "]", Old: before, New: after}}})
}

// profileState names the version of a profile in use, for the audit log.
func profileState(own modbusprofile.Own) string {
	switch {
	case own.Saved:
		return "own " + own.Version
	case own.BuiltIn:
		return "built-in"
	}
	return ""
}

// useDrivers gives the devices the drivers of their changed profiles.
func (a *App) useDrivers(changed map[string]driver.Driver) {
	a.mu.Lock()
	drivers := make(map[string]driver.Driver, len(a.devices))
	for id, dev := range a.devices {
		drivers[id] = dev.driver
	}
	for id, drv := range changed {
		// A device whose profile was changed in the settings meanwhile
		// keeps that one.
		if i := slices.IndexFunc(a.cfg.Devices, func(d config.DeviceConfig) bool { return d.ID == id }); i >= 0 && a.cfg.Devices[i].Profile == drv.Profile() {
			drivers[id] = drv
		}
	}
	stopped := a.reconcileLocked(a.cfg, drivers)
	a.mu.Unlock()
	waitStopped(stopped)
}
