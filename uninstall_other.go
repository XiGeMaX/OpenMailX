//go:build !darwin

package main

import (
	"fmt"
	"os"
)

func runUninstall([]string) {
	fmt.Fprintln(os.Stderr, "the OpenMailX uninstall command is only available on macOS")
	os.Exit(2)
}
