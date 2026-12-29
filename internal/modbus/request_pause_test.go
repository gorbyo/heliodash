// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/registers"
)

// TestRequestPause reads two devices on one bus, of which the second needs a
// pause: it waits after an exchange with either, the first never does.
func TestRequestPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &answers{errs: make([]error, 8)}
		quick := link{Serial: config.DefaultSerial(), SlaveID: 1}
		slow := quick
		slow.SlaveID, slow.Pause = 2, 850*time.Millisecond
		s := &Service{bus: &Bus{client: client, setSlave: func(byte) {}, key: serialKey(quick.Serial)}}

		for i, step := range []struct {
			cfg    link
			before time.Duration
			waits  time.Duration
		}{
			{slow, 0, 0}, // nothing was sent yet
			{slow, 0, 850 * time.Millisecond},
			{quick, 0, 0},
			{slow, 200 * time.Millisecond, 650 * time.Millisecond},
			{slow, 2 * time.Second, 0},
		} {
			time.Sleep(step.before)
			started := time.Now()
			if _, err := s.readRangeLocked(step.cfg, registers.TableHolding, 0, 1); err != nil {
				t.Fatal(err)
			}
			if got := time.Since(started); got != step.waits {
				t.Errorf("read %d waited %s, want %s", i, got, step.waits)
			}
		}
	})
}

// TestRequestPauseIsNotResponseTime checks that the link quality does not count
// the pause as the time the device took to answer.
func TestRequestPauseIsNotResponseTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &answers{errs: make([]error, 2)}
		cfg := link{Serial: config.DefaultSerial(), SlaveID: 1, Pause: time.Second}
		s := &Service{bus: &Bus{client: client, setSlave: func(byte) {}, key: serialKey(cfg.Serial)}}
		for range 2 {
			paced, err := s.ensureClientLocked(cfg)
			if err != nil {
				t.Fatal(err)
			}
			_, tried, err := s.readAttemptsLocked(paced, cfg, registers.TableHolding, 0, 1)
			if err != nil || tried.took != 0 {
				t.Errorf("took %s, %v", tried.took, err)
			}
		}
	})
}
