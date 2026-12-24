// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"maps"
	"slices"

	"github.com/gorbyo/heliodash/internal/registers"
)

// How a writable point compares with the profile now in use.
const (
	PointNew     = "new"
	PointChanged = "changed"
)

// WritablePoint is a point a profile lets HelioDash write to the device.
type WritablePoint struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Address uint16   `json:"address"`
	Unit    string   `json:"unit,omitempty"`
	Min     float64  `json:"min"`
	Max     float64  `json:"max"`
	Options []string `json:"options,omitempty"`
	// Action marks a command, such as a reset, rather than a setting.
	Action bool `json:"action,omitempty"`
	// Change is PointNew, PointChanged or empty.
	Change string `json:"change,omitempty"`
}

// Writable lists the points p can write, those that differ from current
// first; current is nil when no profile of the name is in use.
func (p *Profile) Writable(current *Profile) []WritablePoint {
	list := []WritablePoint{}
	for _, reg := range p.Catalog {
		if !reg.Writable {
			continue
		}
		point := WritablePoint{
			ID: reg.ID, Name: reg.Name, Address: reg.Address, Unit: reg.Unit,
			Min: reg.WriteMin, Max: reg.WriteMax, Action: reg.WriteOnly,
		}
		for _, raw := range slices.Sorted(maps.Keys(reg.Enum)) {
			point.Options = append(point.Options, reg.Enum[raw])
		}
		if current != nil {
			point.Change = writeChange(reg, current.Catalog)
		}
		list = append(list, point)
	}
	slices.SortStableFunc(list, func(a, b WritablePoint) int {
		return changeOrder(a.Change) - changeOrder(b.Change)
	})
	return list
}

func changeOrder(change string) int {
	return slices.Index([]string{PointNew, PointChanged, ""}, change)
}

// writeChange compares what a write to reg sends with the same point of
// catalog.
func writeChange(reg registers.Register, catalog []registers.Register) string {
	old, ok := registers.FindByID(catalog, reg.ID)
	switch {
	case !ok || !old.Writable:
		return PointNew
	case old.Address != reg.Address || old.Type != reg.Type || old.Scale != reg.Scale || old.Offset != reg.Offset ||
		old.WriteMin != reg.WriteMin || old.WriteMax != reg.WriteMax || old.WriteStep != reg.WriteStep ||
		old.WriteOnly != reg.WriteOnly || !maps.Equal(old.Enum, reg.Enum):
		return PointChanged
	}
	return ""
}
