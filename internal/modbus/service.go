package modbus

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	gomodbus "github.com/goburrow/modbus"

	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/registers"
	"github.com/gorbyo/solargo/internal/state"
)

type ConfigProvider interface {
	GetConfig() config.Config
}

type Service struct {
	provider ConfigProvider
	state    *state.Store

	mu      sync.Mutex
	key     string
	handler interface {
		Close() error
	}
	client gomodbus.Client
}

const unlockRegisterAddress = 0xE203
const maxOpenFailuresPerCycle = 2

func NewService(provider ConfigProvider, runtimeState *state.Store) *Service {
	return &Service{
		provider: provider,
		state:    runtimeState,
	}
}

func (s *Service) Run(ctx context.Context) error {
	s.state.SetServiceStatus("modbus", "starting", false, "", time.Time{})
	s.pollScheduler(ctx)
	s.close()
	return nil
}

func (s *Service) WriteRegister(id string, value any) error {
	cfg := s.provider.GetConfig()
	inverterType, err := cfg.Device.NormalizedInverterType()
	if err != nil {
		return err
	}

	reg, ok := registers.FindByIDForInverterType(id, inverterType)
	if !ok {
		return fmt.Errorf("unknown register %q", id)
	}
	if !reg.Writable {
		return fmt.Errorf("register %q is not writable", id)
	}

	if strings.TrimSpace(cfg.Serial.Port) == "" {
		return fmt.Errorf("serial port is empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	client, err := s.ensureClientLocked(cfg)
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return err
	}

	encoded, err := reg.EncodeWrite(value)
	if err != nil {
		return err
	}
	if err := s.validateWriteLocked(cfg, reg, encoded); err != nil {
		return err
	}

	log.Printf("modbus write requested id=%s address=0x%04X raw=%d value=%v", reg.ID, reg.Address, encoded, value)
	s.unlockBeforeWriteLocked(client)

	if _, err := client.WriteSingleRegister(reg.Address, encoded); err != nil {
		log.Printf("modbus write failed id=%s address=0x%04X raw=%d err=%v", reg.ID, reg.Address, encoded, err)
		if reg.WriteOnly {
			s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
			return fmt.Errorf("write 0x%04X: %w", reg.Address, err)
		}

		verified, verifyErr := s.verifyWriteLocked(cfg, reg, encoded)
		if !verified {
			if verifyErr != nil {
				log.Printf("modbus write verification failed id=%s address=0x%04X raw=%d err=%v", reg.ID, reg.Address, encoded, verifyErr)
				s.state.SetServiceStatus("modbus", "error", false, verifyErr.Error(), time.Time{})
			} else {
				s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
			}
			return fmt.Errorf("write 0x%04X: %w", reg.Address, err)
		}
		log.Printf("modbus write recovered by verification id=%s address=0x%04X raw=%d", reg.ID, reg.Address, encoded)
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
	if decoded.Raw != int64(encoded) {
		err := fmt.Errorf("write 0x%04X readback mismatch: wrote raw %d, read raw %d (%s)", reg.Address, encoded, decoded.Raw, decoded.Rendered)
		s.state.UpsertTelemetry([]registers.DecodedValue{decoded})
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return err
	}

	s.state.UpsertTelemetry([]registers.DecodedValue{decoded})
	log.Printf("modbus write confirmed by readback id=%s address=0x%04X rendered=%s", reg.ID, reg.Address, decoded.Rendered)
	s.state.SetServiceStatus("modbus", "connected", true, "", now)
	return nil
}

// ReadHoldingWords performs a serialized, retrying read for protocol features
// that span multiple registers and do not belong in the telemetry catalog.
func (s *Service) ReadHoldingWords(address, count uint16) ([]uint16, error) {
	if count == 0 {
		return nil, fmt.Errorf("holding register count must be greater than zero")
	}

	cfg := s.provider.GetConfig()
	if strings.TrimSpace(cfg.Serial.Port) == "" {
		return nil, fmt.Errorf("serial port is empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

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

	cfg := s.provider.GetConfig()
	if strings.TrimSpace(cfg.Serial.Port) == "" {
		return fmt.Errorf("serial port is empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	client, err := s.ensureClientLocked(cfg)
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return err
	}

	log.Printf("modbus block write requested address=0x%04X count=%d raw=%v", address, len(values), values)
	s.unlockBeforeWriteLocked(client)
	if len(values) == 1 {
		_, err = client.WriteSingleRegister(address, values[0])
	} else {
		payload := make([]byte, len(values)*2)
		for index, value := range values {
			payload[index*2] = byte(value >> 8)
			payload[index*2+1] = byte(value)
		}
		_, err = client.WriteMultipleRegisters(address, uint16(len(values)), payload)
	}
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return fmt.Errorf("write 0x%04X/%d: %w", address, len(values), err)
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
			return fmt.Errorf("write 0x%04X readback mismatch at offset %d: wrote %d, read %d", address, index, expected, readback[index])
		}
	}

	now := time.Now().UTC()
	s.state.SetServiceStatus("modbus", "connected", true, "", now)
	log.Printf("modbus block write confirmed address=0x%04X count=%d", address, len(values))
	return nil
}

const batterySOCThresholdGap uint16 = 5

func (s *Service) validateWriteLocked(cfg config.Config, reg registers.Register, encoded uint16) error {
	switch reg.ID {
	case "battery_discharge_cutoff_soc":
		alarmValue, err := s.currentRegisterRawLocked(cfg, "battery_low_soc_alarm")
		if err != nil {
			return err
		}
		if encoded+batterySOCThresholdGap > alarmValue {
			return fmt.Errorf(
				"battery_discharge_cutoff_soc must be at least %d percentage points below battery_low_soc_alarm (%d%%)",
				batterySOCThresholdGap,
				alarmValue,
			)
		}
	case "battery_low_soc_alarm":
		cutoffValue, err := s.currentRegisterRawLocked(cfg, "battery_discharge_cutoff_soc")
		if err != nil {
			return err
		}
		if encoded < cutoffValue+batterySOCThresholdGap {
			return fmt.Errorf(
				"battery_low_soc_alarm must be at least %d percentage points above battery_discharge_cutoff_soc (%d%%)",
				batterySOCThresholdGap,
				cutoffValue,
			)
		}
		startValue, err := s.currentRegisterRawLocked(cfg, "battery_discharge_start")
		if err != nil {
			return err
		}
		if encoded+batterySOCThresholdGap > startValue {
			return fmt.Errorf(
				"battery_low_soc_alarm must be at least %d percentage points below battery_discharge_start (%d%%)",
				batterySOCThresholdGap,
				startValue,
			)
		}
	case "battery_discharge_stop":
		startValue, err := s.currentRegisterRawLocked(cfg, "battery_discharge_start")
		if err != nil {
			return err
		}
		if encoded > startValue {
			return fmt.Errorf("battery_discharge_stop must be less than or equal to battery_discharge_start (%d%%)", startValue)
		}
	case "battery_discharge_start":
		stopValue, err := s.currentRegisterRawLocked(cfg, "battery_discharge_stop")
		if err != nil {
			return err
		}
		if encoded < stopValue {
			return fmt.Errorf("battery_discharge_start must be greater than or equal to battery_discharge_stop (%d%%)", stopValue)
		}
		alarmValue, err := s.currentRegisterRawLocked(cfg, "battery_low_soc_alarm")
		if err != nil {
			return err
		}
		if encoded < alarmValue+batterySOCThresholdGap {
			return fmt.Errorf(
				"battery_discharge_start must be at least %d percentage points above battery_low_soc_alarm (%d%%)",
				batterySOCThresholdGap,
				alarmValue,
			)
		}
	}

	return nil
}

func (s *Service) currentRegisterRawLocked(cfg config.Config, id string) (uint16, error) {
	if value, ok := rawFromSnapshot(s.state.Snapshot(), id); ok {
		return value, nil
	}

	inverterType, err := cfg.Device.NormalizedInverterType()
	if err != nil {
		return 0, err
	}

	reg, ok := registers.FindByIDForInverterType(id, inverterType)
	if !ok {
		return 0, fmt.Errorf("unknown register %q", id)
	}

	client, err := s.ensureClientLocked(cfg)
	if err != nil {
		return 0, err
	}

	payload, err := s.readHoldingWithRetryLocked(client, cfg, reg.Address, reg.Count)
	if err != nil {
		return 0, err
	}

	words, err := registers.WordsFromBytes(payload, reg.Count)
	if err != nil {
		return 0, err
	}

	decoded, err := reg.Decode(words[:reg.Count], time.Now().UTC())
	if err != nil {
		return 0, err
	}

	if decoded.Raw < 0 || decoded.Raw > int64(^uint16(0)) {
		return 0, fmt.Errorf("register %s raw value %d is out of uint16 range", reg.ID, decoded.Raw)
	}

	return uint16(decoded.Raw), nil
}

func rawFromSnapshot(snapshot state.Snapshot, id string) (uint16, bool) {
	for _, value := range snapshot.Telemetry {
		if value.ID != id {
			continue
		}
		if value.Raw < 0 || value.Raw > int64(^uint16(0)) {
			return 0, false
		}
		return uint16(value.Raw), true
	}

	return 0, false
}

func (s *Service) unlockBeforeWriteLocked(client gomodbus.Client) {
	if _, err := client.WriteSingleRegister(unlockRegisterAddress, 0); err != nil {
		if isAcknowledgeException(err) {
			log.Printf("modbus unlock acknowledged address=0x%04X", unlockRegisterAddress)
		} else {
			log.Printf("modbus unlock write failed address=0x%04X err=%v", unlockRegisterAddress, err)
		}
	}
	time.Sleep(100 * time.Millisecond)
}

func isAcknowledgeException(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "exception '5'")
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
			nextFast = time.Now().Add(s.provider.GetConfig().Polling.FastInterval.Duration)
			ran = true
		}

		now = time.Now()
		if !nextSlow.After(now) {
			s.pollGroup(registers.GroupSlow)
			nextSlow = time.Now().Add(s.provider.GetConfig().Polling.SlowInterval.Duration)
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

func initialSlowOffset(cfg config.Config) time.Duration {
	offset := cfg.Polling.FastInterval.Duration / 2
	if offset <= 0 {
		return time.Second
	}
	return offset
}

func (s *Service) pollGroup(group registers.PollGroup) {
	cfg := s.provider.GetConfig()
	now := time.Now().UTC()

	if strings.TrimSpace(cfg.Serial.Port) == "" {
		s.state.SetServiceStatus("modbus", "disabled", false, "serial port is empty", time.Time{})
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	reopenPerRange := shouldReopenPerRange(cfg)
	if reopenPerRange {
		// The SRNE setup on the target host proved unstable when a serial
		// session stayed open across multiple reads. Reopening per range is
		// intentional for local USB adapters, but TCP converters tend to behave
		// better when one connection is kept for the whole poll cycle.
		s.closeLocked()
		defer s.closeLocked()
	}

	plan := s.readPlanForGroup(group, cfg)
	inverterType, err := cfg.Device.NormalizedInverterType()
	if err != nil {
		s.state.SetServiceStatus("modbus", "error", false, err.Error(), time.Time{})
		return
	}
	values := make([]registers.DecodedValue, 0, len(registers.ByGroupForInverterType(group, inverterType)))
	errors := make([]string, 0)
	openFailures := 0

	for idx, readRange := range plan {
		client, err := s.ensureClientLocked(cfg)
		if err != nil {
			openFailures++
			errors = append(errors, fmt.Sprintf("0x%04X/%d: %v", readRange.Start, readRange.Count, err))
			if openFailures >= maxOpenFailuresPerCycle {
				errors = append(errors, "serial port could not be reopened, aborting poll cycle early")
				break
			}
			if idx < len(plan)-1 {
				time.Sleep(200 * time.Millisecond)
			}
			continue
		}
		openFailures = 0

		payload, err := s.readHoldingWithRetryLocked(client, cfg, readRange.Start, readRange.Count)
		if reopenPerRange {
			s.closeLocked()
		}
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
		s.state.UpsertTelemetry(values)
		if len(errors) > 0 {
			s.state.SetServiceStatus("modbus", "degraded", true, strings.Join(errors, " | "), now)
			return
		}
		s.state.SetServiceStatus("modbus", "connected", true, "", now)
		return
	}

	if len(errors) == 0 {
		errors = append(errors, "no registers configured")
	}
	s.state.SetServiceStatus("modbus", "error", false, strings.Join(errors, " | "), time.Time{})
}

func shouldReopenPerRange(cfg config.Config) bool {
	mode, err := cfg.Serial.ConnectionMode()
	return err != nil || mode == config.ConnectionModeRTU
}

func (s *Service) readPlanForGroup(group registers.PollGroup, cfg config.Config) []registers.ReadRange {
	inverterType, err := cfg.Device.NormalizedInverterType()
	if err != nil {
		return nil
	}
	if group == registers.GroupFast {
		return registers.BuildCriticalFastReadPlanForInverterType(inverterType)
	}
	return registers.BuildReadPlanForInverterType(group, inverterType)
}

func (s *Service) readHoldingWithRetryLocked(client gomodbus.Client, cfg config.Config, address, count uint16) ([]byte, error) {
	payload, err := client.ReadHoldingRegisters(address, count)
	if err == nil {
		return payload, nil
	}

	time.Sleep(100 * time.Millisecond)
	s.closeLocked()

	reconnectedClient, reconnectErr := s.ensureClientLocked(cfg)
	if reconnectErr != nil {
		return nil, fmt.Errorf("%v; reconnect failed: %w", err, reconnectErr)
	}

	payload, retryErr := reconnectedClient.ReadHoldingRegisters(address, count)
	if retryErr != nil {
		return nil, retryErr
	}

	return payload, nil
}

func (s *Service) verifyWriteLocked(cfg config.Config, reg registers.Register, expected uint16) (bool, error) {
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

func (s *Service) ensureClientLocked(cfg config.Config) (gomodbus.Client, error) {
	key := serialKey(cfg)
	if s.client != nil && s.key == key {
		return s.client, nil
	}

	s.closeLocked()

	client, handler, err := OpenClient(cfg)
	if err != nil {
		return nil, err
	}
	s.handler = handler
	s.client = client
	s.key = key
	return s.client, nil
}

func OpenClient(cfg config.Config) (gomodbus.Client, interface{ Close() error }, error) {
	mode, err := cfg.Serial.ConnectionMode()
	if err != nil {
		return nil, nil, err
	}

	switch mode {
	case config.ConnectionModeRTU:
		handler := gomodbus.NewRTUClientHandler(cfg.Serial.Port)
		handler.BaudRate = cfg.Serial.BaudRate
		handler.DataBits = cfg.Serial.DataBits
		handler.Parity = strings.ToUpper(strings.TrimSpace(cfg.Serial.Parity))
		handler.StopBits = cfg.Serial.StopBits
		handler.Timeout = cfg.Serial.Timeout.Duration
		handler.SlaveId = cfg.Device.SlaveID
		if err := handler.Connect(); err != nil {
			return nil, nil, fmt.Errorf("connect serial %s: %w", cfg.Serial.Port, err)
		}
		return gomodbus.NewClient(handler), handler, nil
	case config.ConnectionModeRTUOverTCP:
		address, _ := config.TCPAddress(cfg.Serial.Port)
		handler := newRTUOverTCPClientHandler(address, cfg.Device.SlaveID, cfg.Serial.Timeout.Duration)
		if err := handler.Connect(); err != nil {
			return nil, nil, fmt.Errorf("connect rtu-over-tcp %s: %w", address, err)
		}
		return gomodbus.NewClient(handler), handler, nil
	case config.ConnectionModeModbusTCP:
		address, _ := config.TCPAddress(cfg.Serial.Port)
		handler := gomodbus.NewTCPClientHandler(address)
		handler.Timeout = cfg.Serial.Timeout.Duration
		handler.SlaveId = cfg.Device.SlaveID
		if err := handler.Connect(); err != nil {
			return nil, nil, fmt.Errorf("connect modbus-tcp %s: %w", address, err)
		}
		return gomodbus.NewClient(handler), handler, nil
	default:
		return nil, nil, fmt.Errorf("unsupported serial connection mode %q", mode)
	}
}

func (s *Service) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
}

func (s *Service) closeLocked() {
	if s.handler != nil {
		_ = s.handler.Close()
	}
	s.handler = nil
	s.client = nil
	s.key = ""
}

func serialKey(cfg config.Config) string {
	mode, _ := cfg.Serial.ConnectionMode()
	return fmt.Sprintf("%s|%s|%d|%d|%d|%s|%d|%s",
		cfg.Serial.Port,
		mode,
		cfg.Serial.BaudRate,
		cfg.Serial.DataBits,
		cfg.Serial.StopBits,
		strings.ToUpper(strings.TrimSpace(cfg.Serial.Parity)),
		cfg.Device.SlaveID,
		cfg.Serial.Timeout.Duration.String(),
	)
}
