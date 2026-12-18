package mqtt

import (
	"encoding/json"
	"strings"

	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/metrics"
	"github.com/gorbyo/solargo/internal/registers"
)

// systemSensor is a metric of the system view published to Home Assistant.
type systemSensor struct {
	metric      string
	name        string
	deviceClass string
	stateClass  string
	icon        string
}

// systemSensors are the metrics of the "SolarGo System" device: the totals
// an installation of several devices needs in Home Assistant, such as for
// its energy dashboard. The daily counters reset at midnight, which
// total_increasing takes as a new cycle.
var systemSensors = []systemSensor{
	{"pv_power", "PV power", "power", "measurement", "mdi:solar-power"},
	{"grid_power", "Grid power", "power", "measurement", "mdi:transmission-tower"},
	{"load_power", "Load power", "power", "measurement", "mdi:home-lightning-bolt"},
	{"battery_power", "Battery power", "power", "measurement", "mdi:battery-charging"},
	{"battery_soc", "Battery state of charge", "battery", "measurement", ""},
	{"pv_energy_today", "PV energy today", "energy", "total_increasing", "mdi:solar-power"},
	{"grid_import_energy_today", "Grid import today", "energy", "total_increasing", "mdi:transmission-tower-import"},
	{"grid_export_energy_today", "Grid export today", "energy", "total_increasing", "mdi:transmission-tower-export"},
	{"load_energy_today", "Load energy today", "energy", "total_increasing", "mdi:home-lightning-bolt"},
	{"pv_energy_total", "PV energy total", "energy", "total_increasing", "mdi:solar-power"},
	{"grid_import_energy_total", "Grid import total", "energy", "total_increasing", "mdi:transmission-tower-import"},
	{"grid_export_energy_total", "Grid export total", "energy", "total_increasing", "mdi:transmission-tower-export"},
	{"load_energy_total", "Load energy total", "energy", "total_increasing", "mdi:home-lightning-bolt"},
	{"battery_charge_energy_total", "Battery charge total", "energy", "total_increasing", "mdi:battery-arrow-up"},
	{"battery_discharge_energy_total", "Battery discharge total", "energy", "total_increasing", "mdi:battery-arrow-down"},
}

// systemValues returns the system view's values of the systemSensors, in
// their order. The system device exists only with two devices or more: with
// one it would repeat that device.
func (s *Service) systemValues(cfg config.Config) []registers.DecodedValue {
	if len(cfg.Devices) < 2 {
		return nil
	}
	byMetric := map[string]registers.DecodedValue{}
	for _, value := range s.provider.SystemTelemetry() {
		byMetric[value.Canonical] = value
	}
	out := make([]registers.DecodedValue, 0, len(systemSensors))
	for _, sensor := range systemSensors {
		if value, ok := byMetric[sensor.metric]; ok {
			out = append(out, value)
		}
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

// publishSystemDiscovery publishes an entity of the "SolarGo System" device
// for each system metric that has a value and adds its topic to published.
func (s *Service) publishSystemDiscovery(cfg config.Config, published map[string]struct{}) error {
	has := map[string]bool{}
	for _, value := range s.systemValues(cfg) {
		has[value.Canonical] = true
	}
	device := map[string]any{
		"identifiers":  []string{config.SystemDeviceID},
		"name":         "SolarGo System",
		"manufacturer": "SolarGo",
		"model":        "System view",
		"sw_version":   s.build.Version,
	}
	prefix := cfg.SystemTopicPrefix()
	for _, sensor := range systemSensors {
		if !has[sensor.metric] {
			continue
		}
		spec, _ := metrics.Lookup(sensor.metric)
		payload := map[string]any{
			"name":                sensor.name,
			"unique_id":           config.SystemDeviceID + "_" + sensor.metric,
			"state_topic":         stateTopic(prefix, sensor.metric),
			"availability_topic":  availabilityTopic(cfg),
			"device_class":        sensor.deviceClass,
			"state_class":         sensor.stateClass,
			"unit_of_measurement": spec.Unit,
			"device":              device,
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
