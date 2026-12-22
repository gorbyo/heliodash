// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package driver

import "github.com/gorbyo/heliodash/internal/registers"

// ReadPlan returns the reads of one poll cycle of group for d.
//
// A fast cycle reads only the driver's critical fast points, to keep it
// short. A slow cycle reads the slow points and every other fast point, so
// that no polled point is left unread.
func ReadPlan(d Driver, group registers.PollGroup) []registers.ReadRange {
	var gap uint16
	if planner, ok := d.(ReadPlanner); ok {
		gap = planner.MaxReadGap()
	}
	maxWords := uint16(registers.MaxReadWords)
	if limiter, ok := d.(ReadSizeLimiter); ok && limiter.MaxReadWords() > 0 {
		maxWords = min(limiter.MaxReadWords(), maxWords)
	}
	catalog := d.Catalog()
	critical := d.CriticalFastIDs()
	if group == registers.GroupFast {
		return registers.BuildReadPlanWithLimits(registers.ByIDs(catalog, group, critical), gap, maxWords)
	}

	isCritical := make(map[string]struct{}, len(critical))
	for _, id := range critical {
		isCritical[id] = struct{}{}
	}
	regs := registers.ByGroup(catalog, group)
	for _, reg := range registers.ByGroup(catalog, registers.GroupFast) {
		if _, ok := isCritical[reg.ID]; !ok {
			regs = append(regs, reg)
		}
	}
	return registers.BuildReadPlanWithLimits(regs, gap, maxWords)
}
