// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/httpapi"
	"github.com/gorbyo/heliodash/internal/metrics"
	modbussvc "github.com/gorbyo/heliodash/internal/modbus"
	"github.com/gorbyo/heliodash/internal/registers"
)

// shownValues is how many values a connection test shows.
const shownValues = 5

// TestConnection tries a bus, or a device on it, as the settings form has
// them. It saves nothing and writes nothing to the device, and stops with ctx.
func (a *App) TestConnection(ctx context.Context, test httpapi.ConnectionTest) (httpapi.ConnectionReport, error) {
	report, err := a.testConnection(ctx, test)
	// The log goes into the diagnostics file, so the address stays out.
	what := "bus"
	if test.Device != nil {
		what = fmt.Sprintf("slave %d, profile %q", test.Device.SlaveID, test.Device.Profile)
	}
	result := report.Result
	switch {
	case ctx.Err() != nil:
		result = "stopped"
	case err != nil:
		result = "not run"
	}
	log.Printf("connection test (%q, %s): %s", test.Bus.NetworkProtocol, what, result)
	return report, err
}

func (a *App) testConnection(ctx context.Context, test httpapi.ConnectionTest) (httpapi.ConnectionReport, error) {
	// A key the form shows as set is the stored one.
	restored, err := config.Config{Buses: []config.BusConfig{test.Bus}}.RestoreSecrets(a.GetConfig())
	if err != nil {
		return httpapi.ConnectionReport{}, err
	}
	serial := restored.Buses[0].SerialConfig
	if err := serial.Validate(); err != nil {
		return httpapi.ConnectionReport{}, err
	}
	mode, err := serial.ConnectionMode()
	if err != nil {
		return httpapi.ConnectionReport{}, err
	}
	var drv driver.Driver
	slave := uint8(1)
	if test.Device != nil {
		slave = test.Device.SlaveID
		if drv, err = modbusprofile.OpenDevice(test.Device.Profile); err != nil {
			return httpapi.ConnectionReport{}, err
		}
		if slave > 247 || slave == 0 && !addressZeroAllowed(mode, drv) {
			return httpapi.ConnectionReport{}, errors.New("The slave ID must be from 1 to 247; 0 is only for a Bluetooth bus and for listening to JK batteries.")
		}
	}

	a.testMu.Lock()
	defer a.testMu.Unlock()
	result, err := a.busFor(serial).Probe(ctx, serial, slave, drv, knocks())
	var failed *modbussvc.ReadError
	switch {
	case errors.As(err, &failed):
		text, hint := connectFailure(mode, failed.Err)
		return httpapi.ConnectionReport{Result: httpapi.ConnectionFailed, Text: text, Hint: hint, Detail: failed.Error(), Values: []httpapi.ConnectionValue{}}, nil
	case err != nil:
		return httpapi.ConnectionReport{}, err
	case drv == nil:
		return httpapi.ConnectionReport{Result: httpapi.ConnectionOK, Text: busOpened(mode), Hint: "Test a device on it to see whether it answers.", Values: []httpapi.ConnectionValue{}}, nil
	}
	report := probeReport(mode, result)
	if report.Result == httpapi.ConnectionSilent && driver.ProtocolOf(drv).Linked() {
		report.Text = "This battery is not heard on the line."
		report.Hint = "HelioDash listens to what the batteries say to each other. Check that they are linked, the slave ID (0 is the first battery), the baud rate and that A and B are not swapped."
	}
	return report, nil
}

// knocks are registers that tell a device of any known model from none: the
// first that each profile polls.
func knocks() []modbussvc.Knock {
	var list []modbussvc.Knock
	for _, name := range modbusprofile.Profiles() {
		drv, err := modbusprofile.OpenDevice(name)
		if err != nil || driver.ProtocolOf(drv) != driver.ProtocolModbus {
			continue
		}
		plan := driver.ReadPlan(drv, registers.GroupFast)
		if len(plan) == 0 || len(plan[0].Registers) == 0 {
			continue
		}
		first := plan[0].Registers[0]
		knock := modbussvc.Knock{Table: first.ReadTable(), Address: first.Address, Count: first.Count}
		if !slices.Contains(list, knock) {
			list = append(list, knock)
		}
	}
	return list
}

// busFor returns the running bus with the endpoint of serial, whose
// connection would be in the way of a second one, or a new bus.
func (a *App) busFor(serial config.SerialConfig) *modbussvc.Bus {
	wanted := endpoint(serial)
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, bus := range a.cfg.Buses {
		if running := a.buses[bus.ID]; running != nil && endpoint(bus.SerialConfig) == wanted {
			return running
		}
	}
	return modbussvc.NewBus()
}

// endpoint names what a connection occupies: a Bluetooth device, whatever it
// is reached through, a network address or a serial port, whatever link
// names it.
func endpoint(serial config.SerialConfig) string {
	if mode, err := serial.ConnectionMode(); err == nil && mode.IsBluetooth() {
		return "ble " + strings.ToUpper(strings.TrimSpace(serial.BLEAddress))
	}
	if address, ok := config.TCPAddress(serial.Port); ok {
		if _, _, err := net.SplitHostPort(address); err != nil {
			// Only a Solarman logger may leave out its port.
			address = net.JoinHostPort(address, "8899")
		}
		return "tcp " + strings.ToLower(address)
	}
	port := strings.TrimSpace(serial.Port)
	if target, err := filepath.EvalSymlinks(port); err == nil {
		port = target
	}
	return "serial " + port
}

func busOpened(mode config.ConnectionMode) string {
	switch {
	case mode.IsBluetooth():
		return "The Bluetooth device is connected."
	case mode == config.ConnectionModeRTU:
		return "The serial port opens."
	}
	return "The address accepts the connection."
}

// connectFailure says why a bus could not be opened and what to check.
func connectFailure(mode config.ConnectionMode, err error) (text, hint string) {
	if mode.IsBluetooth() {
		return "The Bluetooth device cannot be reached.", "Check its address and the distance, and that no phone app is connected to it."
	}
	if mode == config.ConnectionModeRTU {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "There is no such serial port.", "Check the adapter; the ports there are listed in Settings → Devices."
		case errors.Is(err, fs.ErrPermission):
			return "HelioDash may not open the serial port.", "Give its user or container access to the port."
		}
		return "The serial port cannot be opened.", "Check that no other program uses it."
	}
	var unknownHost *net.DNSError
	var network net.Error
	switch {
	case errors.Is(err, modbussvc.ErrGatewayFull):
		return "The gateway takes no more connections.", "Other programs hold them all: stop one that reads the same port of the gateway, such as another HelioDash, or raise the limit in the gateway's settings."
	case errors.As(err, &unknownHost):
		return "There is no such host name.", "Check it, or enter the IP address."
	case errors.Is(err, syscall.ECONNREFUSED):
		return "The address is there, but refuses the connection.", "Check the port number and that the gateway is set as a server."
	case errors.As(err, &network) && network.Timeout(), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "Nothing answers at this address.", "Check the IP address, the power of the gateway and that it is in the same network."
	}
	return "The connection cannot be opened.", "Check the address and that no other program holds the connection."
}

// silenceHint says what to check when the bus opens but the device is silent.
func silenceHint(mode config.ConnectionMode) string {
	switch mode {
	case config.ConnectionModeRTU:
		return "Check the slave ID, the baud rate and parity, and that A and B are not swapped."
	case config.ConnectionModeRTUOverTCP:
		return "Check the slave ID, the baud rate set in the gateway and that A and B are not swapped. If the gateway converts to Modbus TCP, choose that protocol."
	case config.ConnectionModeModbusTCP:
		return "Check the slave ID and the baud rate set in the gateway. If the gateway only passes data through, choose RTU over TCP."
	case config.ConnectionModeSolarmanV5:
		return "Check the serial number of the logger and the slave ID."
	}
	return "Check the slave ID and the characteristics."
}

// probeReport puts what a test of a device found into words.
func probeReport(mode config.ConnectionMode, found modbussvc.ProbeResult) httpapi.ConnectionReport {
	report := httpapi.ConnectionReport{Values: sampleValues(found.Values)}
	refused := 0
	for _, failure := range found.Failures {
		if report.Detail == "" {
			// The first error is enough: the others are mostly the same.
			report.Detail = failure.Error()
		}
		if failure.Failure != modbussvc.NoAnswer && failure.Failure != modbussvc.NotConnected {
			refused++
		}
	}
	switch {
	case found.Read > 0 && len(found.Failures) == 0:
		report.Result = httpapi.ConnectionOK
		report.Text = "The device answers."
		report.Hint = "Compare the values with its own screen: if they are wrong, choose another model."
	case found.Read > 0:
		report.Result = httpapi.ConnectionPartial
		report.Text = "The device answers, but not to every request of this model."
		if refused > 0 {
			report.Hint = "Another model may fit it better."
		} else {
			report.Hint = "Check that the right model is chosen: some devices are silent to requests they do not know. If it is, the connection may be unstable: check the cable or the signal, and test again."
		}
	case refused > 0 || found.Alive:
		report.Result = httpapi.ConnectionMismatch
		report.Text = "The device answers, but does not have the registers of this model."
		report.Hint = "Choose another model."
	default:
		report.Result = httpapi.ConnectionSilent
		report.Text = "The connection opens, but the device does not answer."
		report.Hint = silenceHint(mode)
	}
	return report
}

// telling are the values that show best whether a profile fits.
var telling = []string{metrics.BatteryVoltage, metrics.BatterySOC, metrics.GridVoltage, metrics.GridPower, metrics.LoadPower, metrics.PVPower}

// sampleValues picks a few values, the telling ones first.
func sampleValues(values []registers.DecodedValue) []httpapi.ConnectionValue {
	rank := func(v registers.DecodedValue) int {
		if i := slices.Index(telling, v.Canonical); i >= 0 {
			return i
		}
		if v.Canonical != "" {
			return len(telling)
		}
		return len(telling) + 1
	}
	values = slices.DeleteFunc(slices.Clone(values), func(v registers.DecodedValue) bool { return v.RawOnly })
	slices.SortStableFunc(values, func(a, b registers.DecodedValue) int { return rank(a) - rank(b) })
	list := []httpapi.ConnectionValue{}
	for _, v := range values[:min(len(values), shownValues)] {
		list = append(list, httpapi.ConnectionValue{Name: v.Name, Rendered: v.Rendered, Unit: v.Unit})
	}
	return list
}
