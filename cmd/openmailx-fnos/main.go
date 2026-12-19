//go:build fnos

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/openmailx/openmailx/internal/buildinfo"
	"github.com/openmailx/openmailx/internal/fnos"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: openmailx-fnos serve|lifecycle|validate-config|uninstall-init|uninstall-cleanup|version")
		os.Exit(2)
	}
	paths, err := fnos.LoadPaths()
	if err != nil && os.Args[1] != "version" {
		reportError(err)
		os.Exit(1)
	}

	switch os.Args[1] {
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := fnos.Run(ctx, paths); err != nil {
			reportError(err)
			os.Exit(1)
		}
	case "lifecycle":
		if len(os.Args) != 3 {
			reportError(fmt.Errorf("usage: lifecycle start|stop|status"))
			os.Exit(2)
		}
		switch os.Args[2] {
		case "start":
			if err := fnos.Start(paths); err != nil {
				reportError(err)
				os.Exit(1)
			}
		case "stop":
			if err := fnos.Stop(paths); err != nil {
				reportError(err)
				os.Exit(1)
			}
		case "status":
			os.Exit(fnos.Status(paths))
		default:
			reportError(fmt.Errorf("unsupported lifecycle action: %s", os.Args[2]))
			os.Exit(2)
		}
	case "validate-config":
		if err := fnos.ValidateConfiguration(paths); err != nil {
			reportError(err)
			os.Exit(1)
		}
	case "uninstall-init":
		choice := "keep"
		if len(os.Args) == 3 {
			choice = os.Args[2]
		} else if len(os.Args) != 2 {
			reportError(fmt.Errorf("usage: uninstall-init [keep|delete]"))
			os.Exit(2)
		}
		if err := fnos.UninstallInit(paths, choice); err != nil {
			reportError(err)
			os.Exit(1)
		}
	case "uninstall-cleanup":
		if err := fnos.UninstallCallback(paths); err != nil {
			reportError(err)
			os.Exit(1)
		}
	case "version":
		fmt.Println(strings.TrimSpace(buildinfo.Version))
	default:
		fmt.Fprintf(os.Stderr, "unsupported command: %s\n", os.Args[1])
		os.Exit(2)
	}
}

func reportError(err error) {
	message := strings.TrimSpace(err.Error())
	fmt.Fprintln(os.Stderr, message)
	if path := strings.TrimSpace(os.Getenv("TRIM_TEMP_LOGFILE")); path != "" {
		file, openErr := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if openErr == nil {
			_, _ = fmt.Fprintln(file, message)
			_ = file.Close()
		}
	}
}
