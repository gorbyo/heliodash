// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Command heliodash-start controls the HelioDash service on Windows. The Start
// menu calls it as the user, and it asks for an administrator only to start or
// stop the service:
//
//	heliodash-start            open the panel, and start HelioDash if needed
//	heliodash-start restart    restart it and open the panel
//	heliodash-start stop       stop it until it is started or Windows restarts
//
// The rest needs an administrator; the installer and the actions above call it:
//
//	heliodash-start service-start, service-restart, service-stop
//	heliodash-start install    stop HelioDash and prepare its data folder
//	heliodash-start register   install the service and start it
//	heliodash-start remove     remove the service
//
// With "quiet" as the second argument it shows no windows.
package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gorbyo/heliodash/internal/launcher"
	"golang.org/x/sys/windows"
)

const (
	programName = "heliodash.exe"

	// startTimeout is how long the panel may take to answer after a start, and
	// elevatedTimeout how long an administrator may take to let it start.
	startTimeout    = 20 * time.Second
	elevatedTimeout = 2 * time.Minute
)

func main() {
	action := "open"
	if len(os.Args) > 1 {
		action = os.Args[1]
	}
	quiet := len(os.Args) > 2 && os.Args[2] == "quiet"
	if err := do(action, quiet); err != nil {
		if !quiet && !errors.Is(err, errDeclined) {
			showError(err)
		}
		os.Exit(1)
	}
}

func do(action string, quiet bool) error {
	common, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	h := heliodash{
		self:    self,
		program: filepath.Join(filepath.Dir(self), programName),
		data:    filepath.Join(common, "HelioDash"),
		quiet:   quiet,
	}
	switch action {
	case "open":
		return h.open()
	case "restart":
		return h.reopen("service-restart")
	case "stop":
		return h.elevate("service-stop")
	case "service-start":
		return h.start()
	case "service-restart":
		if err := stopService(); err != nil {
			return err
		}
		return h.start()
	case "service-stop":
		return stopService()
	case "install":
		return h.install()
	case "register":
		// A setting of the service that cannot be changed is told, but must not
		// leave the station unwatched after an update.
		failure := errors.Join(h.register(), restartOnFailure())
		if _, err := serviceState(); errors.Is(err, errNoService) {
			return failure
		}
		// Without the rule, as where another firewall is used, only the other
		// devices do not reach the panel.
		allowInFirewall(h.program)
		if err := h.start(); err != nil {
			return err
		}
		return failure
	case "remove":
		forbidInFirewall()
		return removeService()
	}
	return fmt.Errorf("unknown action %q", action)
}

type heliodash struct {
	self, program, data string
	quiet               bool
}

// open opens the panel, and starts the service first if it does not run.
func (h heliodash) open() error {
	status, err := serviceState()
	if err != nil {
		return err
	}
	if status.CurrentState != windows.SERVICE_RUNNING {
		return h.reopen("service-start")
	}
	return h.openPanel()
}

// reopen starts the service anew as an administrator and opens the panel. The
// browser is opened from here, so that it does not run as an administrator.
func (h heliodash) reopen(action string) error {
	before, err := serviceState()
	if err != nil {
		return err
	}
	if err := h.elevate(action); err != nil {
		return err
	}
	for deadline := time.Now().Add(elevatedTimeout); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		if status, err := serviceState(); err == nil && status.CurrentState == windows.SERVICE_RUNNING && status.ProcessId != before.ProcessId {
			return h.openPanel()
		}
	}
	return nil // The elevated program has told why.
}

func (h heliodash) openPanel() error {
	url, err := launcher.Address(h.data)
	if err != nil {
		return err
	}
	if err := waitPanel(url, startTimeout); err != nil {
		return err
	}
	return shellOpen("", url, "")
}

// elevate runs an action of this program as an administrator; Windows asks the
// user.
func (h heliodash) elevate(action string) error {
	err := shellOpen("runas", h.self, action)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return errDeclined
	}
	return err
}

// install stops HelioDash and prepares the data folder. If that fails, the
// installation of before goes on.
func (h heliodash) install() error {
	ran := serviceRunning()
	err := h.prepare()
	if err != nil && ran {
		err = errors.Join(err, startService())
	}
	return err
}

// prepare gives the data folder its data: those of a version before the
// service, else the initial ones with a port that is free.
func (h heliodash) prepare() error {
	if err := stopService(); err != nil {
		return err
	}
	folders, err := stopOld()
	if err != nil {
		return err
	}
	if err := secureFolder(h.data); err != nil {
		return err
	}
	if local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0); err == nil {
		folders = append(folders, filepath.Join(local, "HelioDash"))
	}
	port, err := launcher.FreePort("127.0.0.1", launcher.DefaultPort)
	if err != nil {
		port = launcher.DefaultPort // checkPort tells of it.
	}
	_, err = launcher.Prepare(h.data, append(folders, `C:\HelioDash`), port)
	return err
}

// start starts the service and waits until the panel answers.
func (h heliodash) start() error {
	if !serviceRunning() {
		if err := h.checkPort(); err != nil {
			return err
		}
	}
	if err := startService(); err != nil {
		return err
	}
	url, err := launcher.PanelURL(h.data)
	if err != nil {
		return err
	}
	if err := waitPanel(url, startTimeout); err != nil {
		return &logError{err, launcher.LastLines(filepath.Join(h.data, launcher.LogName), 5)}
	}
	return nil
}

// checkPort offers another port when a program has the one of the panel. The
// port does not change without a word: bookmarks and phones use it.
func (h heliodash) checkPort() error {
	host, port, err := launcher.Listen(h.data)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(h.data, launcher.ConfigName), err)
	}
	if !launcher.PortTaken(host, port) {
		return nil
	}
	if h.quiet {
		return errPortTaken
	}
	free, err := launcher.FreePort(host, port+1)
	if err != nil {
		return err
	}
	question := inLanguage(
		"Port %d of the panel is taken by another program.\n\nUse the free port %d instead? The address of the panel changes: bookmarks and phones need the new one.\n\nNo leaves the settings as they are, and HelioDash does not start.",
		"Порт панелі %d зайнятий іншою програмою.\n\nПерейти на вільний порт %d? Адреса панелі зміниться: у закладках і на телефоні потрібна буде нова.\n\n«Ні» залишить налаштування як є, і HelioDash не запуститься.")
	if !ask(fmt.Sprintf(question, port, free)) {
		return errDeclined
	}
	return launcher.SetPort(h.data, free)
}

// waitPanel waits until the panel answers or the service ends.
func waitPanel(url string, timeout time.Duration) error {
	client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{}}
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		if response, err := client.Get(url + "/healthz"); err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}
		if status, err := serviceState(); err != nil || status.CurrentState == windows.SERVICE_STOPPED {
			return errEnded
		}
	}
	return errSilent
}

// shellOpen has Windows open a web address or run a program, as the
// administrator with the verb runas.
func shellOpen(verb, target, argument string) error {
	var pointers [3]*uint16
	for i, text := range []string{verb, target, argument} {
		if text == "" {
			continue
		}
		pointer, err := windows.UTF16PtrFromString(text)
		if err != nil {
			return err
		}
		pointers[i] = pointer
	}
	return windows.ShellExecute(0, pointers[0], pointers[1], pointers[2], nil, windows.SW_SHOWNORMAL)
}
