// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package linkquality

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Path returns the file of the counts next to a configuration file.
func Path(configPath string) string { return configPath + ".link-quality.yaml" }

// Store holds the counts of every device and keeps them in a file, so that a
// restart does not begin the day anew.
type Store struct {
	path string

	mu      sync.Mutex
	devices map[string]*Device
}

type file struct {
	Devices map[string][]Hour `yaml:"devices"`
}

// Open loads the counts saved at path, if any. The store works without them
// when there is an error.
func Open(path string, now time.Time) (*Store, error) {
	s := &Store{path: path, devices: map[string]*Device{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var saved file
	if err := yaml.Unmarshal(data, &saved); err != nil {
		return s, fmt.Errorf("%s: %w", path, err)
	}
	for id, hours := range saved.Devices {
		s.devices[id] = &Device{hours: recent(hours, now)}
	}
	return s, nil
}

// Device returns the counts of a device, new ones for a new device.
func (s *Store) Device(id string) *Device {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.devices[id]
	if d == nil {
		d = &Device{}
		s.devices[id] = d
	}
	return d
}

// Save writes the counts of the devices in ids and forgets the others.
func (s *Store) Save(ids []string, now time.Time) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := map[string]*Device{}
	out := file{Devices: map[string][]Hour{}}
	for _, id := range ids {
		if d := s.devices[id]; d != nil {
			kept[id] = d
			out.Devices[id] = d.Hours(now)
		}
	}
	s.devices = kept
	data, err := yaml.Marshal(out)
	if err != nil {
		return err
	}
	// A power cut while writing must not leave half a file.
	if err := os.WriteFile(s.path+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(s.path+".tmp", s.path)
}
