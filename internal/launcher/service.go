// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package launcher

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	// ServiceName names the Windows service that runs HelioDash.
	ServiceName = "HelioDash"
	// ServiceFlag is the option of heliodash.exe that runs it as the service.
	ServiceFlag = "service"

	// LogName is the log of the service in the data folder, and OldLogName the
	// one before it.
	LogName    = "heliodash.log"
	OldLogName = "heliodash.old.log"
	// logLimit is the size from which a start begins a new log. A service that
	// fails is started again and again, so a new one each time would soon lose
	// the reason.
	logLimit = 1 << 20

	// AddressName is the file that tells the users of the computer where the
	// panel is: the configuration has passwords and is not theirs to read.
	AddressName = "panel-address.txt"
)

// OpenLog opens the log in the data folder to append to it.
func OpenLog(data string) (*os.File, error) {
	path := filepath.Join(data, LogName)
	if info, err := os.Stat(path); err == nil && info.Size() > logLimit {
		if err := os.Rename(path, filepath.Join(data, OldLogName)); err != nil {
			return nil, err
		}
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

// WriteAddress tells the address of the panel, as the configuration sets it.
// The file is written in place, as it has access rights of its own.
func WriteAddress(data string) error {
	address, err := PanelURL(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(data, AddressName), []byte(address+"\n"), 0o644)
}

// Address returns what WriteAddress told, only if it is a web address: the
// caller hands it to Windows to open.
func Address(data string) (string, error) {
	content, err := os.ReadFile(filepath.Join(data, AddressName))
	if err != nil {
		return "", err
	}
	address := strings.TrimSpace(string(content))
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" {
		return "", fmt.Errorf("%s has no address of the panel", AddressName)
	}
	return address, nil
}
