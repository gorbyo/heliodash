// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package launcher prepares the data folder HelioDash uses on Windows and
// tells where its panel is. The data live apart from the program, so that an
// update or a deleted program folder leaves them alone.
package launcher

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ConfigName is the configuration file in the data folder.
const ConfigName = "config.yaml"

//go:embed config.yaml
var defaultConfig []byte

// programFiles are what the trial archives put beside the owner's data.
var programFiles = map[string]bool{
	"heliodash.exe": true, "heliodash-start.exe": true, "start.bat": true, "autostart.ps1": true,
	"autostart-on.bat": true, "autostart-off.bat": true, "open-data.bat": true,
	"config.default.yaml": true, "license": true, "licenses": true, "notice": true,
	"trademark.md": true, "інструкція.txt": true,
}

// StopEvent names the Windows event that asks the HelioDash with this process
// ID to close.
func StopEvent(pid uint32) string { return fmt.Sprintf(`Local\HelioDash-stop-%d`, pid) }

// Prepare makes sure that the data folder has a configuration. Without one it
// copies the data of the first of the folders from that has them, left there
// by a version that kept them beside the program, or writes the initial
// configuration. It returns the folder copied from, or empty.
func Prepare(data string, from []string) (string, error) {
	config := filepath.Join(data, ConfigName)
	if exists, err := isFile(config); err != nil || exists {
		return "", err
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return "", err
	}
	for _, dir := range from {
		if found, _ := isFile(filepath.Join(dir, ConfigName)); !found || sameFolder(dir, data) {
			continue
		}
		if err := copyData(dir, data); err != nil {
			return "", fmt.Errorf("copy %s: %w", dir, err)
		}
		return dir, nil
	}
	return "", writeWhole(config, strings.NewReader(string(defaultConfig)))
}

// copyData copies everything but the program. The configuration goes last:
// once it is there the copy is whole, so one cut short is made again.
func copyData(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		if programFiles[name] || name == ConfigName {
			continue
		}
		if err := copyTree(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())); err != nil {
			return err
		}
	}
	return copyFile(filepath.Join(from, ConfigName), filepath.Join(to, ConfigName))
}

func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		switch {
		case entry.IsDir():
			return os.MkdirAll(target, 0o700)
		case entry.Type().IsRegular():
			return copyFile(path, target)
		}
		return nil
	})
}

func copyFile(from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	return writeWhole(to, source)
}

// writeWhole writes a file under another name first, so that a file with the
// name path is never a part of one.
func writeWhole(path string, content io.Reader) error {
	part := path + ".part"
	file, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, content)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		os.Remove(part)
		return err
	}
	return os.Rename(part, path)
}

func isFile(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

func sameFolder(a, b string) bool {
	first, errFirst := os.Stat(a)
	second, errSecond := os.Stat(b)
	return errFirst == nil && errSecond == nil && os.SameFile(first, second)
}

// PanelURL returns the address of the panel on this computer, as the
// configuration in the data folder sets it.
func PanelURL(data string) (string, error) {
	content, err := os.ReadFile(filepath.Join(data, ConfigName))
	if err != nil {
		return "", err
	}
	var config struct {
		HTTP struct {
			Listen string `yaml:"listen"`
		} `yaml:"http"`
	}
	if err := yaml.Unmarshal(content, &config); err != nil {
		return "", err
	}
	listen := strings.TrimSpace(config.HTTP.Listen)
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", err
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && (ip.IsUnspecified() || ip.IsLoopback()) {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port), nil
}

// LastLines returns the end of a log for a message, at most count lines.
func LastLines(path string, count int) string {
	content, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(content)), "\n")
	return strings.Join(lines[max(0, len(lines)-count):], "\n")
}
