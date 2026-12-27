// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

type configOnly struct{ cfg config.Config }

func (c configOnly) GetConfig() config.Config          { return c.cfg }
func (c configOnly) DeviceDriver(string) driver.Driver { return nil }

func TestABatteryInsideAGroupIsReadOnceAMinute(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.Polling.FastInterval.Duration = 15 * time.Second
	cfg.Polling.SlowInterval.Duration = 5 * time.Minute
	cfg.Devices = []config.DeviceConfig{{ID: "polo"}, {ID: "polo_1", PartOf: "polo"}}
	for _, tc := range []struct {
		device     string
		fast, slow time.Duration
	}{
		{"polo", 15 * time.Second, 5 * time.Minute},
		{"polo_1", time.Minute, 5 * time.Minute},
	} {
		s := &Service{provider: configOnly{cfg}, deviceID: tc.device}
		if got := s.pollInterval(registers.GroupFast); got != tc.fast {
			t.Errorf("%s: fast poll every %s, want %s", tc.device, got, tc.fast)
		}
		if got := s.pollInterval(registers.GroupSlow); got != tc.slow {
			t.Errorf("%s: slow poll every %s, want %s", tc.device, got, tc.slow)
		}
	}
}
