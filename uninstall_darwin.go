//go:build darwin

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/openmailx/openmailx/internal/security"
)

const macOSBundleID = "app.openmailx.desktop"

func runUninstall(args []string) {
	flags := flag.NewFlagSet("uninstall", flag.ExitOnError)
	confirm := flags.Bool("confirm", false, "confirm permanent removal of OpenMailX local data")
	_ = flags.Parse(args)
	if !*confirm {
		fmt.Fprintln(os.Stderr, "refusing to remove OpenMailX data without --confirm")
		os.Exit(2)
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "unable to locate the macOS Application Support directory:", err)
		os.Exit(1)
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "unable to locate the user home directory:", err)
		os.Exit(1)
	}
	if err := uninstallMacOSState(configDir, homeDir, security.DeleteSystemKeychain); err != nil {
		fmt.Fprintln(os.Stderr, "unable to uninstall OpenMailX:", err)
		os.Exit(1)
	}
	fmt.Println("OpenMailX local data, WebKit state, and Keychain items were removed.")
}

func macOSUninstallPaths(configDir, homeDir string) []string {
	library := filepath.Join(homeDir, "Library")
	return []string{
		filepath.Join(configDir, "openmailx"),
		filepath.Join(library, "WebKit", macOSBundleID),
		filepath.Join(library, "Caches", macOSBundleID),
		filepath.Join(library, "Caches", "openmailx"),
		filepath.Join(library, "HTTPStorages", macOSBundleID),
		filepath.Join(library, "HTTPStorages", macOSBundleID+".binarycookies"),
		filepath.Join(library, "Preferences", macOSBundleID+".plist"),
		filepath.Join(library, "Saved Application State", macOSBundleID+".savedState"),
	}
}

func uninstallMacOSState(
	configDir string,
	homeDir string,
	deleteSystemKeychain func() error,
) error {
	paths := macOSUninstallPaths(configDir, homeDir)
	dataDir := paths[0]

	if info, err := os.Lstat(dataDir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link; remove it manually and retry", dataDir)
		}
		lock, err := acquireProfileLock(dataDir)
		if err != nil {
			if errors.Is(err, errProfileLocked) {
				return fmt.Errorf("close OpenMailX and any local service, then retry: %w", err)
			}
			return fmt.Errorf("locking local profile before cleanup: %w", err)
		}
		defer func() { _ = lock.Unlock() }()
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspecting local profile before cleanup: %w", err)
	}

	for _, target := range paths {
		if target == "" || !filepath.IsAbs(target) {
			return fmt.Errorf("refusing to remove unsafe path %q", target)
		}
		if err := os.RemoveAll(target); err != nil {
			return fmt.Errorf("removing %s: %w", target, err)
		}
	}
	if err := deleteSystemKeychain(); err != nil {
		return err
	}
	return nil
}
