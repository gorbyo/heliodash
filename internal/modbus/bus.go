package modbus

import (
	"fmt"
	"net"
	"strings"
	"sync"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/solargo/internal/config"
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
}

// NewBus returns an unconnected bus. It connects on first use.
func NewBus() *Bus {
	return &Bus{}
}

// clientLocked returns the bus client addressed to slave, connecting or
// reconnecting when the connection settings changed. mu must be held.
func (b *Bus) clientLocked(serial config.SerialConfig, slave uint8) (gomodbus.Client, error) {
	key := serialKey(serial)
	if b.client == nil || b.key != key {
		b.closeLocked()
		client, handler, setSlave, err := openConnection(serial, slave)
		if err != nil {
			return nil, err
		}
		b.client, b.handler, b.setSlave, b.key = client, handler, setSlave, key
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
	b.key = ""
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
	client, handler, _, err := openConnection(serial, slave)
	return client, handler, err
}

func openConnection(serial config.SerialConfig, slave uint8) (gomodbus.Client, interface{ Close() error }, func(byte), error) {
	mode, err := serial.ConnectionMode()
	if err != nil {
		return nil, nil, nil, err
	}

	switch mode {
	case config.ConnectionModeRTU:
		handler := gomodbus.NewRTUClientHandler(serial.Port)
		handler.BaudRate = serial.BaudRate
		handler.DataBits = serial.DataBits
		handler.Parity = strings.ToUpper(strings.TrimSpace(serial.Parity))
		handler.StopBits = serial.StopBits
		handler.Timeout = serial.Timeout.Duration
		handler.SlaveId = slave
		if err := handler.Connect(); err != nil {
			return nil, nil, nil, fmt.Errorf("connect serial %s: %w", serial.Port, err)
		}
		return gomodbus.NewClient(handler), handler, func(id byte) { handler.SlaveId = id }, nil
	case config.ConnectionModeRTUOverTCP:
		address, _ := config.TCPAddress(serial.Port)
		handler := newRTUOverTCPClientHandler(address, slave, serial.Timeout.Duration)
		if err := handler.Connect(); err != nil {
			return nil, nil, nil, fmt.Errorf("connect rtu-over-tcp %s: %w", address, err)
		}
		return gomodbus.NewClient(handler), handler, handler.setSlaveID, nil
	case config.ConnectionModeSolarmanV5:
		address, _ := config.TCPAddress(serial.Port)
		if _, _, err := net.SplitHostPort(address); err != nil {
			address = net.JoinHostPort(address, solarmanV5DefaultPort)
		}
		handler := newSolarmanV5ClientHandler(address, serial.LoggerSerial, slave, serial.Timeout.Duration)
		if err := handler.Connect(); err != nil {
			return nil, nil, nil, fmt.Errorf("connect solarman-v5 %s: %w", address, err)
		}
		return gomodbus.NewClient(handler), handler, handler.setSlaveID, nil
	case config.ConnectionModeModbusTCP:
		address, _ := config.TCPAddress(serial.Port)
		handler := gomodbus.NewTCPClientHandler(address)
		handler.Timeout = serial.Timeout.Duration
		handler.SlaveId = slave
		if err := handler.Connect(); err != nil {
			return nil, nil, nil, fmt.Errorf("connect modbus-tcp %s: %w", address, err)
		}
		return gomodbus.NewClient(handler), handler, func(id byte) { handler.SlaveId = id }, nil
	case config.ConnectionModeESPHomeBLE:
		handler, err := newBLEClientHandler(serial, slave)
		if err != nil {
			return nil, nil, nil, err
		}
		if err := handler.Connect(); err != nil {
			return nil, nil, nil, fmt.Errorf("connect esphome-ble: %w", err)
		}
		return gomodbus.NewClient(handler), handler, handler.setSlaveID, nil
	default:
		return nil, nil, nil, fmt.Errorf("unsupported serial connection mode %q", mode)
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
