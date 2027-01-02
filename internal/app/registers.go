// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"time"

	"github.com/gorbyo/heliodash/internal/httpapi"
	"github.com/gorbyo/heliodash/internal/registers"
)

// ReadRegisters reads any registers of a device and names those its profile
// knows. It only reads, so the information mode allows it.
func (a *App) ReadRegisters(deviceID string, table registers.Table, address, count uint16) (httpapi.RegisterReading, error) {
	dev, err := a.device(deviceID)
	if err != nil {
		return httpapi.RegisterReading{}, err
	}
	if dev.modbus == nil {
		return httpapi.RegisterReading{}, errComputedGroup
	}
	words, err := dev.modbus.ReadWords(table, address, count)
	if err != nil {
		return httpapi.RegisterReading{}, err
	}
	now := time.Now()
	return httpapi.RegisterReading{
		ReadAt: now, Address: address, Words: words,
		Points: knownPoints(dev.driver.Catalog(), table, address, words, now),
	}, nil
}

// knownPoints returns the points that start within the words read from
// address, with their value when all of their registers were read.
func knownPoints(catalog []registers.Register, table registers.Table, address uint16, words []uint16, now time.Time) []httpapi.KnownPoint {
	points := []httpapi.KnownPoint{}
	for _, reg := range catalog {
		from := int(reg.Address) - int(address)
		if reg.Synthetic || reg.ReadTable() != table || from < 0 || from >= len(words) {
			continue
		}
		point := httpapi.KnownPoint{Address: reg.Address, Count: reg.Count, ID: reg.ID, Name: reg.Name, Unit: reg.Unit}
		if to := from + int(reg.Count); !reg.WriteOnly && to <= len(words) {
			if value, err := reg.Decode(words[from:to], now); err == nil {
				point.Rendered = value.Rendered
			}
		}
		points = append(points, point)
	}
	return points
}
