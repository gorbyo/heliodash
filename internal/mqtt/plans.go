// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package mqtt

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gorbyo/heliodash/internal/config"
)

// planEntity is a Home Assistant control of a plan that starts storm
// charge by itself: at night or before an outage. They let an automation,
// such as one on a solar forecast, turn the plans on and off and set their
// targets.
type planEntity struct {
	component string
	objectID  string
	name      string
	icon      string
	// night marks the night plan's; the others are the before-outage plan's.
	night bool
	// unit, min and max describe a number.
	unit     string
	min, max float64
	// get returns the plan's value; parse a command's change.
	get   func(config.StormChargeConfig) string
	parse func(string) (func(*config.StormChargeConfig), error)
}

var planEntities = []planEntity{
	{
		component: "switch", objectID: "night_charge", name: "Night Charge", icon: "mdi:weather-night", night: true,
		get:   func(s config.StormChargeConfig) string { return onOff(s.Night.Enabled) },
		parse: switchParser(func(s *config.StormChargeConfig, on bool) { s.Night.Enabled = on }),
	},
	{
		component: "number", objectID: "night_charge_target_soc", name: "Night Charge Target SOC", icon: "mdi:battery-charging-high", night: true,
		unit: "%", min: 50, max: 100,
		get:   func(s config.StormChargeConfig) string { target, _ := s.NightTarget(); return strconv.Itoa(target) },
		parse: numberParser(50, 100, func(s *config.StormChargeConfig, v float64) { s.Night.TargetSOC = int(v) }),
	},
	{
		component: "number", objectID: "night_charge_max_current", name: "Night Charge Maximum Current", icon: "mdi:current-dc", night: true,
		unit: "A", min: 1, max: 120,
		get:   func(s config.StormChargeConfig) string { _, current := s.NightTarget(); return formatAmps(current) },
		parse: numberParser(1, 120, func(s *config.StormChargeConfig, v float64) { s.Night.MaxCurrentA = v }),
	},
	{
		component: "switch", objectID: "outage_charge", name: "Charge Before Outage", icon: "mdi:transmission-tower-off",
		get:   func(s config.StormChargeConfig) string { return onOff(s.BeforeOutage.Enabled) },
		parse: switchParser(func(s *config.StormChargeConfig, on bool) { s.BeforeOutage.Enabled = on }),
	},
	{
		component: "number", objectID: "outage_charge_target_soc", name: "Charge Before Outage Target SOC", icon: "mdi:battery-charging-100",
		unit: "%", min: 50, max: 100,
		get: func(s config.StormChargeConfig) string {
			target, _ := s.BeforeOutageTarget()
			return strconv.Itoa(target)
		},
		parse: numberParser(50, 100, func(s *config.StormChargeConfig, v float64) { s.BeforeOutage.TargetSOC = int(v) }),
	},
	{
		component: "number", objectID: "outage_charge_max_current", name: "Charge Before Outage Maximum Current", icon: "mdi:current-dc",
		unit: "A", min: 1, max: 120,
		get: func(s config.StormChargeConfig) string {
			_, current := s.BeforeOutageTarget()
			return formatAmps(current)
		},
		parse: numberParser(1, 120, func(s *config.StormChargeConfig, v float64) { s.BeforeOutage.MaxCurrentA = v }),
	},
}

// chargePlans reports which plans can run: the night one with a night zone
// in the tariff, the before-outage one with an outage source.
func chargePlans(cfg config.Config) (night, outage bool) {
	tr, ok := cfg.Tariff.Tariff()
	return ok && tr.HasNight, cfg.Outages.Enabled()
}

func planEntityFor(prefix, topic string) (planEntity, bool) {
	for _, plan := range planEntities {
		if commandTopic(prefix, plan.objectID) == topic {
			return plan, true
		}
	}
	return planEntity{}, false
}

func (p planEntity) state(s config.StormChargeConfig) string { return p.get(s) }

// discovery is the entity's Home Assistant discovery payload.
func (p planEntity) discovery(prefix string) map[string]any {
	payload := map[string]any{
		"name": p.name, "icon": p.icon,
		"state_topic": stateTopic(prefix, p.objectID), "command_topic": commandTopic(prefix, p.objectID),
		"entity_category": "config",
	}
	if p.component == "switch" {
		payload["payload_on"], payload["payload_off"] = "ON", "OFF"
		payload["state_on"], payload["state_off"] = "ON", "OFF"
	} else {
		payload["min"], payload["max"], payload["step"] = p.min, p.max, 1
		payload["mode"], payload["unit_of_measurement"] = "box", p.unit
		if p.unit == "A" {
			payload["device_class"] = "current"
		}
	}
	return payload
}

func onOff(on bool) string {
	if on {
		return "ON"
	}
	return "OFF"
}

func formatAmps(v float64) string {
	return strconv.FormatFloat(v, 'f', 1, 64)
}

func switchParser(set func(*config.StormChargeConfig, bool)) func(string) (func(*config.StormChargeConfig), error) {
	return func(payload string) (func(*config.StormChargeConfig), error) {
		switch strings.ToUpper(payload) {
		case "ON":
			return func(s *config.StormChargeConfig) { set(s, true) }, nil
		case "OFF":
			return func(s *config.StormChargeConfig) { set(s, false) }, nil
		}
		return nil, fmt.Errorf("accepts ON or OFF")
	}
}

func numberParser(lo, hi float64, set func(*config.StormChargeConfig, float64)) func(string) (func(*config.StormChargeConfig), error) {
	return func(payload string) (func(*config.StormChargeConfig), error) {
		v, err := strconv.ParseFloat(payload, 64)
		if err != nil || v < lo || v > hi {
			return nil, fmt.Errorf("accepts a number from %g to %g", lo, hi)
		}
		return func(s *config.StormChargeConfig) { set(s, v) }, nil
	}
}
