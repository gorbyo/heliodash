// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/gorbyo/heliodash/internal/auth"
)

// runPassword handles the "password" subcommand: it sets the web panel
// password from the first line of standard input, which also resets a
// forgotten one. It returns the exit code.
func runPassword(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("password", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "./config.yaml", "path to the YAML configuration file; auth.json is kept next to it")
	flags.Usage = func() {
		fmt.Fprint(stderr, "Usage: heliodash password [-config file]\n"+
			"  Read a new web panel password from the first line of standard input.\n"+
			"  Every login ends; restart HelioDash for a running panel to take it.\n\n")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return 2
	}

	fmt.Fprintf(stderr, "New web panel password (at least %d characters): ", auth.MinPasswordLength)
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && err != io.EOF {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintln(stderr)
	password := strings.TrimRight(line, "\r\n")

	path := auth.PathFor(*configPath)
	store, err := auth.Open(path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := store.SetPassword(password); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "Password saved in %s. Restart HelioDash to apply it.\n", path)
	return 0
}
