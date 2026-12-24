// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/inverterclock"
	modbussvc "github.com/gorbyo/heliodash/internal/modbus"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/stormcharge"
)

// origin is what asked for a change, for the audit log.
type origin string

const (
	originPanel       origin = "panel"
	originMQTT        origin = "mqtt"
	originStormCharge origin = "storm_charge"
	originClockSync   origin = "clock_sync"
)

// How a write to a device went.
const (
	writeConfirmed = "confirmed" // read back as written
	writeSent      = "sent"      // an action, which cannot be read back
	writeNotSent   = "not_sent"  // refused before anything was sent
	writeFailed    = "failed"
	// writeFollowed marks a point the device changed by itself along with
	// the one written.
	writeFollowed = "followed"
)

// auditTimeout is how long a change waits to be recorded.
const auditTimeout = 5 * time.Second

// deviceChange is an entry for a write to a device.
func (a *App) deviceChange(by origin, deviceID string, at time.Time, data history.ChangeData) history.Change {
	data.Origin = string(by)
	if dev, ok := a.GetConfig().Device(deviceID); ok {
		data.Device = dev.Name
	}
	return history.Change{Time: at, Kind: history.ChangeWrite, Source: deviceID, ChangeData: data}
}

// record stores changes in the audit log. The change itself is done by then,
// so an error is only logged.
func (a *App) record(changes []history.Change) {
	a.mu.RLock()
	store := a.history
	a.mu.RUnlock()
	if store == nil || len(changes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), auditTimeout)
	defer cancel()
	if err := store.AddChanges(ctx, changes); err != nil {
		log.Printf("audit log: %v", err)
	}
}

// writeResult names how a write ended.
func writeResult(err error, writeOnly bool) (result, detail string) {
	var notSent *modbussvc.NotSentError
	switch {
	case err == nil && writeOnly:
		return writeSent, ""
	case err == nil:
		return writeConfirmed, ""
	case errors.As(err, &notSent), errors.Is(err, ErrInformationMode), errors.Is(err, errManagedPoint):
		return writeNotSent, err.Error()
	}
	return writeFailed, err.Error()
}

// auditedWrite runs write, which writes value to a point, and records it.
func (a *App) auditedWrite(by origin, deviceID, id string, value any, write func() error) error {
	dev, err := a.device(deviceID)
	if err != nil {
		// Nothing to record it for; write says what is wrong.
		return write()
	}
	reg, ok := registers.FindByID(dev.driver.Catalog(), id)
	if !ok {
		reg = registers.Register{ID: id}
	}
	before := dev.state.Snapshot()
	err = write()
	after := dev.state.Snapshot()

	now := time.Now()
	change := func(point registers.Register, data history.ChangeData) history.Change {
		data.Item, data.Name, data.Unit = point.ID, point.Name, point.Unit
		return a.deviceChange(by, deviceID, now, data)
	}
	main := history.ChangeData{New: renderWrite(reg, value)}
	main.Result, main.Detail = writeResult(err, reg.WriteOnly)
	if old, ok := before.Value(id); ok && !reg.WriteOnly {
		main.Old = old.Rendered
	}
	changes := []history.Change{change(reg, main)}
	if err == nil {
		for _, otherID := range reg.AlsoChanges {
			other, ok := registers.FindByID(dev.driver.Catalog(), otherID)
			was, hadIt := before.Value(otherID)
			is, hasIt := after.Value(otherID)
			if ok && hadIt && hasIt && was.Rendered != is.Rendered {
				changes = append(changes, change(other, history.ChangeData{Old: was.Rendered, New: is.Rendered, Result: writeFollowed}))
			}
		}
	}
	a.record(changes)
	return err
}

// renderWrite shows a value to write as the point shows it.
func renderWrite(reg registers.Register, value any) string {
	if encoded, err := reg.EncodeWrite(value); err == nil {
		if decoded, err := reg.Decode([]uint16{encoded}, time.Time{}); err == nil {
			return decoded.Rendered
		}
	}
	return fmt.Sprint(value)
}

// auditedWords writes a block of registers that is no point of the catalog,
// such as a charging schedule, and records it by its address.
func (a *App) auditedWords(by origin, dev *device, address uint16, values []uint16) error {
	err := dev.modbus.WriteHoldingWords(address, values)
	data := history.ChangeData{Item: fmt.Sprintf("0x%04X", address), New: fmt.Sprint(values)}
	data.Result, data.Detail = writeResult(err, false)
	a.record([]history.Change{a.deviceChange(by, dev.modbus.DeviceID(), time.Now(), data)})
	return err
}

// recordClock records a clock set from before, if known, to wanted, or to
// written once read back.
func (a *App) recordClock(by origin, deviceID string, before, wanted, written inverterclock.DateTime, err error) {
	if err != nil {
		written = wanted
	}
	data := history.ChangeData{Item: "clock", Name: "Inverter clock", Old: clockText(before), New: clockText(written)}
	data.Result, data.Detail = writeResult(err, false)
	a.record([]history.Change{a.deviceChange(by, deviceID, time.Now(), data)})
}

func clockText(c inverterclock.DateTime) string {
	if c.Year == 0 {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d %02d:%02d:%02d", c.Year, c.Month, c.Day, c.Hour, c.Minute, c.Second)
}

// configChanges lists what cfg changes in the configuration.
func (a *App) configChanges(cfg config.Config) []config.Change {
	changes, err := config.Changes(a.GetConfig(), cfg)
	if err != nil {
		log.Printf("configuration changes could not be listed: %v", err)
	}
	return changes
}

// recordConfig logs and records saved changes of the configuration.
func (a *App) recordConfig(by origin, changes []config.Change) {
	now := time.Now()
	entries := make([]history.Change, 0, len(changes))
	for _, c := range changes {
		log.Printf("configuration changed: %s", c)
		entries = append(entries, history.Change{Time: now, Kind: history.ChangeConfig, Source: history.System,
			ChangeData: history.ChangeData{Origin: string(by), Item: c.Key, Old: c.Old, New: c.New}})
	}
	a.record(entries)
}

// AuditLog returns at most limit changes between from and to, the latest
// first, of one source or, with an empty one, of all.
func (a *App) AuditLog(ctx context.Context, source string, from, to time.Time, limit int) ([]history.Change, error) {
	return a.history.Changes(ctx, source, from, to, limit)
}

// mqttCommands is the app as MQTT sees it: what comes from there is recorded
// as such.
type mqttCommands struct{ *App }

func (m mqttCommands) WriteRegister(deviceID, id string, value any) error {
	return m.writeRegister(originMQTT, deviceID, id, value)
}

func (m mqttCommands) UpdateStormChargeSettings(settings stormcharge.Settings) error {
	return m.updateStormChargeSettings(originMQTT, settings)
}

func (m mqttCommands) StartStormCharge(settings stormcharge.Settings) error {
	return m.startStormCharge(originMQTT, settings)
}

func (m mqttCommands) UpdateChargePlans(update func(*config.StormChargeConfig)) error {
	return m.updateChargePlans(originMQTT, update)
}

func (m mqttCommands) SyncInverterClock(deviceID string) (inverterclock.DateTime, error) {
	return m.syncInverterClock(originMQTT, deviceID)
}
