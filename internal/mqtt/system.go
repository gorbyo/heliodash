// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package mqtt

import (
	"encoding/json"
	"strings"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/metrics"
	"github.com/gorbyo/heliodash/internal/registers"
)

// systemSensor is a metric of the system view published to Home Assistant.
type systemSensor struct {
	metric      string
	name        string
	deviceClass string
	stateClass  string
	icon        string
	// runtime marks a battery runtime estimate. It is published whenever
	// the battery's usable energy is known, with one device too, and as
	// "None" (unknown in Home Assistant) while the estimate cannot be told,
	// so the entity does not come and go.
	runtime bool
}

// systemSensors are the metrics of the "HelioDash System" device: the totals
// an installation of several devices needs in Home Assistant, such as for
// its energy dashboard. The daily counters reset at midnight, which
// total_increasing takes as a new cycle.
var systemSensors = []systemSensor{
	{"pv_power", "PV power", "power", "measurement", "mdi:solar-power", false},
	{"grid_power", "Grid power", "power", "measurement", "mdi:transmission-tower", false},
	{"load_power", "Load power", "power", "measurement", "mdi:home-lightning-bolt", false},
	{"battery_power", "Battery power", "power", "measurement", "mdi:battery-charging", false},
	{"battery_soc", "Battery state of charge", "battery", "measurement", "", false},
	{"pv_energy_today", "PV energy today", "energy", "total_increasing", "mdi:solar-power", false},
	{"grid_import_energy_today", "Grid import today", "energy", "total_increasing", "mdi:transmission-tower-import", false},
	{"grid_export_energy_today", "Grid export today", "energy", "total_increasing", "mdi:transmission-tower-export", false},
	{"load_energy_today", "Load energy today", "energy", "total_increasing", "mdi:home-lightning-bolt", false},
	{"pv_energy_total", "PV energy total", "energy", "total_increasing", "mdi:solar-power", false},
	{"grid_import_energy_total", "Grid import total", "energy", "total_increasing", "mdi:transmission-tower-import", false},
	{"grid_export_energy_total", "Grid export total", "energy", "total_increasing", "mdi:transmission-tower-export", false},
	{"load_energy_total", "Load energy total", "energy", "total_increasing", "mdi:home-lightning-bolt", false},
	{"battery_charge_energy_total", "Battery charge total", "energy", "total_increasing", "mdi:battery-arrow-up", false},
	{"battery_discharge_energy_total", "Battery discharge total", "energy", "total_increasing", "mdi:battery-arrow-down", false},
	{"battery_remaining_capacity", "Battery remaining capacity", "", "measurement", "mdi:battery-50", false},
	{"battery_usable_energy", "Battery usable energy", "energy_storage", "measurement", "mdi:battery-high", true},
	{"battery_runtime", "Battery runtime", "duration", "measurement", "mdi:battery-clock", true},
	{"battery_time_to_full", "Battery time to full", "duration", "measurement", "mdi:battery-charging-high", true},
	// The costs restart each day and month, which no state class of a
	// monetary sensor allows for, so they keep no long-term statistics.
	{"tariff_zone", "Tariff zone", "enum", "", "mdi:clock-time-eight-outline", false},
	{"grid_cost_today", "Grid cost today", "monetary", "", "mdi:cash", false},
	{"grid_cost_month", "Grid cost this month", "monetary", "", "mdi:cash-multiple", false},
	{"grid_available", "Grid available", "enum", "", "mdi:transmission-tower", false},
	{"grid_changed", "Grid changed", "timestamp", "", "mdi:clock-outline", false},
	{"outage_scheduled", "Planned outage", "enum", "", "mdi:transmission-tower-off", false},
	{"outage_start", "Planned outage start", "timestamp", "", "mdi:calendar-clock", false},
	{"outage_end", "Planned outage end", "timestamp", "", "mdi:calendar-check", false},
	{"weather_warning", "Weather warning", "", "", "mdi:weather-lightning-rainy", false},
}

// tariffSensors come from the tariff, which is the installation's however
// many devices it has, so they are published with one device too.
var tariffSensors = map[string]bool{
	"tariff_zone": true, "grid_cost_today": true, "grid_cost_month": true,
	"outage_scheduled": true, "outage_start": true, "outage_end": true, "weather_warning": true,
	"grid_available": true, "grid_changed": true,
}

// countedSensors are the system sensors the ampere-hour counter gives, which
// it publishes with one device too.
var countedSensors = map[string]bool{"battery_soc": true, "battery_remaining_capacity": true}

// enumOptions are the states of the enum sensors.
var enumOptions = map[string][]string{"tariff_zone": {"day", "night"}, "outage_scheduled": {"on", "off"}, "grid_available": {"on", "off"}}

// noValue is the state that Home Assistant takes for unknown.
const noValue = "None"

// systemValues returns the system view's values of the systemSensors, in
// their order. The system device carries the system view only with two
// devices or more, as with one it would repeat that device; the battery
// runtime estimates it carries with one device too.
func (s *Service) systemValues(cfg config.Config) []registers.DecodedValue {
	if len(cfg.Devices) == 0 {
		return nil
	}
	byMetric := map[string]registers.DecodedValue{}
	for _, value := range s.provider.SystemTelemetry() {
		byMetric[value.Canonical] = value
	}
	_, hasRuntime := byMetric[metrics.BatteryUsableEnergy]
	_, hasSchedule := byMetric[metrics.OutageScheduled]
	out := make([]registers.DecodedValue, 0, len(systemSensors))
	for _, sensor := range systemSensors {
		value, ok := byMetric[sensor.metric]
		switch {
		case sensor.runtime:
			if !hasRuntime {
				continue
			}
			if !ok {
				value = registers.DecodedValue{ID: sensor.metric, Canonical: sensor.metric, Rendered: noValue}
			}
		case (sensor.metric == metrics.OutageStart || sensor.metric == metrics.OutageEnd) && hasSchedule:
			// Without an outage ahead, unknown rather than gone.
			if !ok {
				value = registers.DecodedValue{ID: sensor.metric, Canonical: sensor.metric, Rendered: noValue}
			}
		case !ok:
			continue
		case len(cfg.Devices) < 2 && !tariffSensors[sensor.metric] && !(cfg.System.CounterEnabled() && countedSensors[sensor.metric]):
			continue
		}
		out = append(out, value)
	}
	return out
}

// systemDiscoveryKey names the system metrics that have values, so that
// discovery is published again when one appears or goes away.
func (s *Service) systemDiscoveryKey(cfg config.Config) string {
	values := s.systemValues(cfg)
	ids := make([]string, len(values))
	for i, value := range values {
		ids[i] = value.Canonical
	}
	return strings.Join(ids, ",")
}

// publishSystemDiscovery publishes an entity of the "HelioDash System" device
// for each system metric that has a value and adds its topic to published.
func (s *Service) publishSystemDiscovery(cfg config.Config, published map[string]struct{}) error {
	values := map[string]registers.DecodedValue{}
	for _, value := range s.systemValues(cfg) {
		values[value.Canonical] = value
	}
	device := s.systemDevice()
	prefix := cfg.SystemTopicPrefix()
	for _, sensor := range systemSensors {
		value, ok := values[sensor.metric]
		if !ok {
			continue
		}
		spec, _ := metrics.Lookup(sensor.metric)
		// A metric without a fixed unit, such as a cost, carries its own.
		unit := spec.Unit
		if unit == "" {
			unit = value.Unit
		}
		objectID := systemObjectID(sensor.name)
		payload := map[string]any{
			"name":               sensor.name,
			"unique_id":          config.SystemDeviceID + "_" + sensor.metric,
			"object_id":          objectID,
			"default_entity_id":  "sensor." + objectID,
			"state_topic":        stateTopic(prefix, sensor.metric),
			"availability_topic": availabilityTopic(cfg),
			"device":             device,
		}
		if sensor.deviceClass != "" {
			payload["device_class"] = sensor.deviceClass
		}
		if sensor.stateClass != "" {
			payload["state_class"] = sensor.stateClass
		}
		if unit != "" {
			payload["unit_of_measurement"] = unit
		}
		if sensor.deviceClass == "enum" {
			payload["options"] = enumOptions[sensor.metric]
		}
		if sensor.icon != "" {
			payload["icon"] = sensor.icon
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		topic := discoveryTopic(cfg, "sensor", config.SystemDeviceID, sensor.metric)
		if err := s.publish(cfg, topic, string(body), true); err != nil {
			return err
		}
		published[topic] = struct{}{}
	}
	return nil
}

// systemDevice is the "HelioDash System" device in Home Assistant.
func (s *Service) systemDevice() map[string]any {
	return map[string]any{
		"identifiers":  []string{config.SystemDeviceID},
		"name":         "HelioDash System",
		"manufacturer": "HelioDash",
		"model":        "System view",
		"sw_version":   s.build.Version,
	}
}

// systemObjectID is the entity ID, without its domain, that Home Assistant
// gives a system sensor, such as solargo_system_pv_power for "PV power". It
// is set in discovery because Home Assistant would otherwise derive it from
// the device name, which changed from SolarGo System to HelioDash System:
// the panel's dashboard YAML names these entities, and every installation,
// new or old, has the same ones. Older Home Assistant reads object_id,
// newer default_entity_id; an entity that exists keeps its ID either way.
func systemObjectID(name string) string {
	var b strings.Builder
	b.WriteString(config.SystemDeviceID)
	pending := true
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if pending {
				b.WriteByte('_')
				pending = false
			}
			b.WriteRune(r)
			continue
		}
		pending = true
	}
	return b.String()
}

// publishSystemTelemetry publishes the changed values of the system view.
func (s *Service) publishSystemTelemetry(cfg config.Config) error {
	prefix := cfg.SystemTopicPrefix()
	for _, value := range s.systemValues(cfg) {
		topic := stateTopic(prefix, value.Canonical)
		if last, ok := s.getLastPublished(topic); ok && last == value.Rendered {
			continue
		}
		if err := s.publish(cfg, topic, value.Rendered, cfg.MQTT.Retain); err != nil {
			return err
		}
		s.setLastPublished(topic, value.Rendered)
	}
	return nil
}
