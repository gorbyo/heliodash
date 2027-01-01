// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/goburrow/serial"

	"github.com/gorbyo/heliodash/internal/config"
)

const (
	// linePiece is the wait for more bytes of an answer at a time.
	linePiece = 20 * time.Millisecond
	// lineMaxStale bounds what is thrown away before a request.
	lineMaxStale = 4096
	// lineShown is how much of an answer nobody understood an error quotes.
	lineShown = 48
)

// rawLine is a connection that carries the bytes of a protocol other than
// Modbus. A read of conn that finds nothing for linePiece returns an error
// for which isPause holds.
type rawLine struct {
	conn    io.ReadWriteCloser
	timeout time.Duration
}

// openRawLine opens a serial port or a transparent TCP gateway for device,
// the name an error calls it by.
func openRawLine(cfg config.SerialConfig, device string) (*rawLine, error) {
	mode, err := cfg.ConnectionMode()
	if err != nil {
		return nil, err
	}
	l := &rawLine{timeout: cfg.Timeout.Duration}
	switch mode {
	case config.ConnectionModeRTU:
		l.conn, err = serial.Open(&serial.Config{
			Address:  comPort(cfg.Port),
			BaudRate: cfg.BaudRate,
			DataBits: cfg.DataBits,
			StopBits: cfg.StopBits,
			Parity:   strings.ToUpper(strings.TrimSpace(cfg.Parity)),
			Timeout:  linePiece,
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
		l.conn = tcpLine{conn}
	default:
		return nil, fmt.Errorf("%s is read over a serial port or a transparent TCP gateway (rtu_over_tcp), not %s", device, mode)
	}
	return l, nil
}

// tcpLine gives a TCP connection the short reads of a serial port.
type tcpLine struct{ net.Conn }

func (l tcpLine) Read(p []byte) (int, error) {
	if err := l.SetReadDeadline(time.Now().Add(linePiece)); err != nil {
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

// exchange sends request and collects what comes, for at most wait, until
// complete says that it holds the answer. It returns what came.
func (l *rawLine) exchange(request []byte, wait time.Duration, complete func(received []byte) bool) ([]byte, error) {
	if err := l.dropStale(); err != nil {
		return nil, err
	}
	if _, err := l.conn.Write(request); err != nil {
		return nil, err
	}
	var received []byte
	buf := make([]byte, 256)
	for deadline := time.Now().Add(wait); time.Now().Before(deadline); {
		n, err := l.conn.Read(buf)
		if n > 0 {
			received = append(received, buf[:n]...)
			if isGatewayFull(received) {
				return nil, ErrGatewayFull
			}
			if complete(received) {
				return received, nil
			}
		}
		if err != nil && !isPause(err) {
			return received, err
		}
	}
	return received, nil
}

// dropStale throws away what came since the last answer, such as a late one,
// which must not be taken for the answer to the next request.
func (l *rawLine) dropStale() error {
	buf := make([]byte, 256)
	for dropped := 0; dropped < lineMaxStale; {
		n, err := l.conn.Read(buf)
		dropped += n
		if isGatewayFull(buf[:n]) {
			return ErrGatewayFull
		}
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
	return errors.New("the line never falls silent")
}

// noAnswer is the error of a request without an answer; received is what came
// instead.
func noAnswer(request string, received []byte) error {
	if len(received) == 0 {
		return fmt.Errorf("timeout: no answer to %s", request)
	}
	return fmt.Errorf("no answer to %s, but %d bytes: %q", request, len(received), received[:min(len(received), lineShown)])
}
