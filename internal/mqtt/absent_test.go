// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package mqtt

import (
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/state"
)

func TestDiscoveryIsRebuiltForAnAbsentPoint(t *testing.T) {
	drv, err := modbusprofile.OpenDevice("voltronic/pi30")
	if err != nil {
		t.Fatal(err)
	}
	provider := &fakeProvider{
		drivers: map[string]driver.Driver{"d": drv}, snapshots: map[string]state.Snapshot{"d": {}},
	}
	provider.cfg.Devices = []config.DeviceConfig{{ID: "d", Name: "d"}}
	service := &Service{provider: provider}
	before := service.discoveryKeyFor(provider.cfg)
	provider.snapshots["d"] = state.Snapshot{Absent: []string{"total_production"}}
	if service.discoveryKeyFor(provider.cfg) == before {
		t.Error("the entities stay as they were when a point turns out to be absent")
	}
}
