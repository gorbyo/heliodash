// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package modbus

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/linkquality"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

// ConfigProvider supplies the current configuration and the driver of each
// configured device.
type ConfigProvider interface {
	GetConfig() config.Config
	DeviceDriver(id string) driver.Driver
}

// Service polls and writes one device. Devices on the same bus share its
// connection.
type Service struct {
	deviceID string
	provider ConfigProvider
	bus      *Bus
	// stopped, when set, returns an error once nothing more is to be sent.
	stopped func() error
	state   *state.Store

	// health follows each poll group's outcome for the log; it is used
	// only under bus.mu, like the poll itself.
	health    map[registers.PollGroup]*pollHealth
	announced bool
	// impossible is when an impossible value of a point was last logged.
	impossible map[string]time.Time
	// quality counts how the requests get through, nil not to.
	quality *linkquality.Device
	// optional follows the ranges the device may not have; it is used only
	// under bus.mu.
	optional optionalReads
}

// link holds what a request to the device needs: the bus settings, the slave
// ID and the protocol.
type link struct {
	BusID   string
	Serial  config.SerialConfig
	SlaveID uint8
	// Protocol is empty for Modbus.
	Protocol driver.Protocol
	// Pause is the least time before a request to the device.
	Pause time.Duration
}

const maxOpenFailuresPerCycle = 2

// NewService returns the service of device deviceID, which talks through bus
// and records its status and telemetry in runtimeState.
func NewService(deviceID string, provider ConfigProvider, bus *Bus, runtimeState *state.Store) *Service {
	return &Service{
		deviceID: deviceID,
		provider: provider,
		bus:      bus,
		state:    runtimeState,
	}
}

// DeviceID returns the ID of the device the service talks to.
func (s *Service) DeviceID() string { return s.deviceID }

// target resolves the device's current bus settings and driver.
func (s *Service) target() (link, driver.Driver, error) {
	cfg := s.provider.GetConfig()
	device, ok := cfg.Device(s.deviceID)
	if !ok {
		return link{}, nil, fmt.Errorf("device %q is not configured", s.deviceID)
	}
	bus, ok := cfg.Bus(device.Bus)
	if !ok {
		return link{}, nil, fmt.Errorf("bus %q of device %q is not configured", device.Bus, s.deviceID)
	}
	drv := s.provider.DeviceDriver(s.deviceID)
	if drv == nil {
		return link{}, nil, fmt.Errorf("driver of device %q is not initialized", s.deviceID)
	}
	return link{BusID: bus.ID, Serial: bus.SerialConfig, SlaveID: device.SlaveID, Protocol: driver.ProtocolOf(drv), Pause: driver.RequestPauseOf(drv)}, drv, nil
}

// Run polls the device until ctx ends. The bus stays open for the other
// devices on it.
func (s *Service) Run(ctx context.Context) error {
	s.state.SetServiceStatus("modbus", "starting", false, "", time.Time{})
	s.pollScheduler(ctx)
	return nil
}

// NotSentError is the error of a write that ended before anything was sent to
// the device, such as one with a value out of range.
type NotSentError struct{ Err error }

func (e *NotSentError) Error() string { return e.Err.Error() }
func (e *NotSentError) Unwrap() error { return e.Err }

// WriteRegister writes a point and reads it back. An error before the write
// was sent is a NotSentError.
func (s *Service) WriteRegister(id string, value any) (err error) {
	sent := false
	defer func() {
		if err != nil && !sent {
			err = &NotSentError{Err: err}
		}
	}()
	cfg, drv, err := s.target()
	if err != nil {
		return err
	}

	reg, ok := registers.FindByID(drv.Catalog(), id)
	if !ok {
		return fmt.Errorf("unknown register %q", id)
	}
	if !reg.Writable {
		return fmt.Errorf("register %q is not writable", id)
	}

	if strings.TrimSpace(cfg.Serial.Port) == "" {
		return fmt.Errorf("serial port is empty")
	}

	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()

	client, err := s.ensureClientLocked(cfg)
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return err
	}

	encoded, err := reg.EncodeWrite(value)
	if err != nil {
		return err
	}
	if validator, ok := drv.(driver.WriteValidator); ok {
		current := func(id string) (uint16, error) {
			return s.currentRegisterRawLocked(cfg, drv, id)
		}
		if err := validator.ValidateWrite(reg, encoded, current); err != nil {
			return err
		}
	}

	log.Printf("modbus write requested device=%s id=%s address=0x%04X raw=%d value=%v", s.deviceID, reg.ID, reg.Address, encoded, value)
	sent = true
	s.quality.Write(time.Now())
	s.prepareWriteLocked(drv, client)

	if _, err := client.WriteSingleRegister(reg.Address, encoded); err != nil {
		log.Printf("modbus write failed id=%s address=0x%04X raw=%d err=%v", reg.ID, reg.Address, encoded, err)
		if reg.WriteOnly {
			s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
			return fmt.Errorf("write 0x%04X: %w", reg.Address, err)
		}

		// The answer may be lost with the write taken; if it was not taken,
		// send it once more. Gateways such as Solarman loggers drop frames
		// now and then, and the same value written twice does no harm.
		verified, verifyErr := s.verifyWriteLocked(cfg, reg, encoded)
		if !verified {
			log.Printf("modbus write retrying id=%s address=0x%04X raw=%d", reg.ID, reg.Address, encoded)
			retryClient, retryErr := s.ensureClientLocked(cfg)
			if retryErr == nil {
				client = retryClient
				s.prepareWriteLocked(drv, client)
				s.quality.Rewrite(time.Now())
				_, retryErr = client.WriteSingleRegister(reg.Address, encoded)
			}
			if retryErr != nil {
				verified, verifyErr = s.verifyWriteLocked(cfg, reg, encoded)
				if !verified {
					if verifyErr != nil {
						log.Printf("modbus write verification failed id=%s address=0x%04X raw=%d err=%v", reg.ID, reg.Address, encoded, verifyErr)
						s.state.SetServiceStatus("modbus", "error", false, verifyErr.Error(), time.Time{})
					} else {
						s.state.SetServiceStatus("modbus", "error", false, retryErr.Error(), time.Time{})
					}
					return fmt.Errorf("write 0x%04X: %w (sent twice)", reg.Address, retryErr)
				}
				log.Printf("modbus write recovered by verification id=%s address=0x%04X raw=%d", reg.ID, reg.Address, encoded)
			}
		} else {
			log.Printf("modbus write recovered by verification id=%s address=0x%04X raw=%d", reg.ID, reg.Address, encoded)
		}
		if refreshed, refreshErr := s.ensureClientLocked(cfg); refreshErr == nil {
			client = refreshed
		}
	}

	now := time.Now().UTC()
	if reg.WriteOnly {
		s.state.SetServiceStatus("modbus", "connected", true, "", now)
		return nil
	}

	optimistic, err := reg.Decode([]uint16{encoded}, now)
	if err != nil {
		return err
	}
	s.state.UpsertTelemetry([]registers.DecodedValue{optimistic})

	payload, err := s.readHoldingWithRetryLocked(client, cfg, reg.Address, reg.Count)
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return fmt.Errorf("write 0x%04X readback: %w", reg.Address, err)
	}
	words, err := registers.WordsFromBytes(payload, reg.Count)
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return fmt.Errorf("write 0x%04X readback decode: %w", reg.Address, err)
	}
	decoded, err := reg.Decode(words[:reg.Count], now)
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return fmt.Errorf("write 0x%04X readback decode: %w", reg.Address, err)
	}
	if len(decoded.RawWords) == 0 || decoded.RawWords[0] != encoded {
		err := fmt.Errorf("write 0x%04X readback mismatch: wrote raw %d, read raw %d (%s)", reg.Address, encoded, decoded.Raw, decoded.Rendered)
		s.state.UpsertTelemetry([]registers.DecodedValue{decoded})
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return err
	}

	s.state.UpsertTelemetry([]registers.DecodedValue{decoded})
	log.Printf("modbus write confirmed by readback id=%s address=0x%04X rendered=%s", reg.ID, reg.Address, decoded.Rendered)
	s.readAlsoChangedLocked(cfg, drv, reg)
	s.state.SetServiceStatus("modbus", "connected", true, "", now)
	return nil
}

// readAlsoChangedLocked reads again the points the device changes along with
// a write to reg, so that they do not show old values until the next slow
// poll. The write itself has succeeded: a failure here is only logged.
func (s *Service) readAlsoChangedLocked(cfg link, drv driver.Driver, reg registers.Register) {
	if len(reg.AlsoChanges) == 0 {
		return
	}
	time.Sleep(150 * time.Millisecond)
	for _, id := range reg.AlsoChanges {
		other, ok := registers.FindByID(drv.Catalog(), id)
		if !ok {
			continue
		}
		decoded, err := s.readPointLocked(cfg, other)
		if err != nil {
			log.Printf("modbus read after write failed id=%s address=0x%04X err=%v", other.ID, other.Address, err)
			continue
		}
		s.state.UpsertTelemetry([]registers.DecodedValue{decoded})
		log.Printf("modbus read after write of %s id=%s address=0x%04X rendered=%s", reg.ID, other.ID, other.Address, decoded.Rendered)
	}
}

func (s *Service) readPointLocked(cfg link, reg registers.Register) (registers.DecodedValue, error) {
	client, err := s.ensureClientLocked(cfg)
	if err != nil {
		return registers.DecodedValue{}, err
	}
	payload, err := s.readWithRetryLocked(client, cfg, reg.ReadTable(), reg.Address, reg.Count)
	if err != nil {
		return registers.DecodedValue{}, err
	}
	words, err := registers.WordsFromBytes(payload, reg.Count)
	if err != nil {
		return registers.DecodedValue{}, err
	}
	return reg.Decode(words[:reg.Count], time.Now().UTC())
}

// ReadHoldingWords performs a serialized, retrying read for protocol features
// that span multiple registers and do not belong in the telemetry catalog.
func (s *Service) ReadHoldingWords(address, count uint16) ([]uint16, error) {
	if count == 0 {
		return nil, fmt.Errorf("holding register count must be greater than zero")
	}

	cfg, _, err := s.target()
	if err != nil {
		return nil, err
	}

	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	return s.readHoldingWordsLocked(cfg, address, count)
}

func (s *Service) readHoldingWordsLocked(cfg link, address, count uint16) ([]uint16, error) {
	if count == 0 {
		return nil, fmt.Errorf("holding register count must be greater than zero")
	}
	client, err := s.ensureClientLocked(cfg)
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return nil, err
	}
	payload, err := s.readHoldingWithRetryLocked(client, cfg, address, count)
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return nil, fmt.Errorf("read 0x%04X/%d: %w", address, count, err)
	}
	words, err := registers.WordsFromBytes(payload, count)
	if err != nil {
		return nil, fmt.Errorf("decode 0x%04X/%d: %w", address, count, err)
	}
	s.state.SetServiceStatus("modbus", "connected", true, "", time.Now().UTC())
	return append([]uint16(nil), words[:count]...), nil
}

// WriteHoldingWords writes one or more contiguous registers and verifies the
// result. Callers must use fixed protocol addresses and validate values first.
func (s *Service) WriteHoldingWords(address uint16, values []uint16) error {
	if len(values) == 0 || len(values) > int(^uint16(0)) {
		return fmt.Errorf("holding register values must contain between 1 and 65535 words")
	}

	cfg, drv, err := s.target()
	if err != nil {
		return err
	}

	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	return s.writeHoldingWordsLocked(cfg, drv, address, values, true)
}

// writeHoldingWordsLocked writes and verifies; prepare sends the driver's
// unlock first, which a caller that sent it already leaves out.
func (s *Service) writeHoldingWordsLocked(cfg link, drv driver.Driver, address uint16, values []uint16, prepare bool) error {
	if len(values) == 0 || len(values) > int(^uint16(0)) {
		return fmt.Errorf("holding register values must contain between 1 and 65535 words")
	}
	client, err := s.ensureClientLocked(cfg)
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return err
	}

	log.Printf("modbus block write requested device=%s address=0x%04X count=%d raw=%v", s.deviceID, address, len(values), values)
	if prepare {
		s.prepareWriteLocked(drv, client)
	}
	s.quality.Write(time.Now())
	err = sendWords(client, address, values)
	if err != nil {
		// As for one register: the words may have been taken with the answer
		// lost; if not, they are sent once more.
		log.Printf("modbus block write failed address=0x%04X count=%d err=%v; retrying", address, len(values), err)
		time.Sleep(150 * time.Millisecond)
		s.closeLocked()
		client, err = s.ensureClientLocked(cfg)
		if err == nil {
			if s.wordsInPlaceLocked(client, cfg, address, values) {
				log.Printf("modbus block write recovered by verification address=0x%04X count=%d", address, len(values))
				s.state.SetServiceStatus("modbus", "connected", true, "", time.Now().UTC())
				return nil
			}
			if prepare {
				s.prepareWriteLocked(drv, client)
			}
			s.quality.Rewrite(time.Now())
			err = sendWords(client, address, values)
		}
		if err != nil {
			s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
			return fmt.Errorf("write 0x%04X/%d: %w (sent twice)", address, len(values), err)
		}
	}

	time.Sleep(150 * time.Millisecond)
	payload, err := s.readHoldingWithRetryLocked(client, cfg, address, uint16(len(values)))
	if err != nil {
		return fmt.Errorf("write 0x%04X/%d readback: %w", address, len(values), err)
	}
	readback, err := registers.WordsFromBytes(payload, uint16(len(values)))
	if err != nil {
		return fmt.Errorf("write 0x%04X/%d readback decode: %w", address, len(values), err)
	}
	for index, expected := range values {
		if readback[index] != expected {
			return &driver.ReadbackError{Address: address, Offset: index, Wrote: expected, Read: readback[index]}
		}
	}

	now := time.Now().UTC()
	s.state.SetServiceStatus("modbus", "connected", true, "", now)
	log.Printf("modbus block write confirmed address=0x%04X count=%d", address, len(values))
	return nil
}

// sendWords writes values from address: function 6 for one word, 16 for more.
func sendWords(client gomodbus.Client, address uint16, values []uint16) error {
	if len(values) == 1 {
		_, err := client.WriteSingleRegister(address, values[0])
		return err
	}
	payload := make([]byte, len(values)*2)
	for index, value := range values {
		payload[index*2] = byte(value >> 8)
		payload[index*2+1] = byte(value)
	}
	_, err := client.WriteMultipleRegisters(address, uint16(len(values)), payload)
	return err
}

// wordsInPlaceLocked reads whether the device already holds values from
// address.
func (s *Service) wordsInPlaceLocked(client gomodbus.Client, cfg link, address uint16, values []uint16) bool {
	payload, err := s.readHoldingWithRetryLocked(client, cfg, address, uint16(len(values)))
	if err != nil {
		return false
	}
	words, err := registers.WordsFromBytes(payload, uint16(len(values)))
	if err != nil {
		return false
	}
	for index, expected := range values {
		if words[index] != expected {
			return false
		}
	}
	return true
}

// Exclusive runs fn with the bus to itself: polls of this device and of the
// others on its bus wait until fn returns, so fn can time its writes.
func (s *Service) Exclusive(fn func(io driver.WordIO) error) error {
	cfg, drv, err := s.target()
	if err != nil {
		return err
	}
	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	return fn(&lockedWordIO{service: s, cfg: cfg, drv: drv})
}

// lockedWordIO reads and writes while Exclusive holds the bus.
type lockedWordIO struct {
	service  *Service
	cfg      link
	drv      driver.Driver
	prepared bool
}

// PrepareWrites sends the driver's unlock now, so a write that must land at
// a given moment does not wait for it: on some links the unlock gets no
// answer and costs a full timeout. The writes that follow leave it out.
func (io *lockedWordIO) PrepareWrites() error {
	client, err := io.service.ensureClientLocked(io.cfg)
	if err != nil {
		return err
	}
	io.service.prepareWriteLocked(io.drv, client)
	io.prepared = true
	return nil
}

func (io *lockedWordIO) ReadHoldingWords(address, count uint16) ([]uint16, error) {
	return io.service.readHoldingWordsLocked(io.cfg, address, count)
}

func (io *lockedWordIO) WriteHoldingWords(address uint16, values []uint16) error {
	return io.service.writeHoldingWordsLocked(io.cfg, io.drv, address, values, !io.prepared)
}

// currentRegisterRawLocked returns the raw value of a point from the latest
// telemetry, reading it from the device when it has not been polled yet.
func (s *Service) currentRegisterRawLocked(cfg link, drv driver.Driver, id string) (uint16, error) {
	if value, ok := rawFromSnapshot(s.state.Snapshot(), id); ok {
		return value, nil
	}

	reg, ok := registers.FindByID(drv.Catalog(), id)
	if !ok {
		return 0, fmt.Errorf("unknown register %q", id)
	}
	if reg.Count != 1 {
		return 0, fmt.Errorf("register %s spans %d registers", reg.ID, reg.Count)
	}

	client, err := s.ensureClientLocked(cfg)
	if err != nil {
		return 0, err
	}

	payload, err := s.readWithRetryLocked(client, cfg, reg.ReadTable(), reg.Address, reg.Count)
	if err != nil {
		return 0, err
	}

	words, err := registers.WordsFromBytes(payload, reg.Count)
	if err != nil {
		return 0, err
	}
	return words[0], nil
}

func rawFromSnapshot(snapshot state.Snapshot, id string) (uint16, bool) {
	for _, value := range snapshot.Telemetry {
		if value.ID != id {
			continue
		}
		if len(value.RawWords) == 1 {
			return value.RawWords[0], true
		}
		if value.Raw < 0 || value.Raw > int64(^uint16(0)) {
			return 0, false
		}
		return uint16(value.Raw), true
	}

	return 0, false
}

// prepareWriteLocked runs the driver's pre-write protocol steps, if it has
// any, each with the shorter timeout it asks for. The caller holds bus.mu.
func (s *Service) prepareWriteLocked(drv driver.Driver, client gomodbus.Client) {
	preparer, ok := drv.(driver.WritePreparer)
	if !ok {
		return
	}
	preparer.PrepareWrite(client, s.bus.withTimeoutLocked)
}

func (s *Service) pollScheduler(ctx context.Context) {
	cfg := s.provider.GetConfig()
	now := time.Now()
	nextFast := now
	nextSlow := now.Add(initialSlowOffset(cfg))

	for {
		now = time.Now()
		ran := false

		if !nextFast.After(now) {
			s.pollGroup(registers.GroupFast)
			nextFast = time.Now().Add(s.pollInterval(registers.GroupFast))
			ran = true
		}

		now = time.Now()
		if !nextSlow.After(now) {
			s.pollGroup(registers.GroupSlow)
			nextSlow = time.Now().Add(s.pollInterval(registers.GroupSlow))
			ran = true
		}

		if ran {
			continue
		}

		waitFor := time.Until(nextFast)
		if slowWait := time.Until(nextSlow); slowWait < waitFor {
			waitFor = slowWait
		}
		if waitFor < 0 {
			waitFor = 0
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(waitFor):
		}
	}
}

// groupMemberInterval is how often at most a battery inside a group that its BMS
// reports is read: the group already gives the values that must be fresh, and a Bluetooth link
// serves them all.
const groupMemberInterval = time.Minute

// pollInterval is the pause between two reads of a poll group.
func (s *Service) pollInterval(group registers.PollGroup) time.Duration {
	cfg := s.provider.GetConfig()
	interval := cfg.Polling.SlowInterval.Duration
	if group == registers.GroupFast {
		interval = cfg.Polling.FastInterval.Duration
	}
	if dev, ok := cfg.Device(s.deviceID); ok && dev.PartOf != "" {
		if group, ok := cfg.Device(dev.PartOf); !ok || !group.ComputedGroup() {
			return max(interval, groupMemberInterval)
		}
	}
	return interval
}

func initialSlowOffset(cfg config.Config) time.Duration {
	offset := cfg.Polling.FastInterval.Duration / 2
	if offset <= 0 {
		return time.Second
	}
	return offset
}

func (s *Service) pollGroup(group registers.PollGroup) {
	now := time.Now().UTC()
	cfg, drv, err := s.target()
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return
	}

	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()

	reopenPerRange := shouldReopenPerRange(cfg)
	if reopenPerRange {
		// The SRNE setup on the target host proved unstable when a serial
		// session stayed open across multiple reads. Reopening per range is
		// intentional for local USB adapters, but TCP converters tend to behave
		// better when one connection is kept for the whole poll cycle.
		s.closeLocked()
		defer s.closeLocked()
	}

	plan := driver.ReadPlan(drv, group)
	values := make([]registers.DecodedValue, 0, len(registers.ByGroup(drv.Catalog(), group)))
	errors := make([]string, 0)
	openFailures := 0
	absent := 0
	s.optional.follow(drv)

	for idx, readRange := range plan {
		if readRange.Optional && s.optional.skip(readRange, now) {
			absent++
			continue
		}
		client, err := s.ensureClientLocked(cfg)
		if err != nil {
			openFailures++
			errors = append(errors, fmt.Sprintf("0x%04X/%d: %v", readRange.Start, readRange.Count, err))
			if openFailures >= maxOpenFailuresPerCycle {
				// The ranges left out are lost as well.
				for _, left := range plan[idx:] {
					s.countRead(left, attempts{}, notConnectedError{err})
				}
				errors = append(errors, "serial port could not be reopened, aborting poll cycle early")
				break
			}
			s.countRead(readRange, attempts{}, notConnectedError{err})
			if idx < len(plan)-1 {
				time.Sleep(200 * time.Millisecond)
			}
			continue
		}
		openFailures = 0

		payload, tried, err := s.readAttemptsLocked(client, cfg, readRange.Table, readRange.Start, readRange.Count)
		if reopenPerRange {
			s.closeLocked()
		}
		if readRange.Optional {
			if s.optional.absent(readRange, err, now) {
				absent++
				s.state.SetAbsent(pointIDs(readRange), true)
				log.Printf("device %s does not have %s, left out", s.deviceID, strings.Join(pointIDs(readRange), ", "))
				continue
			}
			if err == nil {
				s.state.SetAbsent(pointIDs(readRange), false)
			}
		}
		s.countRead(readRange, tried, err)
		if err != nil {
			errors = append(errors, fmt.Sprintf("0x%04X/%d: %v", readRange.Start, readRange.Count, err))
			if idx < len(plan)-1 {
				time.Sleep(200 * time.Millisecond)
			}
			continue
		}

		words, err := registers.WordsFromBytes(payload, readRange.Count)
		if err != nil {
			errors = append(errors, fmt.Sprintf("0x%04X/%d: %v", readRange.Start, readRange.Count, err))
			if idx < len(plan)-1 {
				time.Sleep(200 * time.Millisecond)
			}
			continue
		}

		for _, reg := range readRange.Registers {
			offset := int(reg.Address - readRange.Start)
			end := offset + int(reg.Count)
			if offset < 0 || end > len(words) {
				errors = append(errors, fmt.Sprintf("0x%04X: range decode overflow", reg.Address))
				continue
			}

			decoded, err := reg.Decode(words[offset:end], now)
			if err != nil {
				errors = append(errors, fmt.Sprintf("0x%04X: %v", reg.Address, err))
				continue
			}

			values = append(values, decoded)
		}

		if idx < len(plan)-1 {
			time.Sleep(200 * time.Millisecond)
		}
	}

	if len(values) > 0 {
		s.logImpossible(now, s.state.UpsertTelemetry(values))
		if len(errors) > 0 {
			s.state.SetServiceStatus("modbus", pollDegraded, true, strings.Join(errors, " | "), now)
			s.logHealth(cfg, group, now, pollDegraded, errors)
			return
		}
		s.state.SetServiceStatus("modbus", pollConnected, true, "", now)
		s.logHealth(cfg, group, now, pollConnected, nil)
		return
	}

	if len(errors) == 0 && absent > 0 {
		return // all of this group is optional, and absent
	}
	if len(errors) == 0 {
		errors = append(errors, "no registers configured")
	}
	s.state.SetServiceStatus("modbus", pollError, false, strings.Join(errors, " | "), time.Time{})
	s.logHealth(cfg, group, now, pollError, errors)
}

// impossibleLogEvery is how often a point's impossible values are logged.
const impossibleLogEvery = time.Hour

// logImpossible logs values that no device can measure. The caller holds
// bus.mu.
func (s *Service) logImpossible(now time.Time, values []registers.DecodedValue) {
	for _, v := range values {
		if last, ok := s.impossible[v.ID]; ok && now.Sub(last) < impossibleLogEvery {
			continue
		}
		if s.impossible == nil {
			s.impossible = map[string]time.Time{}
		}
		s.impossible[v.ID] = now
		log.Printf("device %s: impossible %s dropped: %s %s, registers %04X", s.deviceID, v.ID, v.Rendered, v.Unit, v.RawWords)
	}
}

// logHealth logs a change in the outcome of a poll group. A device's first
// success is logged once, not once per group. The caller holds bus.mu.
func (s *Service) logHealth(cfg link, group registers.PollGroup, now time.Time, outcome string, errs []string) {
	if s.health == nil {
		s.health = make(map[registers.PollGroup]*pollHealth)
	}
	h, ok := s.health[group]
	if !ok {
		h = &pollHealth{}
		s.health[group] = h
	}
	message := h.observe(now, outcome, errs, s.announced)
	if outcome != pollError {
		s.announced = true
	}
	if message == "" {
		return
	}
	log.Printf("device %s slave %d on %s, %s points: %s",
		s.deviceID, cfg.SlaveID, describeLink(cfg.BusID, cfg.Serial.Port), group, message)
}

func shouldReopenPerRange(cfg link) bool {
	if !cfg.Protocol.IsModbus() {
		return false
	}
	mode, err := cfg.Serial.ConnectionMode()
	return err != nil || mode == config.ConnectionModeRTU
}

func (s *Service) readHoldingWithRetryLocked(client gomodbus.Client, cfg link, address, count uint16) ([]byte, error) {
	return s.readWithRetryLocked(client, cfg, registers.TableHolding, address, count)
}

// readWithRetryLocked reads count registers of table, reconnecting and
// retrying once on failure.
func (s *Service) readWithRetryLocked(client gomodbus.Client, cfg link, table registers.Table, address, count uint16) ([]byte, error) {
	payload, _, err := s.readAttemptsLocked(client, cfg, table, address, count)
	return payload, err
}

// readAttemptsLocked is readWithRetryLocked that tells what it went through.
func (s *Service) readAttemptsLocked(client gomodbus.Client, cfg link, table registers.Table, address, count uint16) ([]byte, attempts, error) {
	s.bus.restLocked(cfg.Pause)
	started := time.Now()
	payload, err := readTable(client, table, address, count)
	if err == nil {
		return payload, attempts{took: time.Since(started)}, nil
	}
	tried := attempts{first: err}
	if errors.Is(err, errNotHeard) {
		return nil, tried, err
	}

	time.Sleep(100 * time.Millisecond)
	s.closeLocked()

	reconnectedClient, reconnectErr := s.ensureClientLocked(cfg)
	if reconnectErr != nil {
		return nil, tried, fmt.Errorf("%v; reconnect failed: %w", err, reconnectErr)
	}

	s.bus.restLocked(cfg.Pause)
	started = time.Now()
	payload, retryErr := readTable(reconnectedClient, table, address, count)
	if retryErr != nil {
		return nil, tried, retryErr
	}
	tried.took = time.Since(started)

	return payload, tried, nil
}

// readTable reads registers with the function code of table: 3 for holding
// registers, 4 for input registers.
func readTable(client gomodbus.Client, table registers.Table, address, count uint16) ([]byte, error) {
	switch table {
	case "", registers.TableHolding:
		return client.ReadHoldingRegisters(address, count)
	case registers.TableInput:
		return client.ReadInputRegisters(address, count)
	default:
		return nil, fmt.Errorf("unsupported register table %q", table)
	}
}

func (s *Service) verifyWriteLocked(cfg link, reg registers.Register, expected uint16) (bool, error) {
	time.Sleep(150 * time.Millisecond)
	s.closeLocked()

	client, err := s.ensureClientLocked(cfg)
	if err != nil {
		return false, err
	}

	payload, err := s.readHoldingWithRetryLocked(client, cfg, reg.Address, reg.Count)
	if err != nil {
		return false, err
	}

	words, err := registers.WordsFromBytes(payload, reg.Count)
	if err != nil {
		return false, err
	}

	if len(words) == 0 {
		return false, fmt.Errorf("empty verification payload")
	}

	return words[0] == expected, nil
}

func (s *Service) ensureClientLocked(cfg link) (gomodbus.Client, error) {
	client, err := s.bus.clientLocked(cfg.Serial, cfg.SlaveID, cfg.Protocol)
	if err != nil {
		return nil, err
	}
	return s.bus.pacedLocked(client, cfg.Pause), nil
}

func (s *Service) closeLocked() {
	s.bus.closeLocked()
}
