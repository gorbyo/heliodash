// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package mqtt

import "github.com/gorbyo/heliodash/internal/config"

// deviceAvailabilityTopic returns the topic that says whether a device
// answers. A device may have the service's own prefix, whose availability is
// the service's.
func deviceAvailabilityTopic(cfg config.Config, dev config.DeviceConfig) string {
	topic := cfg.DeviceTopicPrefix(dev) + "/availability"
	if topic == availabilityTopic(cfg) {
		return cfg.DeviceTopicPrefix(dev) + "/device_availability"
	}
	return topic
}

// setDeviceAvailability makes an entity available while both HelioDash runs
// and its device answers.
func setDeviceAvailability(payload map[string]any, cfg config.Config, dev config.DeviceConfig) {
	payload["availability"] = []map[string]string{
		{"topic": availabilityTopic(cfg)},
		{"topic": deviceAvailabilityTopic(cfg, dev)},
	}
	payload["availability_mode"] = "all"
}

// publishDeviceAvailability tells of every device whether it answers. Like
// the service's own, it is sent at each sync, so that a broker that lost its
// retained messages has it again. While it is not known yet, just after a
// start, the last one stays.
func (s *Service) publishDeviceAvailability(cfg config.Config) error {
	for _, dev := range cfg.StationDevices() {
		online, known := s.provider.DeviceOnline(dev.ID)
		if !known {
			continue
		}
		payload := "offline"
		if online {
			payload = "online"
		}
		if err := s.publish(cfg, deviceAvailabilityTopic(cfg, dev), payload, true); err != nil {
			return err
		}
	}
	return nil
}
