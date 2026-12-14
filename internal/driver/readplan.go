package driver

import "github.com/gorbyo/solargo/internal/registers"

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
	catalog := d.Catalog()
	critical := d.CriticalFastIDs()
	if group == registers.GroupFast {
		return registers.BuildReadPlanWithGap(registers.ByIDs(catalog, group, critical), gap)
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
	return registers.BuildReadPlanWithGap(regs, gap)
}
