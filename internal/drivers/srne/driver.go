// Package srne implements the SolarGo driver for SRNE inverters that speak
// the SRNE Modbus protocol.
package srne

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gorbyo/solargo/internal/driver"
	"github.com/gorbyo/solargo/internal/inverterclock"
	"github.com/gorbyo/solargo/internal/registers"
)

// Name is the registry name of this driver.
const Name = "srne"

const (
	// unlockRegisterAddress must be written before every write; the
	// inverter acknowledges it with Modbus exception 5 on some firmware.
	unlockRegisterAddress = 0xE203

	clockAddress = 0x020C
	clockWords   = 3

	batterySOCThresholdGap uint16 = 5
)

func init() {
	driver.Register(Name, func(profile string) (driver.Driver, error) {
		return New(profile)
	})
	driver.RegisterProfiles(Name, Profiles)
}

// Driver is the SRNE driver for one hardware profile.
type Driver struct {
	profile string
	catalog []registers.Register
}

var (
	_ driver.Driver          = (*Driver)(nil)
	_ driver.WritePreparer   = (*Driver)(nil)
	_ driver.WriteValidator  = (*Driver)(nil)
	_ driver.ClockController = (*Driver)(nil)

	_ driver.RetiredPointsProvider = (*Driver)(nil)
	_ driver.ReadPlanner           = (*Driver)(nil)
	_ driver.ReadSizeLimiter       = (*Driver)(nil)
)

// maxReadWords is the protocol's limit on registers per read; a longer read
// fails with exception 0x0A.
const maxReadWords = 32

// New creates an SRNE driver for profile, which may be a legacy alias.
func New(profile string) (*Driver, error) {
	normalized, err := NormalizeProfile(profile)
	if err != nil {
		return nil, err
	}
	return &Driver{
		profile: normalized,
		catalog: catalogForProfile(normalized),
	}, nil
}

func (d *Driver) Name() string    { return Name }
func (d *Driver) Profile() string { return d.profile }

func (d *Driver) Info() driver.Info {
	return driver.Info{Manufacturer: "SRNE", Model: "SRNE Inverter", Kind: driver.KindInverter}
}

// Catalog returns a copy of the profile's register catalog.
func (d *Driver) Catalog() []registers.Register {
	return append([]registers.Register(nil), d.catalog...)
}

func (d *Driver) CriticalFastIDs() []string {
	return criticalFastIDs(d.profile)
}

// MaxReadWords keeps every read within the protocol's 32 registers.
func (d *Driver) MaxReadWords() uint16 { return maxReadWords }

// MaxReadGap lets ASP reads span the unused registers between nearby points.
// The firmware rejects any read that includes an unsupported register, so
// this holds only for the ASP, whose every resulting read was checked on
// live units; see aspMaxReadGap.
func (d *Driver) MaxReadGap() uint16 {
	if d.profile == ProfileASP {
		return aspMaxReadGap
	}
	return 0
}

func (d *Driver) Features() []driver.Feature {
	features := []driver.Feature{driver.FeatureClock}
	if d.profile == ProfileSPIH3P {
		features = append(features, driver.FeatureStormCharge)
	}
	return features
}

// RetiredPoints lists the points older releases published for the profile
// and this one no longer does. The SPI H3P drops the HESP grid controls:
// older releases exposed them on every three-phase profile, but the SPI H3P
// is off-grid and has no such controls. The ASP drops the battery energy
// estimates in favour of the inverter's own kWh counters.
func (d *Driver) RetiredPoints() []registers.Register {
	if d.profile == ProfileASP {
		return aspRetired()
	}
	if d.profile != ProfileSPIH3P {
		return nil
	}
	return []registers.Register{
		gridOperatingModeRegister(),
		onGridMaxPowerRegister(),
		zeroExportPowerRegister(),
	}
}

// PrepareWrite sends the SRNE unlock command that precedes every write.
// Failures are logged only: the following write reports the real outcome.
func (d *Driver) PrepareWrite(w driver.SingleRegisterWriter) {
	if _, err := w.WriteSingleRegister(unlockRegisterAddress, 0); err != nil {
		if isAcknowledgeException(err) {
			log.Printf("modbus unlock acknowledged address=0x%04X", unlockRegisterAddress)
		} else {
			log.Printf("modbus unlock write failed address=0x%04X err=%v", unlockRegisterAddress, err)
		}
	}
	time.Sleep(100 * time.Millisecond)
}

func isAcknowledgeException(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "exception '5'")
}

// ValidateWrite keeps the battery SOC thresholds in the order the inverter
// firmware expects: cut-off < low alarm < discharge start, and stop <= start.
// It keeps the charge voltages in order too: recharge < float <= boost <
// overvoltage protection; and the discharge voltages: limit < over-discharge
// < under-voltage alarm < recovery.
func (d *Driver) ValidateWrite(reg registers.Register, encoded uint16, current driver.RawLookup) error {
	switch reg.ID {
	case "discharge_limit_voltage":
		return requireAbove(current, "over_discharge_voltage", encoded, reg)
	case "over_discharge_voltage":
		if err := requireBelow(current, "discharge_limit_voltage", encoded, reg); err != nil {
			return err
		}
		return requireAbove(current, "battery_undervoltage_alarm", encoded, reg)
	case "battery_undervoltage_alarm":
		if err := requireBelow(current, "over_discharge_voltage", encoded, reg); err != nil {
			return err
		}
		return requireAbove(current, "battery_recovery_voltage", encoded, reg)
	case "battery_recovery_voltage":
		return requireBelow(current, "battery_undervoltage_alarm", encoded, reg)
	case "boost_charge_voltage":
		if err := requireAtMost(current, "float_charge_voltage", encoded, reg); err != nil {
			return err
		}
		return requireAbove(current, "charge_overvoltage", encoded, reg)
	case "float_charge_voltage":
		if err := requireBelow(current, "boost_return_voltage", encoded, reg); err != nil {
			return err
		}
		return requireAtLeast(current, "boost_charge_voltage", encoded, reg)
	case "boost_return_voltage":
		return requireAbove(current, "float_charge_voltage", encoded, reg)
	case "battery_discharge_cutoff_soc":
		alarmValue, err := current("battery_low_soc_alarm")
		if err != nil {
			return err
		}
		if encoded+batterySOCThresholdGap > alarmValue {
			return fmt.Errorf(
				"battery_discharge_cutoff_soc must be at least %d percentage points below battery_low_soc_alarm (%d%%)",
				batterySOCThresholdGap,
				alarmValue,
			)
		}
	case "battery_low_soc_alarm":
		cutoffValue, err := current("battery_discharge_cutoff_soc")
		if err != nil {
			return err
		}
		if encoded < cutoffValue+batterySOCThresholdGap {
			return fmt.Errorf(
				"battery_low_soc_alarm must be at least %d percentage points above battery_discharge_cutoff_soc (%d%%)",
				batterySOCThresholdGap,
				cutoffValue,
			)
		}
		startValue, err := current("battery_discharge_start")
		if err != nil {
			return err
		}
		if encoded+batterySOCThresholdGap > startValue {
			return fmt.Errorf(
				"battery_low_soc_alarm must be at least %d percentage points below battery_discharge_start (%d%%)",
				batterySOCThresholdGap,
				startValue,
			)
		}
	case "battery_discharge_stop":
		startValue, err := current("battery_discharge_start")
		if err != nil {
			return err
		}
		if encoded > startValue {
			return fmt.Errorf("battery_discharge_stop must be less than or equal to battery_discharge_start (%d%%)", startValue)
		}
	case "battery_discharge_start":
		stopValue, err := current("battery_discharge_stop")
		if err != nil {
			return err
		}
		if encoded < stopValue {
			return fmt.Errorf("battery_discharge_start must be greater than or equal to battery_discharge_stop (%d%%)", stopValue)
		}
		alarmValue, err := current("battery_low_soc_alarm")
		if err != nil {
			return err
		}
		if encoded < alarmValue+batterySOCThresholdGap {
			return fmt.Errorf(
				"battery_discharge_start must be at least %d percentage points above battery_low_soc_alarm (%d%%)",
				batterySOCThresholdGap,
				alarmValue,
			)
		}
	}

	return nil
}

// ReadClock reads the inverter's local wall clock.
func (d *Driver) ReadClock(io driver.WordIO) (inverterclock.DateTime, error) {
	words, err := io.ReadHoldingWords(clockAddress, clockWords)
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	return inverterclock.Decode(words)
}

// SetClock writes the inverter's local wall clock and returns the value read
// back from the device.
func (d *Driver) SetClock(io driver.WordIO, value inverterclock.DateTime) (inverterclock.DateTime, error) {
	words, err := inverterclock.Encode(value)
	if err != nil {
		return inverterclock.DateTime{}, err
	}
	if err := io.WriteHoldingWords(clockAddress, words); err != nil {
		return inverterclock.DateTime{}, err
	}
	return d.ReadClock(io)
}

// The charge voltage rules compare raw values, which share one scale; the
// errors show volts.

// requireBelow fails unless the current value of id is below encoded.
func requireBelow(current driver.RawLookup, id string, encoded uint16, reg registers.Register) error {
	other, err := current(id)
	if err != nil {
		return err
	}
	if other >= encoded {
		return fmt.Errorf("%s must be above %s (%s V)", reg.ID, id, volts(reg, other))
	}
	return nil
}

// requireAtLeast fails unless the current value of id is at least encoded.
func requireAtLeast(current driver.RawLookup, id string, encoded uint16, reg registers.Register) error {
	other, err := current(id)
	if err != nil {
		return err
	}
	if other < encoded {
		return fmt.Errorf("%s must not exceed %s (%s V)", reg.ID, id, volts(reg, other))
	}
	return nil
}

// requireAbove fails unless the current value of id is above encoded.
func requireAbove(current driver.RawLookup, id string, encoded uint16, reg registers.Register) error {
	other, err := current(id)
	if err != nil {
		return err
	}
	if other <= encoded {
		return fmt.Errorf("%s must be below %s (%s V)", reg.ID, id, volts(reg, other))
	}
	return nil
}

// requireAtMost fails unless the current value of id is at most encoded.
func requireAtMost(current driver.RawLookup, id string, encoded uint16, reg registers.Register) error {
	other, err := current(id)
	if err != nil {
		return err
	}
	if other > encoded {
		return fmt.Errorf("%s must not be below %s (%s V)", reg.ID, id, volts(reg, other))
	}
	return nil
}

func volts(reg registers.Register, raw uint16) string {
	return strconv.FormatFloat(float64(raw)*reg.Scale, 'f', reg.Precision, 64)
}
