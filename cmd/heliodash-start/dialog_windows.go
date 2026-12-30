// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package main

import (
	"errors"

	"golang.org/x/sys/windows"
)

const (
	// langUkrainian is the primary language ID of Ukrainian in Windows.
	langUkrainian = 0x22

	// idYes is the answer Yes of a Windows message box.
	idYes = 6
)

var getUserDefaultUILanguage = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

var (
	errEnded     = errors.New("not started")
	errSilent    = errors.New("panel does not answer")
	errPortTaken = errors.New("port taken")
	// errDeclined ends an action without a message: the user chose it.
	errDeclined = errors.New("declined")
)

func ukrainian() bool {
	language, _, _ := getUserDefaultUILanguage.Call()
	return language&0x3FF == langUkrainian
}

// inLanguage returns the text for the language of Windows.
func inLanguage(english, inUkrainian string) string {
	if ukrainian() {
		return inUkrainian
	}
	return english
}

func showError(err error) {
	text := err.Error()
	for _, known := range []struct {
		err                error
		english, ukrainian string
	}{
		{errNoService, "HelioDash is not installed as a service. Run its installer again.", "Службу HelioDash не встановлено. Запустіть інсталятор ще раз."},
		{errEnded, "HelioDash did not start.", "HelioDash не запустився."},
		{errSilent, "HelioDash runs, but its panel does not answer. Restart it from the Start menu.", "HelioDash працює, але панель не відповідає. Перезапустіть його в меню «Пуск»."},
		{errPortTaken, "The port of the panel is taken by another program.", "Порт панелі зайнятий іншою програмою."},
	} {
		if errors.Is(err, known.err) {
			text = inLanguage(known.english, known.ukrainian)
		}
	}
	if withLog := (*logError)(nil); errors.As(err, &withLog) && withLog.lines != "" {
		text += inLanguage("\n\nThe end of its log:\n", "\n\nОстанні рядки журналу:\n") + withLog.lines
	}
	message(text, windows.MB_OK|windows.MB_ICONERROR)
}

// logError is a failed start with the end of the log.
type logError struct {
	err   error
	lines string
}

func (e *logError) Error() string { return e.err.Error() }
func (e *logError) Unwrap() error { return e.err }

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
