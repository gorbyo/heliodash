// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"io"
	"strings"
	"sync"
	"time"

	"github.com/goburrow/serial"

	"github.com/gorbyo/heliodash/internal/config"
)

// rtuSerialClientHandler carries Modbus RTU over a serial port.
//
// It stands in for the RTU handler of goburrow/modbus v0.1.0, which does not
// recognize a refusal and so may leave its last byte unread.
type rtuSerialClientHandler struct {
	rtuPackager
	settings serial.Config

	mu   sync.Mutex
	port io.ReadWriteCloser
}

func newRTUSerialClientHandler(cfg config.SerialConfig, slaveID byte) *rtuSerialClientHandler {
	h := &rtuSerialClientHandler{settings: serial.Config{
		Address:  comPort(cfg.Port),
		BaudRate: cfg.BaudRate,
		DataBits: cfg.DataBits,
		StopBits: cfg.StopBits,
		Parity:   strings.ToUpper(strings.TrimSpace(cfg.Parity)),
		Timeout:  cfg.Timeout.Duration,
	}}
	h.slaveID = slaveID
	return h
}

func (h *rtuSerialClientHandler) Connect() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connectLocked()
}

func (h *rtuSerialClientHandler) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closeLocked()
}

// Send writes a request and reads its answer. A failure closes the port, so
// that a late answer is not taken for that of the next request.
func (h *rtuSerialClientHandler) Send(request []byte) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if err := h.connectLocked(); err != nil {
		return nil, err
	}
	if _, err := h.port.Write(request); err != nil {
		_ = h.closeLocked()
		return nil, err
	}
	time.Sleep(rtuExchangeTime(h.settings.BaudRate, len(request)+rtuResponseLength(request)))

	response, err := readRTUResponse(serialReader{h.port}, request)
	if err != nil {
		_ = h.closeLocked()
		return nil, err
	}
	return response, nil
}

func (h *rtuSerialClientHandler) connectLocked() error {
	if h.port != nil {
		return nil
	}
	port, err := serial.Open(&h.settings)
	if err != nil {
		return err
	}
	h.port = port
	return nil
}

func (h *rtuSerialClientHandler) closeLocked() error {
	if h.port == nil {
		return nil
	}
	err := h.port.Close()
	h.port = nil
	return err
}

// rtuExchangeTime is how long a request and its answer of size bytes in all
// take on the line: 15 bit times a byte, which is a byte's 11 and room for the
// device to think, and the 3.5 bytes of silence that end a frame. Above 19200
// baud the pause stays that of 19200, as adapters and devices do not get
// faster with the line.
func rtuExchangeTime(baudRate, size int) time.Duration {
	const fastest = 19200
	if baudRate <= 0 || baudRate > fastest {
		baudRate = fastest
	}
	return time.Duration(size*15+35) * time.Second / time.Duration(baudRate)
}

// serialReader reads a serial port. An unplugged adapter reads as no bytes
// and no error, without end; here that is the end of the input.
type serialReader struct{ port io.Reader }

func (r serialReader) Read(p []byte) (int, error) {
	n, err := r.port.Read(p)
	if n <= 0 && err == nil && len(p) > 0 {
		return 0, io.EOF
	}
	return max(n, 0), err
}
