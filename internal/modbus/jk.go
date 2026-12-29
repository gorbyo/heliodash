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
	"github.com/gorbyo/heliodash/internal/jk"
)

const (
	// jkRound is how long to listen before a battery counts as silent: the
	// first battery goes through all addresses in some 4 s.
	jkRound = 6 * time.Second
	// jkFresh is how long a state stands for the present one: three rounds,
	// since a frame may be damaged.
	jkFresh = 13 * time.Second
	// jkMaxHeard bounds what is kept while no frame is found.
	jkMaxHeard = 4096
)

// errNotHeard is the error of a battery that said nothing on a line that is
// only listened to. A new connection would not help, and it would forget what
// the others said.
var errNotHeard = errors.New("timeout: not heard on the line")

// jkListener hears the states of linked JK BMSes. It never writes to the line.
type jkListener struct {
	line *rawLine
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
	jk.State
	at time.Time
}

// jkClientHandler is the register view of a jkListener.
type jkClientHandler struct {
	registerView
	listener *jkListener
}

func newJKClientHandler(cfg config.SerialConfig, battery byte) (*jkClientHandler, error) {
	line, err := openRawLine(cfg, "a line of JK BMSes")
	if err != nil {
		return nil, err
	}
	l := &jkListener{
		line: line, battery: battery, since: time.Now(), round: jkRound,
		stop: make(chan struct{}), stopped: make(chan struct{}),
		states: map[byte]heardState{}, news: make(chan struct{}),
	}
	go l.listen()
	return &jkClientHandler{registerView{line, l}, l}, nil
}

// Close ends the listening before the connection goes.
func (h *jkClientHandler) Close() error {
	close(h.listener.stop)
	<-h.listener.stopped
	return h.line.conn.Close()
}

func (l *jkListener) setBattery(address byte) { l.battery = address }

// listen takes in the line until it is stopped or the connection fails.
func (l *jkListener) listen() {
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
			state, rest, ok := jk.NextState(heard)
			heard = rest
			if !ok {
				break
			}
			l.tell(func() { l.states[state.Battery] = heardState{state, time.Now()} })
		}
		heard = heard[max(0, len(heard)-jkMaxHeard):]
		if err != nil && !isPause(err) {
			l.tell(func() { l.failure = err })
			return
		}
	}
}

// tell makes a change and wakes who waits for one.
func (l *jkListener) tell(change func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	change()
	close(l.news)
	l.news = make(chan struct{})
}

func (l *jkListener) registersAt(address uint16) (map[uint16]uint16, error) {
	if !jk.HasRegister(address) {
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
func (l *jkListener) state() (jk.State, error) {
	patience := time.NewTimer(time.Until(l.since.Add(l.round)))
	defer patience.Stop()
	for {
		l.mu.Lock()
		state, ok := l.states[l.battery]
		failure, news, others := l.failure, l.news, len(l.states)
		l.mu.Unlock()
		if failure != nil {
			return jk.State{}, fmt.Errorf("jk: %w", failure)
		}
		if ok && time.Since(state.at) < jkFresh {
			return state.State, nil
		}
		select {
		case <-news:
		case <-patience.C:
			return jk.State{}, fmt.Errorf("jk: battery %d: %w (%d others were)", l.battery, errNotHeard, others)
		}
	}
}
