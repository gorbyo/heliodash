package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/drivers/modbusprofile"
	"github.com/gorbyo/heliodash/internal/registers"
)

const profileUsage = `Usage:
  heliodash profile export -driver <name> -profile <profile> [-o file.yaml]
      Write a driver's points as a Modbus profile, as a starting point for
      a new device.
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
	driverName := flags.String("driver", driver.DefaultName, "driver name: "+strings.Join(driver.Names(), ", "))
	profileName := flags.String("profile", "", "profile of the driver")
	output := flags.String("o", "", "output file; standard output when empty")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	drv, err := driver.Open(*driverName, *profileName)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	info := drv.Info()
	profile := modbusprofile.Profile{
		Manufacturer: info.Manufacturer,
		Model:        info.Model,
		Kind:         info.Kind,
		Description:  fmt.Sprintf("Exported from the %s driver, profile %s", drv.Name(), drv.Profile()),
		Catalog:      drv.Catalog(),
		CriticalFast: drv.CriticalFastIDs(),
	}
	if planner, ok := drv.(driver.ReadPlanner); ok {
		profile.MaxReadGap = planner.MaxReadGap()
	}
	if limiter, ok := drv.(driver.ReadSizeLimiter); ok {
		profile.MaxReadWords = limiter.MaxReadWords()
	}
	data, skipped, err := modbusprofile.Marshal(profile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	var header strings.Builder
	fmt.Fprintf(&header, "# Exported from the HelioDash %s driver, profile %s.\n", drv.Name(), drv.Profile())
	if features := driver.FeatureNames(drv); len(features) > 0 {
		fmt.Fprintf(&header, "# The driver's own behaviour is not part of a profile: features %s,\n", strings.Join(features, ", "))
		header.WriteString("# write preparation (such as unlock commands) and write validation.\n")
	}
	if len(skipped) > 0 {
		fmt.Fprintf(&header, "# Left out, because only the driver can compute them: %s.\n", strings.Join(skipped, ", "))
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
