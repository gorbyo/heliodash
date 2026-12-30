// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package main

import (
	"context"
	"flag"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/gorbyo/heliodash/internal/diagnostics"
	"github.com/gorbyo/heliodash/internal/launcher"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// stopHint tells Windows how long the history may take to be written.
const stopHint = 20 * time.Second

var asService = flag.Bool(launcher.ServiceFlag, false, "Run as the Windows service; the installer sets it")

// runAsService runs HelioDash as a Windows service, if the command line says
// so, and reports whether it did.
func runAsService(configPath string, recent *diagnostics.Log) bool {
	if !*asService {
		return false
	}
	data := filepath.Dir(configPath)
	// A service starts in the folder of Windows and has no output.
	if err := os.Chdir(data); err != nil {
		os.Exit(1)
	}
	file, err := launcher.OpenLog(data)
	if err != nil {
		os.Exit(1)
	}
	defer file.Close()
	log.SetOutput(io.MultiWriter(file, recent))
	// The Go runtime writes the reason of a crash there.
	os.Stderr = file
	windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(file.Fd()))

	if err := launcher.WriteAddress(data); err != nil {
		log.Printf("the Start menu cannot open the panel: %v", err)
	}
	if err := svc.Run(launcher.ServiceName, service{configPath, recent}); err != nil {
		log.Fatalf("the service ended: %v", err)
	}
	return true
}

type service struct {
	configPath string
	recent     *diagnostics.Log
}

// Execute runs HelioDash until Windows asks the service to stop. An error code
// makes Windows start it again.
func (s service) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepts = svc.AcceptStop | svc.AcceptShutdown
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- run(ctx, s.configPath, s.recent) }()
	status <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		select {
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				status <- request.CurrentStatus
			case svc.Stop, svc.Shutdown:
				log.Print("stopping")
				status <- svc.Status{State: svc.StopPending, WaitHint: uint32(stopHint.Milliseconds())}
				stop()
			}
		case err := <-ended:
			if err != nil {
				log.Print(err)
				return true, 1
			}
			return false, 0
		}
	}
}
