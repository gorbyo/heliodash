// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

//go:build !windows

package main

import "github.com/gorbyo/heliodash/internal/diagnostics"

// runAsService reports false: systemd or a container runs HelioDash here as
// any other program.
func runAsService(string, *diagnostics.Log) bool { return false }
