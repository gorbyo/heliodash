// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package launcher

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	// DefaultPort is the port of the panel in a new installation.
	DefaultPort = 8080
	// portsTried is how many ports from the wanted one on FreePort tries.
	portsTried = 50

	defaultListen = "127.0.0.1:8080"
)

// Listen returns the host and the port the panel listens on, as the
// configuration in the data folder sets them.
func Listen(data string) (string, int, error) {
	content, err := os.ReadFile(filepath.Join(data, ConfigName))
	if err != nil {
		return "", 0, err
	}
	var root yaml.Node
	if err := yaml.Unmarshal(content, &root); err != nil {
		return "", 0, err
	}
	listen := defaultListen
	if node := listenNode(&root); node != nil && strings.TrimSpace(node.Value) != "" {
		listen = strings.TrimSpace(node.Value)
	}
	host, service, err := net.SplitHostPort(listen)
	if err != nil {
		return "", 0, err
	}
	port, err := strconv.Atoi(service)
	if err != nil {
		return "", 0, fmt.Errorf("http.listen: %w", err)
	}
	return host, port, nil
}

// SetPort changes the port of the panel in the configuration and leaves the
// rest of the file, with its comments, as it is.
func SetPort(data string, port int) error {
	host, _, err := Listen(data)
	if err != nil {
		return err
	}
	path := filepath.Join(data, ConfigName)
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	changed, err := replaceListen(content, net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	return writeWhole(path, bytes.NewReader(changed))
}

func replaceListen(content []byte, listen string) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(content, &root); err != nil {
		return nil, err
	}
	node := listenNode(&root)
	if node == nil {
		return nil, errors.New("config.yaml has no http.listen")
	}
	lines := bytes.SplitAfter(content, []byte("\n"))
	line := lines[node.Line-1]
	start := node.Column - 1
	for _, written := range []string{node.Value, `"` + node.Value + `"`, "'" + node.Value + "'"} {
		if start <= len(line) && node.Value != "" && bytes.HasPrefix(line[start:], []byte(written)) {
			lines[node.Line-1] = fmt.Appendf(nil, "%s%q%s", line[:start], listen, line[start+len(written):])
			return bytes.Join(lines, nil), nil
		}
	}
	return nil, errors.New("http.listen in config.yaml is written in an unusual way")
}

// listenNode finds http.listen, or returns nil.
func listenNode(root *yaml.Node) *yaml.Node {
	if len(root.Content) == 0 {
		return nil
	}
	node := root.Content[0]
	for _, key := range []string{"http", "listen"} {
		var value *yaml.Node
		for i := 0; node.Kind == yaml.MappingNode && i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				value = node.Content[i+1]
			}
		}
		if value == nil {
			return nil
		}
		node = value
	}
	if node.Kind != yaml.ScalarNode {
		return nil
	}
	return node
}

// PortTaken reports whether another program has the port, or Windows does not
// give it out. Windows lets a program listen on one address although another
// listens on all of them, so a connection is tried as well; and the browser may
// take localhost for either loopback address.
func PortTaken(host string, port int) bool {
	service := strconv.Itoa(port)
	for _, loopback := range []string{"127.0.0.1", "::1"} {
		if conn, err := net.DialTimeout("tcp", net.JoinHostPort(loopback, service), 300*time.Millisecond); err == nil {
			conn.Close()
			return true
		}
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, service))
	if err != nil {
		// An address this computer no longer has is not a taken port.
		listener, err = net.Listen("tcp", net.JoinHostPort(host, "0"))
		if err != nil {
			return false
		}
		listener.Close()
		return true
	}
	listener.Close()
	return false
}

// FreePort returns the first port from the wanted one on that is not taken.
func FreePort(host string, wanted int) (int, error) {
	for port := wanted; port < wanted+portsTried && port <= 65535; port++ {
		if !PortTaken(host, port) {
			return port, nil
		}
	}
	return 0, fmt.Errorf("no free port from %d on", wanted)
}
