// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package ahcounter

import (
	"fmt"
	"math"

	"gopkg.in/yaml.v3"
)

// Restored returns the file of a count from a backup, made approximate until
// the next full charge: the battery went on without it.
func Restored(data []byte) ([]byte, error) {
	var s State
	if err := yaml.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse battery counter: %w", err)
	}
	if s.Version != 1 {
		return nil, fmt.Errorf("battery counter: unsupported version %d", s.Version)
	}
	for _, v := range []float64{s.Ah, s.CapacityAh, s.Current} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("battery counter: not a number")
		}
	}
	s.Approximate = true
	return yaml.Marshal(s)
}
