// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
)

// Bus is one Modbus connection, a serial port or a TCP gateway, shared by
// every device on it. Callers hold mu for a whole exchange, such as a poll
// cycle or a verified write, so requests of different devices never
// interleave; the slave ID is set for each device before its requests.
type Bus struct {
	mu       sync.Mutex
	key      string
	handler  interface{ Close() error }
	client   gomodbus.Client
	setSlave func(byte)
	// setTimeout changes how long a request waits for its answer, nil when
	// the transport cannot change it per request; timeout is the bus's own.
	setTimeout func(time.Duration)
	timeout    time.Duration
	// lastExchange is when the latest exchange on the bus ended.
	lastExchange time.Time
}

// NewBus returns an unconnected bus. It connects on first use.
func NewBus() *Bus {
	return &Bus{}
}

// clientLocked returns the bus client addressed to slave, connecting or
// reconnecting when the connection settings or the protocol changed. mu must be held.
func (b *Bus) clientLocked(serial config.SerialConfig, slave uint8, protocol driver.Protocol) (gomodbus.Client, error) {
	key := serialKey(serial)
	if !protocol.IsModbus() {
		key = string(protocol) + "|" + key
	}
	if b.client == nil || b.key != key {
		b.closeLocked()
		conn, err := openProtocol(serial, slave, protocol)
		if err != nil {
			return nil, err
		}
		b.client, b.handler, b.setSlave, b.key = conn.client, conn.handler, conn.setSlave, key
		b.setTimeout, b.timeout = conn.setTimeout, serial.Timeout.Duration
	}
	b.setSlave(slave)
	return b.client, nil
}

// closeLocked drops the connection. mu must be held.
func (b *Bus) closeLocked() {
	if b.handler != nil {
		_ = b.handler.Close()
	}
	b.handler = nil
	b.client = nil
	b.setSlave = nil
	b.setTimeout = nil
	b.key = ""
}

// withTimeoutLocked runs fn with the bus's requests waiting at most d for an
// answer, when d is shorter than the bus timeout and the transport can change
// it; otherwise fn runs with the bus timeout. mu must be held.
func (b *Bus) withTimeoutLocked(d time.Duration, fn func()) {
	if b.setTimeout == nil || d <= 0 || d >= b.timeout {
		fn()
		return
	}
	set := b.setTimeout
	set(d)
	defer set(b.timeout)
	fn()
}

// Close drops the connection.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closeLocked()
}

// OpenClient opens a standalone connection to one slave, for tools such as
// modbus-probe.
func OpenClient(serial config.SerialConfig, slave uint8) (gomodbus.Client, interface{ Close() error }, error) {
	conn, err := openConnection(serial, slave)
	if err != nil {
		return nil, nil, err
	}
	return conn.client, conn.handler, nil
}

// connection is an open transport and the setters the bus needs.
type connection struct {
	client     gomodbus.Client
	handler    interface{ Close() error }
	setSlave   func(byte)
	setTimeout func(time.Duration)
}

// openProtocol opens a connection to a device that speaks protocol.
func openProtocol(serial config.SerialConfig, slave uint8, protocol driver.Protocol) (connection, error) {
	switch protocol {
	case driver.ProtocolJBD:
		handler, err := newJBDClientHandler(serial)
		if err != nil {
			return connection{}, err
		}
		return connection{gomodbus.NewClient(handler), handler, func(byte) {}, handler.setTimeout}, nil
	case driver.ProtocolPACE:
		handler, bms, err := newPACEClientHandler(serial, slave)
		if err != nil {
			return connection{}, err
		}
		return connection{gomodbus.NewClient(handler), handler, bms.setBattery, handler.setTimeout}, nil
	case driver.ProtocolRFN:
		handler, bms, err := newRFNClientHandler(serial, slave)
		if err != nil {
			return connection{}, err
		}
		return connection{gomodbus.NewClient(handler), handler, bms.setBattery, handler.setTimeout}, nil
	case driver.ProtocolPI30:
		handler, err := newPI30ClientHandler(serial)
		if err != nil {
			return connection{}, err
		}
		return connection{gomodbus.NewClient(handler), handler, func(byte) {}, handler.setTimeout}, nil
	case driver.ProtocolJKListen, driver.ProtocolRFNLink, driver.ProtocolSeplosListen:
		handler, err := newListenerHandler(serial, slave, linkProtocols[protocol])
		if err != nil {
			return connection{}, err
		}
		return connection{gomodbus.NewClient(handler), handler, handler.listener.setBattery, nil}, nil
	default:
		return openConnection(serial, slave)
	}
}

func openConnection(serial config.SerialConfig, slave uint8) (connection, error) {
	mode, err := serial.ConnectionMode()
	if err != nil {
		return connection{}, err
	}

	switch mode {
	case config.ConnectionModeRTU:
		handler := newRTUSerialClientHandler(serial, slave)
		if err := handler.Connect(); err != nil {
			return connection{}, fmt.Errorf("connect serial %s: %w", serial.Port, err)
		}
		// The serial port's read timeout is fixed when it opens, so it has
		// no per-request timeout.
		return connection{gomodbus.NewClient(handler), handler, handler.setSlaveID, nil}, nil
	case config.ConnectionModeRTUOverTCP:
		address, _ := config.TCPAddress(serial.Port)
		handler := newRTUOverTCPClientHandler(address, slave, serial.Timeout.Duration)
		if err := handler.Connect(); err != nil {
			return connection{}, fmt.Errorf("connect rtu-over-tcp %s: %w", address, err)
		}
		return connection{gomodbus.NewClient(handler), handler, handler.setSlaveID, handler.setTimeout}, nil
	case config.ConnectionModeSolarmanV5:
		address, _ := config.TCPAddress(serial.Port)
		if _, _, err := net.SplitHostPort(address); err != nil {
			address = net.JoinHostPort(address, solarmanV5DefaultPort)
		}
		handler := newSolarmanV5ClientHandler(address, serial.LoggerSerial, slave, serial.Timeout.Duration)
		if err := handler.Connect(); err != nil {
			return connection{}, fmt.Errorf("connect solarman-v5 %s: %w", address, err)
		}
		return connection{gomodbus.NewClient(handler), handler, handler.setSlaveID, handler.setTimeout}, nil
	case config.ConnectionModeModbusTCP:
		address, _ := config.TCPAddress(serial.Port)
		handler := gomodbus.NewTCPClientHandler(address)
		handler.Timeout = serial.Timeout.Duration
		handler.SlaveId = slave
		if err := handler.Connect(); err != nil {
			return connection{}, fmt.Errorf("connect modbus-tcp %s: %w", address, err)
		}
		// The handler sets each request's deadline from Timeout.
		return connection{gomodbus.NewClient(modbusTCPClientHandler{handler}), handler, func(id byte) { handler.SlaveId = id }, func(d time.Duration) { handler.Timeout = d }}, nil
	case config.ConnectionModeESPHomeBLE:
		handler, err := newBLEClientHandler(serial, slave)
		if err != nil {
			return connection{}, err
		}
		if err := handler.Connect(); err != nil {
			return connection{}, fmt.Errorf("connect esphome-ble: %w", err)
		}
		return connection{gomodbus.NewClient(handler), handler, handler.setSlaveID, handler.setTimeout}, nil
	case config.ConnectionModeBlueZBLE:
		handler, err := newBlueZClientHandler(serial, slave)
		if err != nil {
			return connection{}, err
		}
		if err := handler.Connect(); err != nil {
			return connection{}, err
		}
		return connection{gomodbus.NewClient(handler), handler, handler.setSlaveID, handler.setTimeout}, nil
	default:
		return connection{}, fmt.Errorf("unsupported serial connection mode %q", mode)
	}
}

// serialKey identifies the connection settings; the slave ID is not part of
// it, because it changes per request.
func serialKey(serial config.SerialConfig) string {
	mode, _ := serial.ConnectionMode()
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s|%d|%d|%d|%s|%s|%d",
		serial.Port,
		serial.APIKey,
		strings.ToUpper(strings.TrimSpace(serial.BLEAddress)),
		serial.BLENotifyUUIDOrDefault(),
		serial.BLEWriteUUIDOrDefault(),
		mode,
		serial.BaudRate,
		serial.DataBits,
		serial.StopBits,
		strings.ToUpper(strings.TrimSpace(serial.Parity)),
		serial.Timeout.Duration.String(),
		serial.LoggerSerial,
	)
}
