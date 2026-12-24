// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"log"
	"time"

	"github.com/gorbyo/heliodash/internal/linkquality"
)

// linkSaveEvery is how often the link counts are written: a power cut costs
// that much of the day's.
const linkSaveEvery = 10 * time.Minute

// openLinkQuality loads the last day's counts for the devices to go on with.
func (a *App) openLinkQuality(now time.Time) {
	store, err := linkquality.Open(linkquality.Path(a.configPath), now)
	if err != nil {
		log.Printf("link quality: starting anew: %v", err)
	}
	a.quality = store
}

func (a *App) linkQualityLoop(ctx context.Context) error {
	ticker := time.NewTicker(linkSaveEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			a.saveLinkQuality(time.Now())
			return nil
		case now := <-ticker.C:
			a.saveLinkQuality(now)
		}
	}
}

func (a *App) saveLinkQuality(now time.Time) {
	var ids []string
	for _, dev := range a.GetConfig().Devices {
		ids = append(ids, dev.ID)
	}
	if err := a.quality.Save(ids, now); err != nil {
		log.Printf("link quality: %v", err)
	}
}
