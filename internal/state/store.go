package state

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorbyo/solargo/internal/registers"
)

type ServiceStatus struct {
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Connected   bool      `json:"connected"`
	LastError   string    `json:"lastError,omitempty"`
	LastSuccess time.Time `json:"lastSuccess,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Snapshot struct {
	Services  map[string]ServiceStatus `json:"services"`
	Telemetry []registers.DecodedValue `json:"telemetry"`
}

type switchEvent struct {
	At        time.Time
	SOC       float64
	UpdatedAt time.Time
}

type Store struct {
	mu             sync.RWMutex
	services       map[string]ServiceStatus
	values         map[string]registers.DecodedValue
	lastSwitchGrid switchEvent
	lastSwitchBatt switchEvent
}

func New() *Store {
	return &Store{
		services: make(map[string]ServiceStatus),
		values:   make(map[string]registers.DecodedValue),
	}
}

func (s *Store) SetServiceStatus(name, status string, connected bool, lastError string, lastSuccess time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	existing := s.services[name]
	if lastSuccess.IsZero() {
		lastSuccess = existing.LastSuccess
	}

	s.services[name] = ServiceStatus{
		Name:        name,
		Status:      status,
		Connected:   connected,
		LastError:   lastError,
		LastSuccess: lastSuccess,
		UpdatedAt:   time.Now().UTC(),
	}
}

func (s *Store) UpsertTelemetry(values []registers.DecodedValue) {
	s.mu.Lock()
	defer s.mu.Unlock()

	previousMachineState := s.values["machine_state"].Rendered
	for _, value := range values {
		s.values[value.ID] = value
	}

	currentMachineState := s.values["machine_state"].Rendered
	if previousMachineState == "" || currentMachineState == "" || currentMachineState == previousMachineState {
		return
	}

	event := s.switchEventLocked(values, s.values["machine_state"])
	switch currentMachineState {
	case "AC Power Operation":
		s.lastSwitchGrid = event
	case "Inverter Operation":
		s.lastSwitchBatt = event
	}
}

// Value returns the first telemetry value with the given ID, in snapshot
// order.
func (s Snapshot) Value(id string) (registers.DecodedValue, bool) {
	for _, value := range s.Telemetry {
		if value.ID == id {
			return value, true
		}
	}
	return registers.DecodedValue{}, false
}

func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	services := make(map[string]ServiceStatus, len(s.services))
	for key, value := range s.services {
		services[key] = value
	}

	telemetry := make([]registers.DecodedValue, 0, len(s.values))
	for _, value := range s.values {
		telemetry = append(telemetry, value)
	}

	telemetry = append(telemetry, derivedTelemetry(telemetry, s.lastSwitchGrid, s.lastSwitchBatt)...)

	sort.Slice(telemetry, func(i, j int) bool {
		if telemetry[i].Group == telemetry[j].Group {
			return telemetry[i].Address < telemetry[j].Address
		}
		return telemetry[i].Group < telemetry[j].Group
	})

	return Snapshot{
		Services:  services,
		Telemetry: telemetry,
	}
}

func derivedTelemetry(values []registers.DecodedValue, lastSwitchGrid, lastSwitchBatt switchEvent) []registers.DecodedValue {
	index := make(map[string]registers.DecodedValue, len(values))
	for _, value := range values {
		index[value.ID] = value
	}

	derived := make([]registers.DecodedValue, 0, 8)

	produced, okProduction := numericValue(index["total_production"])
	imported, okImport := numericValue(index["total_energy_import"])
	consumed, okConsumed := numericValue(index["total_load_consumption"])
	exported, okExport := numericValue(index["total_energy_export"])
	if okProduction && okImport && okConsumed && okExport && produced+imported > 0 {
		updatedAt := newestUpdatedAt(
			index["total_production"],
			index["total_energy_import"],
			index["total_load_consumption"],
			index["total_energy_export"],
		)
		energyInput := produced + imported
		energyOutput := consumed + exported
		losses := roundFloat(energyInput-energyOutput, 1)
		efficiency := roundFloat((energyOutput/energyInput)*100, 1)

		derived = append(derived,
			registers.DecodedValue{
				ID:          "system_energy_losses_total",
				Name:        "System Energy Losses Total",
				Address:     0xFFF0,
				Group:       registers.GroupSlow,
				Component:   "sensor",
				Entity:      "diagnostic",
				Unit:        "kWh",
				DeviceClass: "energy",
				StateClass:  "total_increasing",
				Icon:        "mdi:transmission-tower-off",
				Value:       losses,
				Rendered:    strconv.FormatFloat(losses, 'f', 1, 64),
				UpdatedAt:   updatedAt,
			},
			registers.DecodedValue{
				ID:        "system_energy_efficiency_total",
				Name:      "System Energy Efficiency Total",
				Address:   0xFFF1,
				Group:     registers.GroupSlow,
				Component: "sensor",
				Entity:    "diagnostic",
				Unit:      "%",
				Icon:      "mdi:percent-outline",
				Value:     efficiency,
				Rendered:  strconv.FormatFloat(efficiency, 'f', 1, 64),
				UpdatedAt: updatedAt,
			},
		)
	}

	derived = append(derived, threePhasePowerTelemetry(index)...)
	derived = append(derived, batteryEnergyTelemetry(index)...)

	derived = append(derived, switchTelemetry(
		"last_switch_to_grid_at",
		"Last Switch To Grid At",
		0xFFF2,
		"mdi:transmission-tower-import",
		lastSwitchGrid,
	)...)
	derived = append(derived, switchSOCTelemetry(
		"last_switch_to_grid_soc",
		"Last Switch To Grid SOC",
		0xFFF3,
		"mdi:battery-arrow-down",
		lastSwitchGrid,
	)...)
	derived = append(derived, switchTelemetry(
		"last_switch_to_battery_at",
		"Last Switch To Battery At",
		0xFFF4,
		"mdi:battery-arrow-up",
		lastSwitchBatt,
	)...)
	derived = append(derived, switchSOCTelemetry(
		"last_switch_to_battery_soc",
		"Last Switch To Battery SOC",
		0xFFF5,
		"mdi:battery-heart-variant",
		lastSwitchBatt,
	)...)
	for index := range derived {
		derived[index].Synthetic = true
	}

	return derived
}

func threePhasePowerTelemetry(index map[string]registers.DecodedValue) []registers.DecodedValue {
	derived := make([]registers.DecodedValue, 0, 2)
	derived = append(derived, phasePowerSumTelemetry(
		"pv_power",
		"PV Power",
		0xFFFA,
		"mdi:white-balance-sunny",
		index,
		"pv1_power",
		"pv2_power",
	)...)
	derived = append(derived, phasePowerSumTelemetry(
		"load_power",
		"Load Power",
		0xFFF8,
		"mdi:home-lightning-bolt-outline",
		index,
		"load_power_phase_a",
		"load_power_phase_b",
		"load_power_phase_c",
	)...)
	derived = append(derived, phasePowerSumTelemetry(
		"grid_power",
		"Grid Power",
		0xFFF9,
		"mdi:transmission-tower",
		index,
		"grid_power_phase_a",
		"grid_power_phase_b",
		"grid_power_phase_c",
	)...)
	return derived
}

func phasePowerSumTelemetry(id, name string, address uint16, icon string, index map[string]registers.DecodedValue, phaseIDs ...string) []registers.DecodedValue {
	total := 0.0
	found := false
	var updatedAt time.Time
	for _, phaseID := range phaseIDs {
		phase, ok := index[phaseID]
		if !ok {
			continue
		}
		value, ok := numericValue(phase)
		if !ok {
			continue
		}
		total += value
		found = true
		if phase.UpdatedAt.After(updatedAt) {
			updatedAt = phase.UpdatedAt
		}
	}
	if !found {
		return nil
	}

	rounded := int64(math.Round(total))
	return []registers.DecodedValue{{
		ID:          id,
		Name:        name,
		Address:     address,
		Group:       registers.GroupFast,
		Component:   "sensor",
		Entity:      "diagnostic",
		Unit:        "W",
		DeviceClass: "power",
		StateClass:  "measurement",
		Icon:        icon,
		Raw:         rounded,
		Value:       rounded,
		Rendered:    strconv.FormatInt(rounded, 10),
		UpdatedAt:   updatedAt,
	}}
}

func batteryEnergyTelemetry(index map[string]registers.DecodedValue) []registers.DecodedValue {
	nominalVoltage, ok := nominalBatteryVoltage(index["battery_type"])
	if !ok {
		return nil
	}

	chargedAh, okCharge := numericValue(index["total_battery_charge_ah"])
	dischargedAh, okDischarge := numericValue(index["total_battery_discharge_ah"])
	if !okCharge && !okDischarge {
		return nil
	}

	derived := make([]registers.DecodedValue, 0, 2)
	if okCharge {
		derived = append(derived, batteryEnergyValue(
			"battery_charge_energy_total_estimate",
			"Battery Charge Energy Total Estimate",
			0xFFF6,
			"mdi:battery-plus",
			chargedAh,
			nominalVoltage,
			index["total_battery_charge_ah"].UpdatedAt,
		))
	}
	if okDischarge {
		derived = append(derived, batteryEnergyValue(
			"battery_discharge_energy_total_estimate",
			"Battery Discharge Energy Total Estimate",
			0xFFF7,
			"mdi:battery-minus",
			dischargedAh,
			nominalVoltage,
			index["total_battery_discharge_ah"].UpdatedAt,
		))
	}

	return derived
}

func batteryEnergyValue(id, name string, address uint16, icon string, ampHours, nominalVoltage float64, updatedAt time.Time) registers.DecodedValue {
	kwh := roundFloat((ampHours*nominalVoltage)/1000, 1)
	return registers.DecodedValue{
		ID:          id,
		Name:        name,
		Address:     address,
		Group:       registers.GroupSlow,
		Component:   "sensor",
		Entity:      "diagnostic",
		Unit:        "kWh",
		DeviceClass: "energy",
		StateClass:  "total_increasing",
		Icon:        icon,
		Value:       kwh,
		Rendered:    strconv.FormatFloat(kwh, 'f', 1, 64),
		UpdatedAt:   updatedAt,
	}
}

func nominalBatteryVoltage(value registers.DecodedValue) (float64, bool) {
	label := value.Rendered
	if label == "" {
		if text, ok := value.Value.(string); ok {
			label = text
		}
	}

	fields := strings.Fields(label)
	if len(fields) < 2 {
		return 0, false
	}

	cellToken := fields[len(fields)-1]
	if !strings.HasPrefix(cellToken, "x") {
		return 0, false
	}
	cells, err := strconv.Atoi(strings.TrimPrefix(cellToken, "x"))
	if err != nil || cells <= 0 {
		return 0, false
	}

	switch {
	case strings.HasPrefix(label, "LFP "):
		return float64(cells) * 3.2, true
	case strings.HasPrefix(label, "Ternary Li "):
		return float64(cells) * 3.7, true
	default:
		return 0, false
	}
}

func (s *Store) switchEventLocked(values []registers.DecodedValue, machineState registers.DecodedValue) switchEvent {
	soc, _ := numericValue(s.values["battery_soc"])
	for _, value := range values {
		if value.ID != "battery_soc" {
			continue
		}
		if parsed, ok := numericValue(value); ok {
			soc = parsed
		}
		break
	}

	updatedAt := newestUpdatedAt(machineState, s.values["battery_soc"])
	if updatedAt.IsZero() {
		updatedAt = machineState.UpdatedAt
	}

	return switchEvent{
		At:        machineState.UpdatedAt,
		SOC:       soc,
		UpdatedAt: updatedAt,
	}
}

func switchTelemetry(id, name string, address uint16, icon string, event switchEvent) []registers.DecodedValue {
	if event.At.IsZero() {
		return nil
	}

	rendered := event.At.Format(time.RFC3339)
	return []registers.DecodedValue{{
		ID:          id,
		Name:        name,
		Address:     address,
		Group:       registers.GroupSlow,
		Component:   "sensor",
		Entity:      "diagnostic",
		DeviceClass: "timestamp",
		Icon:        icon,
		Value:       rendered,
		Rendered:    rendered,
		UpdatedAt:   event.UpdatedAt,
	}}
}

func switchSOCTelemetry(id, name string, address uint16, icon string, event switchEvent) []registers.DecodedValue {
	if event.At.IsZero() {
		return nil
	}

	soc := roundFloat(event.SOC, 0)
	return []registers.DecodedValue{{
		ID:          id,
		Name:        name,
		Address:     address,
		Group:       registers.GroupSlow,
		Component:   "sensor",
		Entity:      "diagnostic",
		Unit:        "%",
		DeviceClass: "battery",
		Icon:        icon,
		Value:       soc,
		Rendered:    strconv.FormatFloat(soc, 'f', 0, 64),
		UpdatedAt:   event.UpdatedAt,
	}}
}

func numericValue(value registers.DecodedValue) (float64, bool) {
	switch typed := value.Value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case string:
		parsed, err := strconv.ParseFloat(typed, 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func newestUpdatedAt(values ...registers.DecodedValue) time.Time {
	var newest time.Time
	for _, value := range values {
		if value.UpdatedAt.After(newest) {
			newest = value.UpdatedAt
		}
	}
	return newest
}

func roundFloat(value float64, precision int) float64 {
	if precision < 0 {
		return value
	}
	factor := math.Pow10(precision)
	return math.Round(value*factor) / factor
}
