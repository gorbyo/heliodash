package app

import (
	"context"
	"time"

	"github.com/gorbyo/heliodash/internal/batteryruntime"
	"github.com/gorbyo/heliodash/internal/config"
)

// batteryRuntimeLoop samples the system view for the battery runtime.
func (a *App) batteryRuntimeLoop(ctx context.Context) error {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			a.batteryRuntime.Observe(now, a.combinedSystem(a.GetConfig()))
		}
	}
}

func batteryRuntimeParams(cfg config.Config) batteryruntime.Params {
	return batteryruntime.Params{
		ReserveSOC: cfg.System.ReserveSOC(),
		CapacityAh: cfg.System.BatteryCapacityAh,
	}
}
