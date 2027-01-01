// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"bytes"
	"errors"
	"net"
	"strings"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
)

// ErrGatewayFull is the error of a TCP gateway that already has as many
// connections as it takes.
var ErrGatewayFull = errors.New("the gateway takes no more connections: other programs hold them all")

// A full gateway still accepts a connection and then says in plain text
// "Sorry,Limited number of connections", as measured on a four-port one.
var (
	gatewayFullText = []byte("Sorry,")
	// gatewayFullLength is how the text looks to Modbus TCP, which takes its
	// fifth and sixth byte for the length of an answer.
	gatewayFullLength = "length in response header '31020'"
	// gatewayFullWait is how long to wait for the text.
	gatewayFullWait = 400 * time.Millisecond
)

// isGatewayFull reports whether what came is that text and no answer.
func isGatewayFull(received []byte) bool { return bytes.HasPrefix(received, gatewayFullText) }

// modbusTCPClientHandler names the error of a full gateway.
type modbusTCPClientHandler struct{ *gomodbus.TCPClientHandler }

func (h modbusTCPClientHandler) Send(request []byte) ([]byte, error) {
	response, err := h.TCPClientHandler.Send(request)
	if err != nil && strings.Contains(err.Error(), gatewayFullLength) {
		return nil, ErrGatewayFull
	}
	return response, err
}

// checkGatewayRoom connects to the gateway of serial, if it has one, and
// returns ErrGatewayFull when that says so. It sends nothing. Other troubles
// are for the one who connects in earnest.
func checkGatewayRoom(serial config.SerialConfig) error {
	mode, err := serial.ConnectionMode()
	if err != nil || mode != config.ConnectionModeModbusTCP && mode != config.ConnectionModeRTUOverTCP {
		return nil
	}
	address, _ := config.TCPAddress(serial.Port)
	conn, err := net.DialTimeout("tcp", address, serial.Timeout.Duration)
	if err != nil {
		return nil
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(gatewayFullWait))
	buf := make([]byte, 64)
	n, _ := conn.Read(buf)
	if isGatewayFull(buf[:n]) {
		return ErrGatewayFull
	}
	return nil
}
