// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Command heliodash-start runs HelioDash on Windows without a window. The
// shortcuts and the installer call it:
//
//	heliodash-start            start HelioDash if needed and open the panel
//	heliodash-start run        start it only, when the user signs in
//	heliodash-start restart    stop it, start it and open the panel
//	heliodash-start stop       stop it
//	heliodash-start install    stop it and prepare the data, for the installer
package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/gorbyo/heliodash/internal/launcher"
	"golang.org/x/sys/windows"
)

const (
	programName = "heliodash.exe"
	logName     = "heliodash.log"
	oldLogName  = "heliodash.old.log"

	startTimeout = 20 * time.Second

	// exitWasRunning tells the installer that HelioDash ran before.
	exitWasRunning = 10

	// langUkrainian is the primary language ID of Ukrainian in Windows.
	langUkrainian = 0x22
)

func main() {
	action := "open"
	if len(os.Args) > 1 {
		action = os.Args[1]
	}
	code, err := do(action)
	if err != nil {
		showError(err)
		code = 1
	}
	os.Exit(code)
}

func do(action string) (int, error) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return 0, errors.New("LOCALAPPDATA is not set")
	}
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}
	h := heliodash{program: filepath.Join(filepath.Dir(self), programName), data: filepath.Join(local, "HelioDash")}
	switch action {
	case "open":
		return 0, h.open()
	case "run":
		return 0, h.run()
	case "restart":
		if _, err := stopAll(); err != nil {
			return 0, err
		}
		return 0, h.open()
	case "stop":
		_, err := stopAll()
		return 0, err
	case "install":
		return h.install()
	}
	return 0, fmt.Errorf("unknown action %q", action)
}

type heliodash struct {
	program, data string
}

// install stops a HelioDash that runs from anywhere and gives the data folder
// the data it kept beside its program, if it is that old.
func (h heliodash) install() (int, error) {
	programs, err := stopAll()
	if err != nil {
		return 0, err
	}
	var folders []string
	for _, program := range programs {
		if program != "" {
			folders = append(folders, filepath.Dir(program))
		}
	}
	if _, err := launcher.Prepare(h.data, append(folders, `C:\HelioDash`)); err != nil {
		return 0, err
	}
	if len(programs) > 0 {
		return exitWasRunning, nil
	}
	return 0, nil
}

// stopAll stops HelioDash and returns the paths of the programs that ran, empty
// where Windows does not tell.
func stopAll() ([]string, error) {
	pids, err := running()
	if err != nil {
		return nil, err
	}
	var programs []string
	for _, pid := range pids {
		programs = append(programs, programPath(pid))
		if err := stopProcess(pid); err != nil {
			return nil, err
		}
	}
	return programs, nil
}

func (h heliodash) run() error {
	if pids, err := running(); err != nil || len(pids) > 0 {
		return err
	}
	return h.start()
}

func (h heliodash) open() error {
	pids, err := running()
	if err != nil {
		return err
	}
	if len(pids) > 0 {
		url, err := launcher.PanelURL(h.data)
		if err != nil {
			return err
		}
		if waitPanel(url, 5*time.Second, nil) == nil {
			return openBrowser(url)
		}
		// Most likely the port was changed in the panel and waits for a
		// restart.
		if _, err := stopAll(); err != nil {
			return err
		}
	}
	if err := h.start(); err != nil {
		return err
	}
	url, err := launcher.PanelURL(h.data)
	if err != nil {
		return err
	}
	return openBrowser(url)
}

// start runs HelioDash without a window and waits until the panel answers.
func (h heliodash) start() error {
	if _, err := launcher.Prepare(h.data, []string{filepath.Dir(h.program), `C:\HelioDash`}); err != nil {
		return err
	}
	url, err := launcher.PanelURL(h.data)
	if err != nil {
		return err
	}
	logPath := filepath.Join(h.data, logName)
	// The log of the run before stays; there is none before the first run.
	os.Rename(logPath, filepath.Join(h.data, oldLogName))
	log, err := os.Create(logPath)
	if err != nil {
		return err
	}
	defer log.Close()

	command := exec.Command(h.program, "-config", launcher.ConfigName)
	command.Dir = h.data
	command.Stdout, command.Stderr = log, log
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := command.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()
	if err := waitPanel(url, startTimeout, ended); err != nil {
		return fmt.Errorf("%w\n\n%s", err, launcher.LastLines(logPath, 5))
	}
	return nil
}

var (
	errEnded  = errors.New("not started")
	errSilent = errors.New("panel does not answer")
)

// waitPanel waits until the panel answers or HelioDash ends.
func waitPanel(url string, timeout time.Duration, ended <-chan error) error {
	client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{}}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if response, err := client.Get(url + "/healthz"); err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ended:
			return errEnded
		case <-time.After(300 * time.Millisecond):
		}
	}
	return errSilent
}

func openBrowser(url string) error {
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL)
}

func showError(err error) {
	language, _, _ := getUserDefaultUILanguage.Call()
	ukrainian := language&0x3FF == langUkrainian
	text := err.Error()
	switch {
	case errors.Is(err, errEnded) && ukrainian:
		text = "HelioDash не запустився. Останні рядки журналу:" + text[len(errEnded.Error()):]
	case errors.Is(err, errEnded):
		text = "HelioDash did not start. The end of its log:" + text[len(errEnded.Error()):]
	case errors.Is(err, errSilent) && ukrainian:
		text = "HelioDash запущено, але панель не відповідає. Останні рядки журналу:" + text[len(errSilent.Error()):]
	case errors.Is(err, errSilent):
		text = "HelioDash runs, but its panel does not answer. The end of its log:" + text[len(errSilent.Error()):]
	}
	message, _ := windows.UTF16PtrFromString(text)
	title, _ := windows.UTF16PtrFromString("HelioDash")
	windows.MessageBox(0, message, title, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}
