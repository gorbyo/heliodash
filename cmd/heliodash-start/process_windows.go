// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package main

import (
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/gorbyo/heliodash/internal/launcher"
	"golang.org/x/sys/windows"
)

// stopTimeout is how long HelioDash may take to write its history and close.
const stopTimeout = 20 * time.Second

// eachProcess calls see with every process until it returns false.
func eachProcess(see func(windows.ProcessEntry32) bool) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if !see(entry) {
			return nil
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return err
	}
	return nil
}

// exists reports whether the process still runs.
func exists(pid uint32) bool {
	found := false
	eachProcess(func(entry windows.ProcessEntry32) bool {
		found = pid != 0 && entry.ProcessID == pid
		return !found
	})
	return found
}

// oldProcesses lists the HelioDash processes of this Windows session, which are
// of a version before the service. Those of another signed-in user are not ours
// to touch.
func oldProcesses() ([]uint32, error) {
	var own uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own); err != nil {
		return nil, err
	}
	// Where the service shares the session, it is not an old one.
	status, _ := serviceState()
	var found []uint32
	err := eachProcess(func(entry windows.ProcessEntry32) bool {
		var session uint32
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), programName) && entry.ProcessID != status.ProcessId &&
			windows.ProcessIdToSessionId(entry.ProcessID, &session) == nil && session == own {
			found = append(found, entry.ProcessID)
		}
		return true
	})
	return found, err
}

// stopOld stops the processes of a version before the service and returns the
// folders of their programs, where Windows tells them.
func stopOld() ([]string, error) {
	pids, err := oldProcesses()
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, pid := range pids {
		if program := programPath(pid); program != "" {
			folders = append(folders, filepath.Dir(program))
		}
		if err := stopProcess(pid); err != nil {
			return nil, err
		}
	}
	return folders, nil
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
