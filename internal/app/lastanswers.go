// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"errors"
	"log"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// answersMaxAge is how long after a watchdog restart the devices' last
// answers still say since when one is silent. After a longer pause it was
// HelioDash that did not ask.
const answersMaxAge = 5 * time.Minute

// savedAnswers is when each device last answered, kept across a restart by
// the watchdog: it comes before a silence is long enough to be recorded.
type savedAnswers struct {
	SavedAt time.Time            `yaml:"saved_at"`
	Devices map[string]time.Time `yaml:"devices"`
}

func answersPath(configPath string) string {
	return configPath + ".last-answers.yaml"
}

func (a *App) saveAnswers(now time.Time) {
	saved := savedAnswers{SavedAt: now, Devices: map[string]time.Time{}}
	for _, dev := range a.GetConfig().Devices {
		if snapshot, ok := a.DeviceSnapshot(dev.ID); ok {
			if at := snapshot.Services["modbus"].LastSuccess; !at.IsZero() {
				saved.Devices[dev.ID] = at
			}
		}
	}
	data, err := yaml.Marshal(saved)
	if err == nil {
		err = os.WriteFile(answersPath(a.configPath), data, 0o600)
	}
	if err != nil {
		log.Printf("device log: save the last answers: %v", err)
	}
}

// takeAnswers loads the answers and removes them: at the next restart they
// would hide what the devices answered since.
func takeAnswers(path string, now time.Time) map[string]time.Time {
	answers := loadAnswers(path, now)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("device log: %v", err)
	}
	return answers
}

// loadAnswers returns the answers of a restart just before now, if any.
func loadAnswers(path string, now time.Time) map[string]time.Time {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var saved savedAnswers
	if err == nil {
		err = yaml.Unmarshal(data, &saved)
	}
	if err != nil {
		log.Printf("device log: %v", err)
		return nil
	}
	if age := now.Sub(saved.SavedAt); age < 0 || age > answersMaxAge {
		return nil
	}
	return saved.Devices
}
