// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package mqtt

import (
	"encoding/json"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/notify"
)

const (
	// noteMetric names the topic and the entity of the notifications.
	noteMetric = "notification"
	// noteMaxAge is how old a notification may be and still be published:
	// Home Assistant takes it for one that came just now.
	noteMaxAge = 10 * time.Minute
	// maxNotes limits those that wait for the broker.
	maxNotes = 20
)

// WithNotifications offers the notifications as an event entity whose types
// are events. Call it before Run.
func (s *Service) WithNotifications(events []string) { s.noteEvents = events }

// Notify publishes a notification with the next sync.
func (s *Service) Notify(msg notify.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notes = append(s.notes, msg)
	if over := len(s.notes) - maxNotes; over > 0 {
		s.notes = s.notes[over:]
	}
}

// publishNotes publishes the waiting notifications. They are not retained:
// Home Assistant would take the last one for new at each of its starts.
func (s *Service) publishNotes(cfg config.Config, now time.Time) error {
	s.mu.Lock()
	notes := s.notes
	s.notes = nil
	s.mu.Unlock()
	for i, msg := range notes {
		if now.Sub(msg.Time) > noteMaxAge {
			continue
		}
		body, err := json.Marshal(map[string]any{
			"event_type": msg.Event, "title": msg.Title, "message": msg.Text,
			"priority": msg.Priority, "time": msg.Time.Format(time.RFC3339),
		})
		if err != nil {
			return err
		}
		if err := s.publish(cfg, stateTopic(cfg.SystemTopicPrefix(), noteMetric), string(body), false); err != nil {
			s.mu.Lock()
			s.notes = append(notes[i:], s.notes...)
			s.mu.Unlock()
			return err
		}
	}
	return nil
}

// publishNoteDiscovery offers the notifications as an event entity of the
// "HelioDash System" device.
func (s *Service) publishNoteDiscovery(cfg config.Config, published map[string]struct{}) error {
	if len(s.noteEvents) == 0 {
		return nil
	}
	objectID := systemObjectID(noteMetric)
	body, err := json.Marshal(map[string]any{
		"name":               "Notification",
		"unique_id":          config.SystemDeviceID + "_" + noteMetric,
		"default_entity_id":  "event." + objectID,
		"object_id":          objectID,
		"state_topic":        stateTopic(cfg.SystemTopicPrefix(), noteMetric),
		"availability_topic": availabilityTopic(cfg),
		"event_types":        s.noteEvents,
		"icon":               "mdi:bell-outline",
		"device":             s.systemDevice(),
	})
	if err != nil {
		return err
	}
	topic := discoveryTopic(cfg, "event", config.SystemDeviceID, noteMetric)
	if err := s.publish(cfg, topic, string(body), true); err != nil {
		return err
	}
	published[topic] = struct{}{}
	return nil
}
