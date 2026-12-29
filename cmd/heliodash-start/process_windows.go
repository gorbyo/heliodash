// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package main

import (
	"errors"
	"strings"
	"time"
	"unsafe"

	"github.com/gorbyo/heliodash/internal/launcher"
	"golang.org/x/sys/windows"
)

// stopTimeout is how long HelioDash may take to write its history and close.
const stopTimeout = 20 * time.Second

var getUserDefaultUILanguage = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

// running lists the HelioDash processes of this Windows session; those of
// another signed-in user are not ours to touch.
func running() ([]uint32, error) {
	var own uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own); err != nil {
		return nil, err
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	var found []uint32
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		var session uint32
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), programName) &&
			windows.ProcessIdToSessionId(entry.ProcessID, &session) == nil && session == own {
			found = append(found, entry.ProcessID)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return found, nil
}

// programPath returns the path of the program a process runs, or empty.
func programPath(pid uint32) string {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(process)
	buffer := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buffer))
	if windows.QueryFullProcessImageName(process, 0, &buffer[0], &size) != nil {
		return ""
	}
	return windows.UTF16ToString(buffer[:size])
}

// stopProcess asks HelioDash to close, so that it writes the history it still
// has in memory, and ends it by force if it does not or is too old to be
// asked.
func stopProcess(pid uint32) error {
	process, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil // It has ended meanwhile.
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	if askToStop(pid) == nil && waitExit(process, stopTimeout) == nil {
		return nil
	}
	if err := windows.TerminateProcess(process, 1); err != nil {
		return err
	}
	return waitExit(process, 5*time.Second)
}

func askToStop(pid uint32) error {
	name, err := windows.UTF16PtrFromString(launcher.StopEvent(pid))
	if err != nil {
		return err
	}
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	return windows.SetEvent(event)
}

func waitExit(process windows.Handle, timeout time.Duration) error {
	event, err := windows.WaitForSingleObject(process, uint32(timeout.Milliseconds()))
	if err != nil {
		return err
	}
	if event != windows.WAIT_OBJECT_0 {
		return errors.New("HelioDash does not close")
	}
	return nil
}
