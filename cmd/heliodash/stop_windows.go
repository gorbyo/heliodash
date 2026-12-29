// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package main

import (
	"log"

	"github.com/gorbyo/heliodash/internal/launcher"
	"golang.org/x/sys/windows"
)

// watchStop calls stop when heliodash-start asks HelioDash to close. Without
// a console window there is nobody to press Ctrl+C, and a program ended by
// force loses the history not written yet.
func watchStop(stop func()) {
	name, err := windows.UTF16PtrFromString(launcher.StopEvent(windows.GetCurrentProcessId()))
	if err != nil {
		return
	}
	event, err := windows.CreateEvent(nil, 1, 0, name)
	if err != nil {
		log.Printf("cannot be stopped by heliodash-start: %v", err)
		return
	}
	go func() {
		if result, err := windows.WaitForSingleObject(event, windows.INFINITE); err == nil && result == windows.WAIT_OBJECT_0 {
			log.Print("stopping")
			stop()
		}
	}()
}
