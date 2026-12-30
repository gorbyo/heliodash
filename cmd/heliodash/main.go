// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/gorbyo/heliodash/internal/app"
	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/diagnostics"
	"github.com/gorbyo/heliodash/internal/httpapi"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "profile" {
		os.Exit(runProfile(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "password" {
		os.Exit(runPassword(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}

	recent := &diagnostics.Log{}
	log.SetOutput(io.MultiWriter(os.Stderr, recent))

	configPath := flag.String("config", "./config.yaml", "Path to the YAML configuration file")
	flag.Parse()

	if runAsService(*configPath, recent) {
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *configPath, recent); err != nil {
		log.Fatal(err)
	}
}

// run runs HelioDash until ctx ends or it fails, and starts it anew after a
// backup was restored.
func run(ctx context.Context, configPath string, recent *diagnostics.Log) error {
	build := buildinfo.Info{
		Version:   buildinfo.Version,
		Commit:    buildinfo.Commit,
		BuildDate: buildinfo.BuildDate,
	}

	var restored *httpapi.RestoreResult
	for {
		application, err := app.New(configPath, build)
		if err != nil {
			return fmt.Errorf("failed to initialize application: %w", err)
		}
		application.KeepLog(recent)
		if restored != nil {
			application.KeepRestoreResult(*restored)
		}

		err = application.Run(ctx)
		if errors.Is(err, app.ErrRestore) {
			// Everything is closed: the data can be replaced, and the
			// application starts anew with them.
			result := application.FinishRestore()
			restored = &result
			continue
		}
		if err != nil {
			return fmt.Errorf("application stopped with error: %w", err)
		}
		return nil
	}
}
