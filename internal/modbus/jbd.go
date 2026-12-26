// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	gomodbus "github.com/goburrow/modbus"
	"github.com/goburrow/serial"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/jbd"
)

const (
	// jbdTries is how often a request is sent before the BMS counts as
	// silent: the first one may only wake it.
	jbdTries = 2
	// jbdPiece is the wait for more bytes of an answer at a time.
	jbdPiece = 20 * time.Millisecond
	// jbdMaxStale bounds what is thrown away before a request.
	jbdMaxStale = 4096
)

// jbdClientHandler reads a JBD BMS behind the interface of a Modbus client:
// it answers reads of holding registers from the BMS's own protocol, laid out
// as package jbd describes, and refuses everything else. Its frames are bare
// Modbus PDUs and never leave the process. The caller serializes requests.
type jbdClientHandler struct {
	line    jbdLine
	timeout time.Duration
}

// jbdLine is a connection to the BMS. A read that finds nothing for jbdPiece
// returns an error for which isPause holds.
type jbdLine interface{ io.ReadWriteCloser }

func newJBDClientHandler(cfg config.SerialConfig) (*jbdClientHandler, error) {
	mode, err := cfg.ConnectionMode()
	if err != nil {
		return nil, err
	}
	h := &jbdClientHandler{timeout: cfg.Timeout.Duration}
	switch mode {
	case config.ConnectionModeRTU:
		h.line, err = serial.Open(&serial.Config{
			Address:  cfg.Port,
			BaudRate: cfg.BaudRate,
			DataBits: cfg.DataBits,
			StopBits: cfg.StopBits,
			Parity:   strings.ToUpper(strings.TrimSpace(cfg.Parity)),
			Timeout:  jbdPiece,
		})
		if err != nil {
			return nil, fmt.Errorf("connect serial %s: %w", cfg.Port, err)
		}
	case config.ConnectionModeRTUOverTCP:
		address, _ := config.TCPAddress(cfg.Port)
		conn, err := net.DialTimeout("tcp", address, cfg.Timeout.Duration)
		if err != nil {
			return nil, fmt.Errorf("connect tcp %s: %w", address, err)
		}
		h.line = tcpLine{conn}
	case config.ConnectionModeESPHomeBLE:
		handler, err := newBLEClientHandler(jbdBluetooth(cfg), 0)
		if err != nil {
			return nil, err
		}
		if err := handler.Connect(); err != nil {
			return nil, fmt.Errorf("connect esphome-ble: %w", err)
		}
		h.line = &bleLine{link: handler}
	case config.ConnectionModeBlueZBLE:
		handler, err := newBlueZClientHandler(jbdBluetooth(cfg), 0)
		if err != nil {
			return nil, err
		}
		if err := handler.Connect(); err != nil {
			return nil, err
		}
		h.line = &bleLine{link: handler}
	default:
		return nil, fmt.Errorf("a JBD BMS is read over a serial port, a transparent TCP gateway (rtu_over_tcp) or Bluetooth, not %s", mode)
	}
	return h, nil
}

// jbdBluetooth fills in the characteristics of a JBD BMS where the bus names
// none.
func jbdBluetooth(cfg config.SerialConfig) config.SerialConfig {
	if strings.TrimSpace(cfg.BLENotifyUUID) == "" {
		cfg.BLENotifyUUID = jbd.NotifyUUID
	}
	if strings.TrimSpace(cfg.BLEWriteUUID) == "" {
		cfg.BLEWriteUUID = jbd.WriteUUID
	}
	return cfg
}

// tcpLine gives a TCP connection the short reads of a serial port.
type tcpLine struct{ net.Conn }

func (l tcpLine) Read(p []byte) (int, error) {
	if err := l.SetReadDeadline(time.Now().Add(jbdPiece)); err != nil {
		return 0, err
	}
	return l.Conn.Read(p)
}

func (l tcpLine) Write(p []byte) (int, error) {
	if err := l.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
		return 0, err
	}
	return l.Conn.Write(p)
}

// isPause reports whether err only says that nothing came for a moment.
func isPause(err error) bool {
	return errors.Is(err, errBLETimeout) || errors.Is(err, serial.ErrTimeout) || errors.Is(err, os.ErrDeadlineExceeded)
}

func (h *jbdClientHandler) Close() error { return h.line.Close() }

func (h *jbdClientHandler) setTimeout(d time.Duration) { h.timeout = d }

func (h *jbdClientHandler) Encode(pdu *gomodbus.ProtocolDataUnit) ([]byte, error) {
	return append([]byte{pdu.FunctionCode}, pdu.Data...), nil
}

func (h *jbdClientHandler) Verify(_, response []byte) error {
	if len(response) < 2 {
		return errors.New("jbd: empty answer")
	}
	return nil
}

func (h *jbdClientHandler) Decode(response []byte) (*gomodbus.ProtocolDataUnit, error) {
	return &gomodbus.ProtocolDataUnit{FunctionCode: response[0], Data: response[1:]}, nil
}

// Send answers a Modbus request.
func (h *jbdClientHandler) Send(request []byte) ([]byte, error) {
	refuse := func(code byte) ([]byte, error) { return []byte{request[0] | 0x80, code}, nil }
	if request[0] != gomodbus.FuncCodeReadHoldingRegisters || len(request) != 5 {
		return refuse(gomodbus.ExceptionCodeIllegalFunction)
	}
	address, count := binary.BigEndian.Uint16(request[1:]), binary.BigEndian.Uint16(request[3:])
	command, ok := jbd.CommandAt(address)
	if !ok {
		return refuse(gomodbus.ExceptionCodeIllegalDataAddress)
	}
	data, err := h.ask(command)
	var refused *jbd.StatusError
	if errors.As(err, &refused) {
		return refuse(gomodbus.ExceptionCodeServerDeviceFailure)
	}
	if err != nil {
		return nil, err
	}
	words, err := jbd.Registers(command, data)
	if err != nil {
		return nil, err
	}
	response := []byte{request[0], byte(2 * count)}
	for i := range count {
		value, ok := words[address+i]
		if !ok {
			return refuse(gomodbus.ExceptionCodeIllegalDataAddress)
		}
		response = binary.BigEndian.AppendUint16(response, value)
	}
	return response, nil
}

// ask sends command, again when no answer comes, and returns the answer's data.
func (h *jbdClientHandler) ask(command jbd.Command) ([]byte, error) {
	for range jbdTries {
		if err := h.dropStale(); err != nil {
			return nil, err
		}
		if _, err := h.line.Write(jbd.Request(command)); err != nil {
			return nil, err
		}
		data, complete, err := h.await(command, time.Now().Add(h.timeout/jbdTries))
		if complete || err != nil {
			return data, err
		}
	}
	return nil, fmt.Errorf("jbd: no answer to command 0x%02X", byte(command))
}

// await collects bytes until they hold the answer to command or deadline.
func (h *jbdClientHandler) await(command jbd.Command, deadline time.Time) ([]byte, bool, error) {
	var received []byte
	buf := make([]byte, 256)
	for time.Now().Before(deadline) {
		n, err := h.line.Read(buf)
		if n > 0 {
			received = append(received, buf[:n]...)
			if data, complete, err := jbd.Answer(received, command); complete {
				return data, true, err
			}
		}
		if err != nil && !isPause(err) {
			return nil, false, err
		}
	}
	return nil, false, nil
}

// dropStale throws away what came since the last answer, such as a late one,
// which must not be taken for the answer to the next request.
func (h *jbdClientHandler) dropStale() error {
	buf := make([]byte, 256)
	for dropped := 0; dropped < jbdMaxStale; {
		n, err := h.line.Read(buf)
		dropped += n
		if isPause(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
	}
	return errors.New("jbd: the line never falls silent")
}
