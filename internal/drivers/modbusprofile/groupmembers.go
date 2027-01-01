// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"fmt"
	"strings"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// GroupMembers says how the batteries of a battery group are read one by
// one: the profile of each and, where the group tells, the point with their
// number and the address of the first, with the others at the addresses after
// it. An empty one takes that of the base away.
type GroupMembers struct {
	Profile    string `yaml:"profile,omitempty"`
	Count      string `yaml:"count,omitempty"`
	FirstSlave uint8  `yaml:"first_slave,omitempty"`
	// FirstIsRemainder is for a group whose first battery speaks for all, and
	// never for itself alone.
	FirstIsRemainder bool `yaml:"first_is_remainder,omitempty"`
}

func checkGroupMembers(members *GroupMembers, kind driver.Kind, catalog []registers.Register) error {
	if members == nil || *members == (GroupMembers{}) {
		return nil
	}
	if kind != driver.KindBattery {
		return fmt.Errorf("group_members: only a profile of kind %s has them", driver.KindBattery)
	}
	vendor, model, _ := strings.Cut(members.Profile, "/")
	if !validPart(vendor) || !validPart(model) {
		return fmt.Errorf("group_members: profile %q must name vendor/model", members.Profile)
	}
	if members.Count == "" {
		return nil
	}
	if _, ok := registers.FindByID(catalog, members.Count); !ok {
		return fmt.Errorf("group_members: the profile has no point %q", members.Count)
	}
	return nil
}

var _ driver.GroupReporter = (*Driver)(nil)

// GroupMembers returns the batteries the group consists of; ok is false when
// the profile does not say or their number has not been read yet.
func (d *Driver) GroupMembers(t driver.Telemetry) (driver.GroupMembers, bool) {
	spec := d.profile.GroupMembers
	if spec == nil || spec.Count == "" {
		return driver.GroupMembers{}, false
	}
	value, ok := t.Value(spec.Count)
	if !ok {
		return driver.GroupMembers{}, false
	}
	count, ok := value.Float()
	first := max(spec.FirstSlave, 1)
	// 247 is the last Modbus address; more is a misread number.
	if !ok || count < 1 || count > float64(247-int(first)+1) {
		return driver.GroupMembers{}, false
	}
	return driver.GroupMembers{Profile: spec.Profile, Count: int(count), FirstSlave: first}, true
}
