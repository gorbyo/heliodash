// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"fmt"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/rfn"
)

const (
	// rfnWait is the wait for an answer, which took 120 ms through a gateway.
	rfnWait = 500 * time.Millisecond
	// rfnTries is how often a request is sent before the battery is silent.
	rfnTries = 3
	// rfnListen is how long a new line is listened to before anything is sent:
	// longer than the 1.2 s that the search for batteries pauses on the line
	// that links them.
	rfnListen = 1500 * time.Millisecond
)

// errRFNLink refuses the line that links the batteries: requests there would
// meet those of the first battery.
var errRFNLink = errors.New("rfn: the batteries talk to each other on this line, so nothing is sent: use the CAN/RS485 port, or the profile rfn/bms_pack that listens here")

// rfnBMS asks linked batteries with RFN BMSes through the first one's
// CAN/RS485 port, laid out as package rfn describes.
type rfnBMS struct {
	line *rawLine
	// battery is the address of the one that is read, its slave ID.
	battery byte
	// quiet is set once the line was found not to be the batteries' own.
	quiet bool
}

func newRFNClientHandler(cfg config.SerialConfig, battery byte) (*registerView, *rfnBMS, error) {
	line, err := openRawLine(cfg, "an RFN BMS")
	if err != nil {
		return nil, nil, err
	}
	bms := &rfnBMS{line: line, battery: battery}
	return &registerView{line: line, source: bms}, bms, nil
}

func (b *rfnBMS) setBattery(address byte) { b.battery = address }

func (b *rfnBMS) registersAt(address uint16) (map[uint16]uint16, error) {
	question, ok := rfn.QuestionAt(address)
	if !ok {
		return nil, &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeIllegalDataAddress}
	}
	if err := b.checkLine(); err != nil {
		return nil, err
	}
	var strange []byte
	for range rfnTries {
		var words map[uint16]uint16
		var answered bool
		received, err := b.line.exchange(question.Request(b.battery), rfnWait, func(received []byte) bool {
			words, answered = question.Answer(received, b.battery)
			return answered
		})
		if err != nil {
			return nil, fmt.Errorf("rfn: %w", err)
		}
		if answered {
			return words, nil
		}
		if len(received) > 0 {
			strange = received
		}
	}
	return nil, fmt.Errorf("rfn: %w", noAnswer(fmt.Sprintf("command 0x%02X for battery %d", byte(question), b.battery), strange))
}

// checkLine listens before the first request.
func (b *rfnBMS) checkLine() error {
	if b.quiet {
		return nil
	}
	var heard []byte
	buf := make([]byte, 256)
	for deadline := time.Now().Add(rfnListen); time.Now().Before(deadline); {
		n, err := b.line.conn.Read(buf)
		heard = append(heard, buf[:n]...)
		if isGatewayFull(heard) {
			return ErrGatewayFull
		}
		for {
			frame, rest, ok := rfn.Next(heard)
			heard = rest
			if !ok {
				break
			}
			if frame.IsSearch() {
				return errRFNLink
			}
		}
		if err != nil && !isPause(err) {
			return fmt.Errorf("rfn: %w", err)
		}
	}
	b.quiet = true
	return nil
}
