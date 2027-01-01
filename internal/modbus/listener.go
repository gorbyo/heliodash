// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"errors"
	"fmt"
	"sync"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/jk"
	"github.com/gorbyo/heliodash/internal/rfn"
)

// maxHeard bounds what is kept while no frame is found.
const maxHeard = 4096

// batteryState is what a battery said of itself, as registers.
type batteryState interface {
	// Registers returns what the battery would answer to a Modbus read that
	// starts at address, by register.
	Registers(address uint16) map[uint16]uint16
}

// linkProtocol is how linked batteries talk, the first one asking the others.
type linkProtocol struct {
	name, line string
	// round is how long to listen before a battery counts as silent, longer
	// than the first battery takes to go through all addresses.
	round time.Duration
	// fresh is how long a state stands for the present one: three rounds,
	// since a frame may be damaged.
	fresh       time.Duration
	hasRegister func(address uint16) bool
	// next finds the first state in what was heard, see jk.NextState.
	next func(heard []byte) (battery byte, state batteryState, rest []byte, ok bool)
}

// linkProtocols are the protocols that are only listened to.
var linkProtocols = map[driver.Protocol]linkProtocol{
	driver.ProtocolJKListen: {
		name: "jk", line: "a line of JK BMSes", round: 6 * time.Second, fresh: 13 * time.Second, hasRegister: jk.HasRegister,
		next: func(heard []byte) (byte, batteryState, []byte, bool) {
			state, rest, ok := jk.NextState(heard)
			return state.Battery, state, rest, ok
		},
	},
	driver.ProtocolRFNListen: {
		name: "rfn", line: "a line of RFN BMSes", round: 7 * time.Second, fresh: 16 * time.Second, hasRegister: rfn.HasRegister,
		next: func(heard []byte) (byte, batteryState, []byte, bool) {
			values, rest, ok := rfn.NextValues(heard)
			return values.Battery, values, rest, ok
		},
	},
}

// errNotHeard is the error of a battery that said nothing on a line that is
// only listened to. A new connection would not help, and it would forget what
// the others said.
var errNotHeard = errors.New("timeout: not heard on the line")

// lineListener hears the states of linked batteries. It never writes to the
// line.
type lineListener struct {
	protocol linkProtocol
	line     *rawLine
	// battery is the address of the one that is read, its slave ID.
	battery byte
	since   time.Time
	round   time.Duration

	stop    chan struct{}
	stopped chan struct{}

	mu     sync.Mutex
	states map[byte]heardState
	// failure is why the listening ended.
	failure error
	// news is closed and replaced when states or failure change.
	news chan struct{}
}

type heardState struct {
	batteryState
	at time.Time
}

// listenerHandler is the register view of a lineListener.
type listenerHandler struct {
	registerView
	listener *lineListener
}

func newListenerHandler(cfg config.SerialConfig, battery byte, protocol linkProtocol) (*listenerHandler, error) {
	line, err := openRawLine(cfg, protocol.line)
	if err != nil {
		return nil, err
	}
	l := &lineListener{
		protocol: protocol, line: line, battery: battery, since: time.Now(), round: protocol.round,
		stop: make(chan struct{}), stopped: make(chan struct{}),
		states: map[byte]heardState{}, news: make(chan struct{}),
	}
	go l.listen()
	return &listenerHandler{registerView{line, l}, l}, nil
}

// Close ends the listening before the connection goes.
func (h *listenerHandler) Close() error {
	close(h.listener.stop)
	<-h.listener.stopped
	return h.line.conn.Close()
}

func (l *lineListener) setBattery(address byte) { l.battery = address }

// listen takes in the line until it is stopped or the connection fails.
func (l *lineListener) listen() {
	defer close(l.stopped)
	var heard []byte
	buf := make([]byte, 512)
	for {
		select {
		case <-l.stop:
			return
		default:
		}
		n, err := l.line.conn.Read(buf)
		heard = append(heard, buf[:n]...)
		for {
			battery, state, rest, ok := l.protocol.next(heard)
			heard = rest
			if !ok {
				break
			}
			l.tell(func() { l.states[battery] = heardState{state, time.Now()} })
		}
		heard = heard[max(0, len(heard)-maxHeard):]
		if err != nil && !isPause(err) {
			l.tell(func() { l.failure = err })
			return
		}
	}
}

// tell makes a change and wakes who waits for one.
func (l *lineListener) tell(change func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	change()
	close(l.news)
	l.news = make(chan struct{})
}

func (l *lineListener) registersAt(address uint16) (map[uint16]uint16, error) {
	if !l.protocol.hasRegister(address) {
		return nil, &gomodbus.ModbusError{ExceptionCode: gomodbus.ExceptionCodeIllegalDataAddress}
	}
	state, err := l.state()
	if err != nil {
		return nil, err
	}
	return state.Registers(address), nil
}

// state returns the battery's latest state. It waits for one only during the
// first round.
func (l *lineListener) state() (batteryState, error) {
	patience := time.NewTimer(time.Until(l.since.Add(l.round)))
	defer patience.Stop()
	for {
		l.mu.Lock()
		state, ok := l.states[l.battery]
		failure, news, others := l.failure, l.news, len(l.states)
		l.mu.Unlock()
		if failure != nil {
			return nil, fmt.Errorf("%s: %w", l.protocol.name, failure)
		}
		if ok && time.Since(state.at) < l.protocol.fresh {
			return state.batteryState, nil
		}
		select {
		case <-news:
		case <-patience.C:
			return nil, fmt.Errorf("%s: battery %d: %w (%d others were)", l.protocol.name, l.battery, errNotHeard, others)
		}
	}
}
