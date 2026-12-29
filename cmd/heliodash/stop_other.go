// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

//go:build !windows

package main

// watchStop does nothing: a signal stops HelioDash here.
func watchStop(func()) {}
