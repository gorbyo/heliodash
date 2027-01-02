// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package driver defines the contract between the HelioDash core and the code
// that knows a device.
//
// A Driver describes one device model: which data points it exposes, how they
// are encoded, and which optional capabilities it offers. The core (polling,
// state, MQTT, HTTP, automations) talks only to these interfaces and never to
// vendor-specific register addresses. Since v0.7.0 the profile engine in
// internal/drivers/modbusprofile is the only implementation: it builds a
// Driver from a device's YAML profile.
//
// Optional behaviour is expressed as separate interfaces (ClockController,
// WritePreparer, WriteValidator, ...). Callers discover it with a type
// assertion, so a driver implements only what the profile describes.
package driver

import (
	"fmt"
	"slices"
	"time"

	"github.com/gorbyo/heliodash/internal/inverterclock"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// Feature names a vendor-neutral capability that the core or the UI can turn
// on for a device.
type Feature string

const (
	// FeatureStormCharge marks devices that support managed grid charging to
	// a target SOC with automatic rollback.
	FeatureStormCharge Feature = "storm_charge"
	// FeatureClock marks devices whose real-time clock can be read and set.
	FeatureClock Feature = "clock"
)

// Kind is the role of a device in the installation.
type Kind string

const (
	KindInverter Kind = "inverter"
	KindBattery  Kind = "battery"
	KindMeter    Kind = "meter"
	KindOther    Kind = "other"
)

// Kinds lists the valid kinds.
func Kinds() []Kind { return []Kind{KindInverter, KindBattery, KindMeter, KindOther} }

// Info identifies the hardware behind a driver, for example in Home Assistant
// device registry entries.
type Info struct {
	Manufacturer string
	Model        string
	// Kind is the device's role; empty means KindOther.
	Kind Kind
	// Members is the profile of the batteries of a battery group, empty for a
	// device that is no group.
	Members string
}

// KindOf returns the kind of a driver's device, KindOther when unknown.
func KindOf(d Driver) Kind {
	if d == nil || d.Info().Kind == "" {
		return KindOther
	}
	return d.Info().Kind
}

// Protocol is what a device speaks on its bus.
type Protocol string

const (
	ProtocolModbus Protocol = "modbus"
	// ProtocolJBD is JBD's own protocol; its answers are laid out as
	// registers, see package jbd. It has no device address.
	ProtocolJBD Protocol = "jbd"
	// ProtocolPACE is PACE's protocol of ASCII frames, laid out as registers
	// by package pace. The slave ID is the number of the battery.
	ProtocolPACE Protocol = "pace"
	// ProtocolPI30 is protocol 30 of Voltronic Power, laid out as registers by
	// package pi30.
	ProtocolPI30 Protocol = "pi30"
	// ProtocolJKListen is what linked JK BMSes say to each other, laid out as
	// registers by package jk. The slave ID is the address of the battery,
	// 0 for the first one.
	ProtocolJKListen Protocol = "jk_listen"
	// ProtocolRFNLink is the line of linked batteries with RFN BMSes, laid out
	// as registers by package rfn. The first battery, slave ID 0, is asked for
	// its values; the others are heard as they answer to it, from 1.
	ProtocolRFNLink Protocol = "rfn_link"
	// ProtocolRFN is the protocol that linked RFN BMSes speak to each other, on
	// their CAN/RS485 port, where each of them answers HelioDash. Package rfn
	// lays it out as registers. The slave ID is the address of the battery, 0
	// for the first one.
	ProtocolRFN Protocol = "rfn"
	// ProtocolSeplosListen is what linked Seplos BMS V3 packs say to each other,
	// laid out as input registers by package seplos. The slave ID is the address
	// of the pack, 1 for the first one.
	ProtocolSeplosListen Protocol = "seplos_listen"
)

// IsModbus reports whether p is Modbus, which an empty one stands for too.
func (p Protocol) IsModbus() bool { return p == "" || p == ProtocolModbus }

// Linked reports whether a bus of p is a line on which linked batteries talk to
// each other. Nothing may be sent there but what the protocol has a place for.
func (p Protocol) Linked() bool {
	return p == ProtocolJKListen || p == ProtocolRFNLink || p == ProtocolSeplosListen
}

// ProtocolTeller is implemented by drivers whose devices may speak something
// other than Modbus.
type ProtocolTeller interface {
	Protocol() Protocol
}

// ProtocolOf returns the protocol of a driver's device, ProtocolModbus when
// it names none.
func ProtocolOf(d Driver) Protocol {
	if teller, ok := d.(ProtocolTeller); ok && teller.Protocol() != "" {
		return teller.Protocol()
	}
	return ProtocolModbus
}

// Driver describes one hardware family in one configured profile.
type Driver interface {
	// Name names the engine behind the driver, "modbus" for profiles. The
	// storm charge recovery file records it.
	Name() string
	// Profile is the canonical hardware profile within the driver.
	Profile() string
	// Info identifies the device model.
	Info() Info
	// Catalog lists every data point of the device, polled or not.
	Catalog() []registers.Register
	// CriticalFastIDs lists fast-group points that must be read on every
	// fast poll cycle.
	CriticalFastIDs() []string
	// Features lists the optional capabilities of the device.
	Features() []Feature
}

// HasFeature reports whether d offers feature.
func HasFeature(d Driver, feature Feature) bool {
	if d == nil {
		return false
	}
	return slices.Contains(d.Features(), feature)
}

// FeatureNames returns the features of d as strings, for APIs and the UI.
func FeatureNames(d Driver) []string {
	if d == nil {
		return []string{}
	}
	features := d.Features()
	names := make([]string, 0, len(features))
	for _, f := range features {
		names = append(names, string(f))
	}
	return names
}

// WordIO gives drivers serialized, verified access to blocks of 16-bit
// registers, for protocol features that do not fit the point catalog.
type WordIO interface {
	ReadHoldingWords(address, count uint16) ([]uint16, error)
	WriteHoldingWords(address uint16, values []uint16) error
}

// ReadbackError says that a block written was taken without an error but reads
// back otherwise.
type ReadbackError struct {
	Address uint16
	// Offset is the first word that differs, from Address.
	Offset      int
	Wrote, Read uint16
}

func (e *ReadbackError) Error() string {
	return fmt.Sprintf("write 0x%04X readback mismatch at offset %d: wrote %d, read %d", e.Address, e.Offset, e.Wrote, e.Read)
}

// SingleRegisterWriter writes one raw 16-bit register without verification.
type SingleRegisterWriter interface {
	WriteSingleRegister(address, value uint16) ([]byte, error)
}

// StepTimeout runs step with the bus waiting at most d for an answer, where
// the transport allows it, instead of the bus timeout. A d of 0 keeps the
// bus timeout.
type StepTimeout func(d time.Duration, step func())

// WritePreparer is implemented by drivers whose devices need a protocol step,
// such as an unlock command, before every write. A step that may get no
// answer on some links runs through within with a shorter timeout.
type WritePreparer interface {
	PrepareWrite(w SingleRegisterWriter, within StepTimeout)
}

// RawLookup returns the current raw value of a point by ID, from the latest
// telemetry or, if missing, by reading the device.
type RawLookup func(id string) (uint16, error)

// WriteValidator is implemented by drivers that enforce cross-point rules,
// such as ordering between battery thresholds, before a write is sent.
type WriteValidator interface {
	ValidateWrite(reg registers.Register, encoded uint16, current RawLookup) error
}

// TelemetryDeriver is implemented by drivers that compute vendor-specific
// synthetic values, in addition to the generic canonical rules of package
// metrics. Each call returns a fresh deriver with its own state.
type TelemetryDeriver interface {
	NewTelemetryDeriver() metrics.Deriver
}

// NewDeriver returns the telemetry deriver for d: the generic canonical rules
// for its catalog plus its own derivations, if it has any.
func NewDeriver(d Driver) metrics.Deriver {
	var extra []metrics.Deriver
	if td, ok := d.(TelemetryDeriver); ok {
		extra = append(extra, td.NewTelemetryDeriver())
	}
	return metrics.NewDeriver(d.Catalog(), extra...)
}

// ReadPlanner is implemented by drivers whose devices answer reads of unused
// addresses, so that nearby points can be read in one request.
type ReadPlanner interface {
	// MaxReadGap is the largest number of unused registers one read may
	// span between two points.
	MaxReadGap() uint16
}

// ReadSizeLimiter is implemented by drivers whose devices answer fewer
// registers per read than the Modbus limit of registers.MaxReadWords.
type ReadSizeLimiter interface {
	// MaxReadWords is the largest number of registers one read may span.
	MaxReadWords() uint16
}

// RequestPacer is implemented by drivers whose devices need a rest before the
// next request.
type RequestPacer interface {
	// RequestPause is the least time between the end of one exchange on the
	// bus and the next request to the device.
	RequestPause() time.Duration
}

// RequestPauseOf returns the pause the driver's device needs, 0 when it names
// none.
func RequestPauseOf(d Driver) time.Duration {
	if pacer, ok := d.(RequestPacer); ok {
		return pacer.RequestPause()
	}
	return 0
}

// ClockController is implemented by drivers that can read and set the device
// clock.
type ClockController interface {
	ReadClock(io WordIO) (inverterclock.DateTime, error)
	SetClock(io WordIO, value inverterclock.DateTime) (inverterclock.DateTime, error)
}

// ClockSyncLimiter is implemented by clock controllers that set how far off
// a clock a sync may correct; beyond it the difference is taken for a time
// zone mismatch, not drift. Without it the limit is 15 minutes.
type ClockSyncLimiter interface {
	MaxClockSyncOffset() time.Duration
}

// GroupMembers are the batteries of a group, each a device that can be read
// on its own: Count of them with one profile, at addresses from FirstSlave.
type GroupMembers struct {
	Profile    string `json:"profile"`
	Count      int    `json:"count"`
	FirstSlave uint8  `json:"firstSlave"`
}

// GroupReporter is implemented by drivers whose devices are battery groups
// that know their batteries. ok is false when that is not known.
type GroupReporter interface {
	GroupMembers(t Telemetry) (members GroupMembers, ok bool)
}

// BatteryFullReporter is implemented by drivers whose devices tell when
// they have charged the battery full, such as by a float charge stage. The
// ampere-hour counter resets to full then.
type BatteryFullReporter interface {
	BatteryFull(t Telemetry) (full, known bool)
}

// FaultReporter is implemented by drivers whose devices report their own
// faults. The faults are codes or short names, for the owner; known is false
// while the device's state is not.
type FaultReporter interface {
	Faults(t Telemetry) (faults []string, known bool)
}

// ClockDriftReporter is implemented by clock controllers that publish the
// clock's drift as a point: seconds ahead of HelioDash's clock, negative
// when it lags. Automatic clock correction needs it.
type ClockDriftReporter interface {
	// ClockDriftPoint returns the point's ID, empty when there is none.
	ClockDriftPoint() string
}
