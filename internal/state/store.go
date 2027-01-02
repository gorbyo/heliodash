// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

// Package state holds the runtime state shared by the services: the status of
// each service and the latest device telemetry, plus synthetic values computed
// from it.
package state

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

type ServiceStatus struct {
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Connected   bool      `json:"connected"`
	LastError   string    `json:"lastError,omitempty"`
	LastSuccess time.Time `json:"lastSuccess"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Snapshot struct {
	Services  map[string]ServiceStatus `json:"services"`
	Telemetry []registers.DecodedValue `json:"telemetry"`
	// Absent holds the IDs of the optional points the device does not have,
	// sorted.
	Absent []string `json:"-"`
}

type Store struct {
	mu       sync.RWMutex
	services map[string]ServiceStatus
	values   map[string]registers.DecodedValue
	deriver  metrics.Deriver
	// measured holds the IDs of the catalog's non-synthetic points once
	// SetCatalog was called; other values are not accepted.
	measured map[string]struct{}
	// order holds the place of each point in the catalog, from 1.
	order map[string]int
	// absent holds the IDs of the optional points the device refused.
	absent map[string]struct{}
}

func New() *Store {
	return &Store{
		services: make(map[string]ServiceStatus),
		values:   make(map[string]registers.DecodedValue),
	}
}

// SetDeriver sets the deriver that computes synthetic telemetry, usually from
// driver.NewDeriver. A nil deriver turns synthetic values off.
func (s *Store) SetDeriver(deriver metrics.Deriver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deriver = deriver
	if deriver != nil {
		deriver.Observe(s.values)
	}
}

// SetCatalog prepares the store for a new device catalog: it drops all
// telemetry, accepts from then on only values of the catalog's measured
// points, and installs deriver as SetDeriver does. Values of a poll that
// started with the previous catalog are thereby ignored.
func (s *Store) SetCatalog(catalog []registers.Register, deriver metrics.Deriver) {
	measured := make(map[string]struct{}, len(catalog))
	order := make(map[string]int, len(catalog))
	for i, reg := range catalog {
		order[reg.ID] = i + 1
		if !reg.Synthetic {
			measured[reg.ID] = struct{}{}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.values = make(map[string]registers.DecodedValue)
	s.measured = measured
	s.order = order
	s.absent = nil
	s.deriver = deriver
	if deriver != nil {
		deriver.Observe(s.values)
	}
}

// SetAbsent records whether the device lacks the optional points ids.
func (s *Store) SetAbsent(ids []string, absent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		if !absent {
			delete(s.absent, id)
			continue
		}
		if s.absent == nil {
			s.absent = make(map[string]struct{})
		}
		s.absent[id] = struct{}{}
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

// impossibleKeep is how long the last good value stands in for impossible
// ones. After it the point has no value: an old one must not pass for new.
const impossibleKeep = 2 * time.Minute

// UpsertTelemetry takes new values in, except those no device can measure,
// which it returns.
func (s *Store) UpsertTelemetry(values []registers.DecodedValue) (impossible []registers.DecodedValue) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, value := range values {
		if s.measured != nil {
			if _, ok := s.measured[value.ID]; !ok {
				continue
			}
		}
		if number, ok := value.Float(); ok && value.Canonical != "" && !metrics.Possible(value.Canonical, number) {
			impossible = append(impossible, value)
			if last, ok := s.values[value.ID]; ok && value.UpdatedAt.Sub(last.UpdatedAt) > impossibleKeep {
				delete(s.values, value.ID)
			}
			continue
		}
		s.values[value.ID] = value
	}
	if s.deriver != nil {
		s.deriver.Observe(s.values)
	}
	return impossible
}

// Value returns the first telemetry value with the given point ID, in
// snapshot order.
func (s Snapshot) Value(id string) (registers.DecodedValue, bool) {
	for _, value := range s.Telemetry {
		if value.ID == id {
			return value, true
		}
	}
	return registers.DecodedValue{}, false
}

// Canonical returns the telemetry value of a canonical metric, whatever point
// ID the driver gives it.
func (s Snapshot) Canonical(metric string) (registers.DecodedValue, bool) {
	for _, value := range s.Telemetry {
		if value.Canonical == metric {
			return value, true
		}
	}
	return registers.DecodedValue{}, false
}

func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	services := make(map[string]ServiceStatus, len(s.services))
	maps.Copy(services, s.services)

	telemetry := make([]registers.DecodedValue, 0, len(s.values))
	for _, value := range s.values {
		telemetry = append(telemetry, value)
	}

	if s.deriver != nil {
		derived := s.deriver.Derive(s.values)
		for index := range derived {
			derived[index].Synthetic = true
		}
		telemetry = append(telemetry, derived...)
	}

	// Points may share an address, as the bits of a register do and as all
	// points without one. The catalog's order then keeps them from changing
	// places between snapshots.
	slices.SortFunc(telemetry, func(a, b registers.DecodedValue) int {
		return cmp.Or(
			cmp.Compare(a.Group, b.Group),
			cmp.Compare(a.Address, b.Address),
			cmp.Compare(s.order[a.ID], s.order[b.ID]),
			cmp.Compare(a.ID, b.ID),
		)
	})

	return Snapshot{
		Services:  services,
		Telemetry: telemetry,
		Absent:    slices.Sorted(maps.Keys(s.absent)),
	}
}
