// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gorbyo/heliodash/internal/batterygroup"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/registers"
)

// batteryGroupInterval is how often the computed groups follow their
// batteries.
const batteryGroupInterval = 5 * time.Second

// errComputedGroup is the error of a request to a group that is no device on
// a bus.
var errComputedGroup = errors.New("this battery group is computed from its batteries and has no registers of its own")

// batteryGroupLoop keeps the computed battery groups up to date.
func (a *App) batteryGroupLoop(ctx context.Context) error {
	ticker := time.NewTicker(batteryGroupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			a.updateBatteryGroups(a.GetConfig())
		}
	}
}

func (a *App) updateBatteryGroups(cfg config.Config) {
	for _, dev := range cfg.Devices {
		if dev.ComputedGroup() {
			a.updateBatteryGroup(cfg, dev.ID)
		}
	}
}

// updateBatteryGroup computes a group from its batteries' latest values. The
// group answers while every battery does. With one silent it keeps its last
// values and says which one, as a device that does not answer: a sum of the
// others would pass for a smaller battery.
func (a *App) updateBatteryGroup(cfg config.Config, id string) {
	group, err := a.device(id)
	if err != nil {
		return
	}
	drv, ok := group.driver.(*batterygroup.Driver)
	if !ok {
		return
	}

	var telemetry [][]registers.DecodedValue
	var lastSuccess time.Time // the oldest of theirs
	waiting := false
	for _, battery := range cfg.Batteries(id) {
		snapshot, _ := a.DeviceSnapshot(battery.ID)
		service := snapshot.Services["modbus"]
		if !service.Connected {
			if service.LastError != "" {
				group.state.SetServiceStatus("modbus", "error", false, fmt.Sprintf("%s: %s", battery.Name, service.LastError), time.Time{})
				return
			}
			waiting = true
			continue
		}
		if lastSuccess.IsZero() || service.LastSuccess.Before(lastSuccess) {
			lastSuccess = service.LastSuccess
		}
		telemetry = append(telemetry, snapshot.Telemetry)
	}
	if waiting {
		group.state.SetServiceStatus("modbus", "starting", false, "", time.Time{})
		return
	}
	group.state.UpsertTelemetry(drv.Values(telemetry))
	group.state.SetServiceStatus("modbus", "connected", true, "", lastSuccess)
}
