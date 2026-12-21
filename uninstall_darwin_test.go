//go:build darwin

package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/openmailx/openmailx/internal/security"
)

func TestMacOSUninstallPathsAreAppOwned(t *testing.T) {
	configDir := filepath.Join("/Users", "example", "Library", "Application Support")
	homeDir := filepath.Join("/Users", "example")
	paths := macOSUninstallPaths(configDir, homeDir)

	wants := []string{
		filepath.Join(configDir, "openmailx"),
		filepath.Join(homeDir, "Library", "WebKit", macOSBundleID),
		filepath.Join(homeDir, "Library", "Caches", macOSBundleID),
		filepath.Join(homeDir, "Library", "Caches", "openmailx"),
		filepath.Join(homeDir, "Library", "HTTPStorages", macOSBundleID),
		filepath.Join(homeDir, "Library", "Preferences", macOSBundleID+".plist"),
		filepath.Join(homeDir, "Library", "Saved Application State", macOSBundleID+".savedState"),
	}
	for _, want := range wants {
		if !slices.Contains(paths, want) {
			t.Errorf("uninstall paths do not include %s", want)
		}
	}
}

func TestUninstallMacOSStateRemovesOwnedDataAndKeychain(t *testing.T) {
	homeDir := t.TempDir()
	configDir := filepath.Join(homeDir, "Library", "Application Support")
	paths := macOSUninstallPaths(configDir, homeDir)
	for _, target := range paths {
		if err := os.MkdirAll(target, 0o700); err != nil {
			t.Fatalf("create owned path %s: %v", target, err)
		}
		if err := os.WriteFile(filepath.Join(target, "owned-state"), []byte("state"), 0o600); err != nil {
			t.Fatalf("write owned state in %s: %v", target, err)
		}
	}
	preferences := filepath.Join(homeDir, "Library", "Preferences", macOSBundleID+".plist")
	if err := os.RemoveAll(preferences); err != nil {
		t.Fatalf("prepare preferences file: %v", err)
	}
	if err := os.WriteFile(preferences, []byte("preferences"), 0o600); err != nil {
		t.Fatalf("write preferences file: %v", err)
	}
	sibling := filepath.Join(configDir, "openmailx-backup")
	if err := os.MkdirAll(sibling, 0o700); err != nil {
		t.Fatalf("create unrelated sibling: %v", err)
	}
	sentinel := filepath.Join(sibling, "keep")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	var deletedService string
	deleteKeychain := func() error {
		deletedService = security.SystemKeychainService
		return nil
	}
	if err := uninstallMacOSState(configDir, homeDir, deleteKeychain); err != nil {
		t.Fatalf("uninstallMacOSState() error = %v", err)
	}
	for _, target := range paths {
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("owned path %s still exists: %v", target, err)
		}
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("unrelated sibling was removed: %v", err)
	}
	if deletedService != security.SystemKeychainService {
		t.Errorf("deleted Keychain service = %q, want %q", deletedService, security.SystemKeychainService)
	}
}

func TestUninstallMacOSStateRefusesRunningProfile(t *testing.T) {
	homeDir := t.TempDir()
	configDir := filepath.Join(homeDir, "Library", "Application Support")
	dataDir := filepath.Join(configDir, "openmailx")
	lock, err := acquireProfileLock(dataDir)
	if err != nil {
		t.Fatalf("acquire profile lock: %v", err)
	}
	t.Cleanup(func() { _ = lock.Unlock() })

	keychainCalled := false
	err = uninstallMacOSState(configDir, homeDir, func() error {
		keychainCalled = true
		return nil
	})
	if !errors.Is(err, errProfileLocked) {
		t.Fatalf("uninstallMacOSState() error = %v, want errProfileLocked", err)
	}
	if keychainCalled {
		t.Fatal("Keychain was deleted while the profile was still open")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "openmailx.lock")); err != nil {
		t.Fatalf("locked profile was modified: %v", err)
	}
}
