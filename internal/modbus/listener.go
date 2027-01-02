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
	"github.com/gorbyo/heliodash/internal/seplos"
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
	fresh time.Duration
	// silence is how long nothing at all may come before the connection is
	// taken for a dead one, several rounds.
	silence     time.Duration
	hasRegister func(address uint16) bool
	// function reads its registers, 0 for the holding ones.
	function byte
	// next finds the first thing said in what was heard, and returns what is
	// left to look through; ok is false when more has to be heard.
	next func(heard []byte) (said linkWord, rest []byte, ok bool)
	// request asks for the state of a battery that does not tell it by itself;
	// it is nil for one that does. A nil function is for a line on which
	// nothing may be sent.
	request func(battery byte) []byte
}

// linkWord is what one battery said.
type linkWord struct {
	battery byte
	// state is nil when it was something else.
	state batteryState
	// kind tells the places in a round apart, to know the pause after each.
	kind string
}

// A request goes into a pause of the line, so that it meets no other. It and
// its answer take 0.13 s.
const (
	// pauseLeast is how long the line must have been silent in the last round
	// at the same place.
	pauseLeast = 300 * time.Millisecond
	// quietFrom and quietTo are when to send after the last byte: once it is a
	// pause for sure, and while enough of it is left.
	quietFrom = 40 * time.Millisecond
	quietTo   = 150 * time.Millisecond
	// askedFresh is how long the answer to a request stands for the present
	// state: a battery inside a group is read once a minute, which makes one
	// request a minute.
	askedFresh = 55 * time.Second
	// askedTries is how often a lost request or answer is tried in all, in
	// rounds one after another.
	askedTries = 2
	// askedRest is the time without requests after all tries failed.
	askedRest = 30 * time.Second
)

// linkProtocols are the protocols of lines on which batteries talk by
// themselves.
var linkProtocols = map[driver.Protocol]linkProtocol{
	driver.ProtocolJKListen: {
		name: "jk", line: "a line of JK BMSes", round: 6 * time.Second, fresh: 13 * time.Second, silence: 30 * time.Second, hasRegister: jk.HasRegister,
		next: func(heard []byte) (linkWord, []byte, bool) {
			state, rest, ok := jk.NextState(heard)
			return linkWord{battery: state.Battery, state: state}, rest, ok
		},
	},
	driver.ProtocolRFNLink: {
		name: "rfn", line: "a line of RFN BMSes", round: 7 * time.Second, fresh: 16 * time.Second, silence: 30 * time.Second, hasRegister: rfn.HasRegister,
		next: func(heard []byte) (linkWord, []byte, bool) {
			frame, rest, ok := rfn.Next(heard)
			said := linkWord{battery: frame.Battery, kind: fmt.Sprintf("%d %02X %t", frame.Battery, frame.Command, frame.Answer)}
			if values, isValues := frame.Values(); ok && isValues {
				said.state = values
			}
			return said, rest, ok
		},
		request: func(battery byte) []byte {
			if battery != 0 {
				return nil
			}
			return rfn.ValuesRequest(battery)
		},
	},
	driver.ProtocolSeplosListen: {
		name: "seplos", line: "a line of Seplos BMSes", round: 3 * time.Second, fresh: 5 * time.Second, silence: 30 * time.Second, hasRegister: seplos.HasRegister,
		function: gomodbus.FuncCodeReadInputRegisters,
		next: func(heard []byte) (linkWord, []byte, bool) {
			state, rest, ok := seplos.NextState(heard)
			return linkWord{battery: state.Battery, state: state}, rest, ok
		},
	},
}

// errNotHeard is the error of a battery that said nothing on a line on which
// batteries talk by themselves. A new connection would not help, and it would forget what
// the others said.
var errNotHeard = errors.New("timeout: not heard on the line")

// errLineSilent ends the listening on a connection that brings nothing, such as
// one whose gateway was restarted: who only listens is not told of that. The
// next read connects anew.
var errLineSilent = errors.New("timeout: nothing was heard on the line")

// lineListener hears the states of linked batteries. It writes nothing to the
// line but the request of its protocol, if that has one.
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
	// request is to be sent in the next pauses, at most tries times.
	request []byte
	tries   int
	// restUntil is when a battery that did not answer may be asked again.
	restUntil time.Time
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
	return &listenerHandler{registerView{line, l, protocol.function}, l}, nil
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
	pause := linePause{lasted: map[string]time.Duration{}}
	buf := make([]byte, 512)
	lastByte := time.Now()
	for {
		select {
		case <-l.stop:
			return
		default:
		}
		n, err := l.line.conn.Read(buf)
		heard = append(heard, buf[:n]...)
		now := time.Now()
		if isGatewayFull(buf[:n]) {
			l.tell(func() { l.failure = ErrGatewayFull })
			return
		}
		if n > 0 {
			pause.end(now)
			lastByte = now
		} else if now.Sub(lastByte) >= l.protocol.silence {
			l.tell(func() { l.failure = errLineSilent })
			return
		}
		for {
			said, rest, ok := l.protocol.next(heard)
			heard = rest
			if !ok {
				break
			}
			if said.state != nil {
				l.tell(func() { l.states[said.battery] = heardState{said.state, now} })
			}
			if len(heard) == 0 {
				pause.begin(said.kind)
			}
		}
		if request := l.toSend(&pause, now); request != nil {
			if _, err := l.line.conn.Write(request); err != nil {
				l.tell(func() { l.failure = err })
				return
			}
		}
		heard = heard[max(0, len(heard)-maxHeard):]
		if err != nil && !isPause(err) {
			l.tell(func() { l.failure = err })
			return
		}
	}
}

// linePause follows the pauses of a line on which batteries talk in rounds.
type linePause struct {
	// after is what was said last, empty in the middle of something.
	after string
	// last is when the last byte came.
	last time.Time
	// asked is set once something of ours went into this pause.
	asked bool
	// lasted is how long the line was silent after each thing said, the last
	// time without a request of ours.
	lasted map[string]time.Duration
}

func (p *linePause) begin(after string) { p.after = after }

// end is called for new bytes.
func (p *linePause) end(now time.Time) {
	if p.after != "" && !p.asked {
		p.lasted[p.after] = now.Sub(p.last)
	}
	p.after, p.asked, p.last = "", false, now
}

// open reports whether a request fits into the pause now.
func (p *linePause) open(now time.Time) bool {
	quiet := now.Sub(p.last)
	return p.after != "" && !p.asked && p.lasted[p.after] >= pauseLeast && quiet >= quietFrom && quiet <= quietTo
}

// toSend returns the request to send now, nil for none.
func (l *lineListener) toSend(pause *linePause, now time.Time) []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.request == nil || l.tries == 0 || !pause.open(now) {
		return nil
	}
	pause.asked = true
	l.tries--
	return l.request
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
// first round, or for the answer of a battery that has to be asked.
func (l *lineListener) state() (batteryState, error) {
	patience, fresh := time.Until(l.since.Add(l.round)), l.protocol.fresh
	if l.protocol.request != nil {
		if request := l.protocol.request(l.battery); request != nil {
			fresh = askedFresh
			patience = l.ask(request)
			defer l.stopAsking()
		}
	}
	return l.await(patience, fresh)
}

// ask has the request sent, unless the last answer is still fresh, and
// returns how long to wait.
func (l *lineListener) ask(request []byte) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if state, ok := l.states[l.battery]; ok && time.Since(state.at) < askedFresh {
		return 0
	}
	if time.Now().Before(l.restUntil) {
		return 0
	}
	l.request, l.tries = request, askedTries
	// A round goes by before the pauses are known.
	return (askedTries + 1) * l.round
}

// stopAsking ends the sending; a battery that gave no state gets a rest.
func (l *lineListener) stopAsking() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.request == nil {
		return
	}
	l.request = nil
	if state, ok := l.states[l.battery]; !ok || time.Since(state.at) >= askedFresh {
		l.restUntil = time.Now().Add(askedRest)
	}
}

func (l *lineListener) await(wait, fresh time.Duration) (batteryState, error) {
	patience := time.NewTimer(wait)
	defer patience.Stop()
	for {
		l.mu.Lock()
		state, ok := l.states[l.battery]
		failure, news, others := l.failure, l.news, len(l.states)
		l.mu.Unlock()
		if failure != nil {
			return nil, fmt.Errorf("%s: %w", l.protocol.name, failure)
		}
		if ok && time.Since(state.at) < fresh {
			return state.batteryState, nil
		}
		select {
		case <-news:
		case <-patience.C:
			return nil, fmt.Errorf("%s: battery %d: %w (%d others were)", l.protocol.name, l.battery, errNotHeard, others)
		}
	}
}
