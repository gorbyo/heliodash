// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package serialdetect

import (
	"cmp"
	"slices"
	"strings"
)

// sortPorts puts COM ports in the order of their numbers, COM10 after COM9.
func sortPorts(ports []string) {
	slices.SortFunc(ports, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	})
}
