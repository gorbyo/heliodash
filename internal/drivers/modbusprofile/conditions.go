// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbusprofile

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// Condition holds when the raw value of a point is one of In, or none of
// Not. Exactly one of the two lists is set.
type Condition struct {
	Point string  `yaml:"point"`
	In    []int64 `yaml:"in,omitempty"`
	Not   []int64 `yaml:"not,omitempty"`
}

func (c Condition) holds(raw uint16) bool {
	if len(c.In) > 0 {
		return slices.Contains(c.In, int64(raw))
	}
	return !slices.Contains(c.Not, int64(raw))
}

// describe renders the point's current value for a message, by its label
// when the point has one.
func describe(reg registers.Register, raw uint16) string {
	if label, ok := reg.Enum[int64(raw)]; ok {
		return label
	}
	return strconv.Itoa(int(raw))
}

// checkCondition checks that a condition reads one holding register that the
// device answers.
func checkCondition(c Condition, catalog []registers.Register) error {
	reg, ok := registers.FindByID(catalog, c.Point)
	if !ok {
		return fmt.Errorf("the profile has no point %q", c.Point)
	}
	if reg.Synthetic || reg.WriteOnly || reg.Count != 1 || reg.Table == registers.TableInput {
		return fmt.Errorf("condition point %s must be a read holding register of one word", c.Point)
	}
	if (len(c.In) == 0) == (len(c.Not) == 0) {
		return fmt.Errorf("the condition on %s needs either in or not", c.Point)
	}
	return nil
}

// WriteCondition refuses writes to Points unless Require holds, for settings
// the device takes only in some modes: it would otherwise drop the write
// without an answer.
type WriteCondition struct {
	Points  []string  `yaml:"points"`
	Require Condition `yaml:"require"`
	// Message says why the write is refused.
	Message string `yaml:"message"`
}

func checkWriteConditions(conditions []WriteCondition, catalog []registers.Register) error {
	for _, c := range conditions {
		if len(c.Points) == 0 || c.Message == "" {
			return errors.New("write_conditions: each needs points and a message")
		}
		if err := checkCondition(c.Require, catalog); err != nil {
			return fmt.Errorf("write_conditions: %w", err)
		}
		for _, id := range c.Points {
			reg, ok := registers.FindByID(catalog, id)
			if !ok {
				return fmt.Errorf("write_conditions: the profile has no point %q", id)
			}
			if !reg.Writable {
				return fmt.Errorf("write_conditions: %s is not writable", id)
			}
		}
	}
	return nil
}

// checkConditions refuses a write to reg while a condition on it does not
// hold.
func (d *Driver) checkConditions(reg registers.Register, current driver.RawLookup) error {
	for _, c := range d.profile.WriteConditions {
		if !slices.Contains(c.Points, reg.ID) {
			continue
		}
		raw, err := current(c.Require.Point)
		if err != nil {
			return fmt.Errorf("%s: read %s: %w", reg.ID, c.Require.Point, err)
		}
		if !c.Require.holds(raw) {
			point, _ := registers.FindByID(d.profile.Catalog, c.Require.Point)
			return fmt.Errorf("%s: %s (%s is %s)", reg.ID, c.Message, c.Require.Point, describe(point, raw))
		}
	}
	return nil
}
