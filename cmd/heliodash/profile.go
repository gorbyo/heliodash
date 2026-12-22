// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/registers"
)

const profileUsage = `Usage:
  heliodash profile export <vendor/model> [-o file.yaml]
      Write a profile with its bases merged in, as a starting point for a
      profile of your own.
  heliodash profile check <file.yaml>...
      Validate profile files and show how they will be polled.
`

// runProfile handles the "profile" subcommand and returns the exit code.
func runProfile(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, profileUsage)
		return 2
	}
	switch args[0] {
	case "export":
		return exportProfile(args[1:], stdout, stderr)
	case "check":
		return checkProfiles(args[1:], stdout, stderr)
	case "-h", "-help", "--help", "help":
		fmt.Fprint(stdout, profileUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown profile command %q\n\n%s", args[0], profileUsage)
		return 2
	}
}

func exportProfile(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("profile export", flag.ContinueOnError)
	flags.SetOutput(stderr)
	output := flags.String("o", "", "output file; standard output when empty")
	// The profile name may come before or after the flags.
	var name string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if name == "" && flags.NArg() == 1 {
		name = flags.Arg(0)
	} else if name == "" || flags.NArg() != 0 {
		fmt.Fprint(stderr, profileUsage)
		return 2
	}

	profile, err := modbusprofile.Resolve(name)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	// An exported profile is meant for a device, not as a base.
	profile.Abstract = false
	data, skipped, err := modbusprofile.Marshal(*profile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	var header strings.Builder
	fmt.Fprintf(&header, "# Exported from the HelioDash profile %s, with its bases merged in.\n", name)
	header.WriteString("# Save it as profiles/<vendor>/<model>.yaml under a name of your own.\n")
	if len(skipped) > 0 {
		fmt.Fprintf(&header, "# Left out, because HelioDash derives them: %s.\n", strings.Join(skipped, ", "))
	}
	data = append([]byte(header.String()), data...)

	if *output == "" {
		_, err = stdout.Write(data)
	} else {
		err = os.WriteFile(*output, data, 0o644)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func checkProfiles(paths []string, stdout, stderr io.Writer) int {
	if len(paths) == 0 {
		fmt.Fprint(stderr, profileUsage)
		return 2
	}
	code := 0
	for _, path := range paths {
		profile, err := modbusprofile.ParseFile(path)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", path, err)
			code = 1
			continue
		}

		canonical := 0
		for _, reg := range profile.Catalog {
			if reg.Canonical != "" {
				canonical++
			}
		}
		words := uint16(registers.MaxReadWords)
		if profile.MaxReadWords > 0 {
			words = profile.MaxReadWords
		}
		fast := registers.BuildReadPlanWithLimits(registers.ByIDs(profile.Catalog, registers.GroupFast, profile.CriticalFast), profile.MaxReadGap, words)
		slow := registers.BuildReadPlanWithLimits(registers.ByGroup(profile.Catalog, registers.GroupSlow), profile.MaxReadGap, words)
		fmt.Fprintf(stdout, "%s: OK, %s %s, %d points (%d canonical)\n", path, profile.Manufacturer, profile.Model, len(profile.Catalog), canonical)
		if profile.Abstract {
			fmt.Fprintln(stdout, "  abstract: a base for other profiles, not for devices")
		}
		printPlan(stdout, "fast", fast)
		printPlan(stdout, "slow", slow)
	}
	return code
}

func printPlan(w io.Writer, group string, plan []registers.ReadRange) {
	fmt.Fprintf(w, "  %s poll: %d reads\n", group, len(plan))
	for _, r := range plan {
		fmt.Fprintf(w, "    %-7s 0x%04X/%-3d %d points\n", r.Table, r.Start, r.Count, len(r.Registers))
	}
}
