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

	// idYes is the answer Yes of a Windows message box.
	idYes = 6
)

func main() {
	action := "open"
	if len(os.Args) > 1 {
		action = os.Args[1]
	}
	code, err := do(action)
	if err != nil {
		if !errors.Is(err, errDeclined) {
			showError(err)
		}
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
	if err := h.prepare(folders); err != nil {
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

// prepare gives the data folder its data: those of an older version from the
// folders or the usual one, else the initial ones with a port that is free.
func (h heliodash) prepare(folders []string) error {
	port, err := launcher.FreePort("127.0.0.1", launcher.DefaultPort)
	if err != nil {
		port = launcher.DefaultPort // checkPort tells of it.
	}
	_, err = launcher.Prepare(h.data, append(folders, `C:\HelioDash`), port)
	return err
}

// checkPort offers another port when a program has the one of the panel. The
// port does not change without a word: bookmarks and phones use it.
func (h heliodash) checkPort() error {
	host, port, err := launcher.Listen(h.data)
	if err != nil || !launcher.PortTaken(host, port) {
		return err
	}
	free, err := launcher.FreePort(host, port+1)
	if err != nil {
		return err
	}
	question := fmt.Sprintf("Port %d of the panel is taken by another program.\n\nUse the free port %d instead? The address of the panel changes: bookmarks and phones need the new one.\n\nNo leaves the settings as they are, and HelioDash does not start.", port, free)
	if ukrainian() {
		question = fmt.Sprintf("Порт панелі %d зайнятий іншою програмою.\n\nПерейти на вільний порт %d? Адреса панелі зміниться: у закладках і на телефоні потрібна буде нова.\n\n«Ні» залишить налаштування як є, і HelioDash не запуститься.", port, free)
	}
	if !ask(question) {
		return errDeclined
	}
	return launcher.SetPort(h.data, free)
}

// start runs HelioDash without a window and waits until the panel answers.
func (h heliodash) start() error {
	if err := h.prepare([]string{filepath.Dir(h.program)}); err != nil {
		return err
	}
	if err := h.checkPort(); err != nil {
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
	// errDeclined ends the start without a message: the user chose it.
	errDeclined = errors.New("declined")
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

func ukrainian() bool {
	language, _, _ := getUserDefaultUILanguage.Call()
	return language&0x3FF == langUkrainian
}

func showError(err error) {
	text := err.Error()
	for _, known := range []struct {
		err                error
		english, ukrainian string
	}{
		{errEnded, "HelioDash did not start. The end of its log:", "HelioDash не запустився. Останні рядки журналу:"},
		{errSilent, "HelioDash runs, but its panel does not answer. The end of its log:", "HelioDash запущено, але панель не відповідає. Останні рядки журналу:"},
	} {
		if errors.Is(err, known.err) {
			told := known.english
			if ukrainian() {
				told = known.ukrainian
			}
			text = told + text[len(known.err.Error()):]
		}
	}
	message(text, windows.MB_OK|windows.MB_ICONERROR)
}

// ask reports whether the user answers yes.
func ask(question string) bool {
	return message(question, windows.MB_YESNO|windows.MB_ICONWARNING) == idYes
}

func message(text string, kind uint32) int32 {
	content, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return 0
	}
	title, _ := windows.UTF16PtrFromString("HelioDash")
	answer, _ := windows.MessageBox(0, content, title, kind|windows.MB_SETFOREGROUND)
	return answer
}
