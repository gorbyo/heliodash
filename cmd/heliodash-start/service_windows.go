// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"github.com/gorbyo/heliodash/internal/launcher"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// serviceAccount has few rights on the computer. It opens COM ports and the
// network, and of the files HelioDash writes only its data folder.
const serviceAccount = `NT AUTHORITY\LocalService`

// restartDelays are the pauses before Windows starts a failed HelioDash again;
// the last one repeats.
var restartDelays = []time.Duration{5 * time.Second, 30 * time.Second, 5 * time.Minute}

// errNoService says that HelioDash is not installed.
var errNoService = errors.New("no service")

// serviceState tells the state of the service and its process. Unlike
// openService it needs no administrator.
func serviceState() (windows.SERVICE_STATUS_PROCESS, error) {
	var status windows.SERVICE_STATUS_PROCESS
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return status, err
	}
	defer windows.CloseServiceHandle(manager)
	name, err := windows.UTF16PtrFromString(launcher.ServiceName)
	if err != nil {
		return status, err
	}
	service, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return status, errNoService
	}
	if err != nil {
		return status, err
	}
	defer windows.CloseServiceHandle(service)
	var needed uint32
	err = windows.QueryServiceStatusEx(service, windows.SC_STATUS_PROCESS_INFO,
		(*byte)(unsafe.Pointer(&status)), uint32(unsafe.Sizeof(status)), &needed)
	return status, err
}

func serviceRunning() bool {
	status, err := serviceState()
	return err == nil && status.CurrentState == windows.SERVICE_RUNNING
}

// withService calls do with the service, or returns errNoService.
func withService(do func(*mgr.Service) error) error {
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(launcher.ServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return errNoService
	}
	if err != nil {
		return err
	}
	defer service.Close()
	return do(service)
}

// register makes the service run the program at every start of Windows.
func (h heliodash) register() error {
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	config := mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        mgr.StartAutomatic,
		ErrorControl:     mgr.ErrorNormal,
		ServiceStartName: serviceAccount,
		DisplayName:      "HelioDash",
		Description:      "Reads the inverters and batteries of a home solar station and serves its panel.",
	}
	arguments := []string{"-" + launcher.ServiceFlag, "-config", filepath.Join(h.data, launcher.ConfigName)}
	service, err := manager.OpenService(launcher.ServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		service, err = manager.CreateService(launcher.ServiceName, h.program, config, arguments...)
	} else if err == nil {
		config.BinaryPathName = syscall.EscapeArg(h.program)
		for _, argument := range arguments {
			config.BinaryPathName += " " + syscall.EscapeArg(argument)
		}
		err = service.UpdateConfig(config)
	}
	if err != nil {
		return err
	}
	return service.Close()
}

// restartOnFailure makes Windows start the service again when it fails.
func restartOnFailure() error {
	var again []mgr.RecoveryAction
	for _, delay := range restartDelays {
		again = append(again, mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: delay})
	}
	return withService(func(service *mgr.Service) error {
		if err := service.SetRecoveryActions(again, uint32((24 * time.Hour).Seconds())); err != nil {
			return fmt.Errorf("restart after a failure: %w", err)
		}
		return service.SetRecoveryActionsOnNonCrashFailures(true)
	})
}

func startService() error {
	return withService(func(service *mgr.Service) error {
		err := service.Start()
		if errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return nil
		}
		return err
	})
}

// stopService stops the service, if there is one, and waits until its process
// has ended: only then can its program be replaced.
func stopService() error {
	err := withService(func(service *mgr.Service) error {
		status, err := service.Query()
		if err != nil {
			return err
		}
		pid := status.ProcessId
		if status.State != svc.Stopped {
			// One that fails just now is stopped already.
			if _, err := service.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
				return err
			}
		}
		for deadline := time.Now().Add(stopTimeout); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			if status, err = service.Query(); err != nil {
				return err
			}
			if status.State == svc.Stopped && !exists(pid) {
				return nil
			}
		}
		return errors.New("HelioDash does not close")
	})
	if errors.Is(err, errNoService) {
		return nil
	}
	return err
}

func removeService() error {
	if err := stopService(); err != nil {
		return err
	}
	err := withService(func(service *mgr.Service) error { return service.Delete() })
	if errors.Is(err, errNoService) {
		return nil
	}
	return err
}

// firewallRule is the name of the rule in Windows Firewall.
const firewallRule = "HelioDash"

// allowInFirewall lets other devices of a private network open the panel.
// Windows does not ask about a service. The panel listens on this computer only
// until its owner opens it to the network.
func allowInFirewall(program string) error {
	forbidInFirewall()
	return netsh("add", "rule", "name="+firewallRule, "dir=in", "action=allow", "profile=private",
		"protocol=TCP", "program="+program, "enable=yes")
}

func forbidInFirewall() error {
	return netsh("delete", "rule", "name="+firewallRule)
}

func netsh(arguments ...string) error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	command := exec.Command(filepath.Join(system, "netsh.exe"), append([]string{"advfirewall", "firewall"}, arguments...)...)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("netsh: %w: %s", err, output)
	}
	return nil
}
