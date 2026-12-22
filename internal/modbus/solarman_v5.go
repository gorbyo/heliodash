// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package modbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"time"
)

// Solarman V5 is the protocol of the Solarman WiFi data loggers (LSW-3 and
// similar) on TCP port 8899. A request wraps a Modbus RTU frame:
//
//	0xA5 | length (2, LE) | control (2, LE) | sequence (2) | logger serial (4, LE)
//	| payload | checksum (1) | 0x15
//
// The length counts the payload. A request payload is a frame type (0x02),
// a sensor type (2 bytes) and three 4-byte times, all zero, then the RTU
// frame; a response payload is a frame type, a status byte and the three
// times, then the RTU frame. The checksum is the low byte of the sum of
// every byte between the start and the checksum.
const (
	v5Start            = 0xA5
	v5End              = 0x15
	v5ControlRequest   = 0x4510
	v5ControlResponse  = 0x1510
	v5HeaderSize       = 11
	v5TrailerSize      = 2
	v5RequestPrefix    = 15
	v5ResponsePrefix   = 14
	v5MaxPayloadLength = 1024

	// solarmanV5DefaultPort is the logger's port when the bus names none.
	solarmanV5DefaultPort = "8899"
)

// solarmanV5ClientHandler speaks Modbus RTU through a Solarman V5 logger.
type solarmanV5ClientHandler struct {
	rtuPackager
	address      string
	loggerSerial uint32
	timeout      time.Duration

	mu       sync.Mutex
	conn     net.Conn
	sequence byte
}

func newSolarmanV5ClientHandler(address string, loggerSerial uint32, slaveID byte, timeout time.Duration) *solarmanV5ClientHandler {
	h := &solarmanV5ClientHandler{
		address:      address,
		loggerSerial: loggerSerial,
		timeout:      timeout,
		// A random start keeps the answers to requests of an earlier
		// connection from matching new ones.
		sequence: byte(rand.UintN(256)),
	}
	h.slaveID = slaveID
	return h
}

func (h *solarmanV5ClientHandler) Connect() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connectLocked()
}

// setTimeout changes how long the following requests wait for an answer.
func (h *solarmanV5ClientHandler) setTimeout(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.timeout = d
}

func (h *solarmanV5ClientHandler) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closeLocked()
}

// Send wraps the RTU request in a V5 frame and returns the RTU response
// the logger wraps in its answer.
func (h *solarmanV5ClientHandler) Send(request []byte) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if err := h.connectLocked(); err != nil {
		return nil, err
	}
	if h.timeout > 0 {
		if err := h.conn.SetDeadline(time.Now().Add(h.timeout)); err != nil {
			return nil, err
		}
	}
	h.sequence++
	if _, err := h.conn.Write(encodeV5Request(request, h.sequence, h.loggerSerial)); err != nil {
		_ = h.closeLocked()
		return nil, err
	}

	response, err := readV5Response(h.conn, h.sequence)
	if err != nil {
		_ = h.closeLocked()
		return nil, err
	}
	return extractV5RTU(response, request)
}

func (h *solarmanV5ClientHandler) connectLocked() error {
	if h.conn != nil {
		return nil
	}
	dialer := net.Dialer{Timeout: h.timeout}
	conn, err := dialer.Dial("tcp", h.address)
	if err != nil {
		return err
	}
	h.conn = conn
	return nil
}

func (h *solarmanV5ClientHandler) closeLocked() error {
	if h.conn == nil {
		return nil
	}
	err := h.conn.Close()
	h.conn = nil
	return err
}

// encodeV5Request wraps an RTU frame in a V5 request frame.
func encodeV5Request(rtu []byte, sequence byte, loggerSerial uint32) []byte {
	payloadLen := v5RequestPrefix + len(rtu)
	frame := make([]byte, v5HeaderSize+payloadLen+v5TrailerSize)
	frame[0] = v5Start
	binary.LittleEndian.PutUint16(frame[1:], uint16(payloadLen))
	binary.LittleEndian.PutUint16(frame[3:], v5ControlRequest)
	frame[5] = sequence
	frame[6] = 0
	binary.LittleEndian.PutUint32(frame[7:], loggerSerial)
	frame[v5HeaderSize] = 0x02 // frame type: inverter data
	// Sensor type and the three times stay zero.
	copy(frame[v5HeaderSize+v5RequestPrefix:], rtu)
	frame[len(frame)-2] = v5Checksum(frame)
	frame[len(frame)-1] = v5End
	return frame
}

// v5Checksum sums the bytes between the start and the checksum.
func v5Checksum(frame []byte) byte {
	var sum byte
	for _, b := range frame[1 : len(frame)-2] {
		sum += b
	}
	return sum
}

// readV5Frame reads one V5 frame from r and checks its framing.
func readV5Frame(r io.Reader) ([]byte, error) {
	var head [3]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	if head[0] != v5Start {
		return nil, fmt.Errorf("solarman v5: frame starts with 0x%02X, want 0x%02X", head[0], v5Start)
	}
	payloadLen := int(binary.LittleEndian.Uint16(head[1:]))
	if payloadLen > v5MaxPayloadLength {
		return nil, fmt.Errorf("solarman v5: payload length %d exceeds %d", payloadLen, v5MaxPayloadLength)
	}
	frame := make([]byte, v5HeaderSize+payloadLen+v5TrailerSize)
	copy(frame, head[:])
	if _, err := io.ReadFull(r, frame[len(head):]); err != nil {
		return nil, err
	}
	if frame[len(frame)-1] != v5End {
		return nil, fmt.Errorf("solarman v5: frame ends with 0x%02X, want 0x%02X", frame[len(frame)-1], v5End)
	}
	if got, want := frame[len(frame)-2], v5Checksum(frame); got != want {
		return nil, fmt.Errorf("solarman v5: checksum 0x%02X does not match 0x%02X", got, want)
	}
	return frame, nil
}

// readV5Response reads frames until the response to the request with the
// given sequence number. Frames the logger sends on its own, such as
// heartbeats, and late answers to earlier requests are skipped.
func readV5Response(r io.Reader, sequence byte) ([]byte, error) {
	for {
		frame, err := readV5Frame(r)
		if err != nil {
			return nil, err
		}
		if binary.LittleEndian.Uint16(frame[3:]) != v5ControlResponse || frame[5] != sequence {
			continue
		}
		return frame, nil
	}
}

// errV5NoModbusResponse means the logger answered without a Modbus frame.
var errV5NoModbusResponse = errors.New("solarman v5: the logger returned no Modbus response; the device did not answer, or logger_serial is wrong")

// extractV5RTU returns the RTU frame of a V5 response, cut to the length
// the request implies: some loggers pad it.
func extractV5RTU(frame, request []byte) ([]byte, error) {
	start := v5HeaderSize + v5ResponsePrefix
	end := len(frame) - v5TrailerSize
	if end-start < rtuExceptionFrameSize {
		return nil, errV5NoModbusResponse
	}
	rtu := frame[start:end]
	switch rtu[1] {
	case request[1]:
		if want := rtuResponseLength(request); len(rtu) > want {
			rtu = rtu[:want]
		}
	case request[1] | 0x80:
		rtu = rtu[:rtuExceptionFrameSize]
	}
	return append([]byte(nil), rtu...), nil
}
