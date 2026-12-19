//go:build fnos

package fnos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gofrs/flock"
)

const (
	lifecycleLockName   = "openmailx.control.lock"
	lifecyclePIDName    = "openmailx.pid"
	uninstallStateName  = "uninstall.json"
	uninstallHelperName = ".openmailx-uninstall-helper"
)

type processRecord struct {
	PID       int    `json:"pid"`
	StartedAt string `json:"startedAt"`
}

type uninstallState struct {
	Version    int      `json:"version"`
	Stopped    bool     `json:"stopped"`
	Choice     string   `json:"choice"`
	SharePaths []string `json:"sharePaths"`
	CreatedAt  string   `json:"createdAt"`
}

func Start(paths Paths) error {
	lock, err := lockLifecycle(paths)
	if err != nil {
		return err
	}
	defer lock.Unlock()

	if running, err := serviceRunning(paths); err == nil && running {
		return nil
	}
	if err := removeStalePID(paths); err != nil {
		return err
	}
	if err := removeSocket(paths.SocketPath()); err != nil {
		return fmt.Errorf("removing stale gateway socket: %w", err)
	}

	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locating fnOS executable: %w", err)
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return fmt.Errorf("resolving fnOS executable: %w", err)
	}
	logFile, err := os.OpenFile(paths.NotificationLogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("opening fnOS service log: %w", err)
	}
	defer logFile.Close()
	nullInput, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer nullInput.Close()

	command := exec.Command(executable, "serve")
	command.Env = os.Environ()
	command.Stdin = nullInput
	command.Stdout = logFile
	command.Stderr = logFile
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return fmt.Errorf("starting fnOS service: %w", err)
	}
	if err := writeJSONAtomic(filepath.Join(paths.PkgVar, lifecyclePIDName), processRecord{
		PID:       command.Process.Pid,
		StartedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}, 0o600); err != nil {
		_ = command.Process.Kill()
		return fmt.Errorf("writing fnOS service PID: %w", err)
	}
	startedPID := command.Process.Pid
	_ = command.Process.Release()

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if healthCheck(paths.SocketPath()) == nil {
			return nil
		}
		if !processMatches(startedPID, executable) {
			_ = removePIDFile(paths)
			return errors.New("fnOS service exited during startup; inspect the application log")
		}
		time.Sleep(200 * time.Millisecond)
	}
	_ = terminateProcess(startedPID, executable, 2*time.Second)
	_ = removePIDFile(paths)
	return errors.New("timed out waiting for the fnOS gateway socket; inspect the application log")
}

func Stop(paths Paths) error {
	lock, err := lockLifecycle(paths)
	if err != nil {
		return err
	}
	defer lock.Unlock()
	return stopLocked(paths, 12*time.Second)
}

func Status(paths Paths) int {
	lock, err := lockLifecycle(paths)
	if err != nil {
		return 1
	}
	defer lock.Unlock()
	if running, err := serviceRunning(paths); err == nil && running {
		return 0
	}
	return 3
}

func ValidateConfiguration(paths Paths) error {
	_, _, err := LoadNetworkConfig(paths.NetworkConfigPath())
	return err
}

func UninstallInit(paths Paths, requestedChoice string) error {
	lock, err := lockLifecycle(paths)
	if err != nil {
		return err
	}
	defer lock.Unlock()

	// Never allow a state file from an earlier uninstall attempt to authorize
	// cleanup in this attempt.
	_ = removeRegularFile(filepath.Join(paths.PkgVar, uninstallStateName))
	_ = removeRegularFile(filepath.Join(paths.PkgVar, uninstallHelperName))
	if err := stopLocked(paths, 12*time.Second); err != nil {
		return fmt.Errorf("stopping service before uninstall: %w", err)
	}

	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locating uninstall helper source: %w", err)
	}
	if err := copyExecutable(executable, filepath.Join(paths.PkgVar, uninstallHelperName)); err != nil {
		return fmt.Errorf("preparing uninstall helper: %w", err)
	}
	choice := "keep"
	if requestedChoice == "delete" {
		choice = "delete"
	}
	shares, err := parseSharePaths(os.Getenv("TRIM_DATA_SHARE_PATHS"))
	if err != nil {
		return err
	}
	state := uninstallState{
		Version:    1,
		Stopped:    true,
		Choice:     choice,
		SharePaths: shares,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := writeJSONAtomic(filepath.Join(paths.PkgVar, uninstallStateName), state, 0o600); err != nil {
		_ = removeRegularFile(filepath.Join(paths.PkgVar, uninstallHelperName))
		return fmt.Errorf("saving uninstall selection: %w", err)
	}
	return nil
}

func UninstallCallback(paths Paths) error {
	statePath := filepath.Join(paths.PkgVar, uninstallStateName)
	state, ok, err := loadUninstallState(statePath)
	if err != nil || !ok {
		// Missing, unreadable, stale, or malformed state always means keep.
		return nil
	}
	if state.Choice != "delete" || !state.Stopped {
		_ = removeRegularFile(statePath)
		_ = removeRegularFile(filepath.Join(paths.PkgVar, uninstallHelperName))
		return nil
	}
	if healthCheck(paths.SocketPath()) == nil {
		return errors.New("service is still reachable; application data was preserved")
	}

	// Ignore TRIM_DATA_ACCESSIBLE_PATHS completely. Only fnOS-declared shares
	// captured during uninstall_init and application-private roots are eligible.
	for _, sharePath := range state.SharePaths {
		if err := clearDirectoryTree(sharePath); err != nil {
			return fmt.Errorf("clearing declared application share %s: %w", sharePath, err)
		}
	}
	for _, root := range []string{paths.PkgHome, paths.PkgEtc, paths.PkgTmp, paths.PkgVar} {
		if err := clearDirectoryTree(root); err != nil {
			return fmt.Errorf("clearing application directory %s: %w", root, err)
		}
	}
	return nil
}

func stopLocked(paths Paths, timeout time.Duration) error {
	record, ok, err := readPID(paths)
	if err != nil {
		return err
	}
	if !ok {
		_ = removeSocket(paths.SocketPath())
		return nil
	}
	executable, executableErr := os.Executable()
	if executableErr != nil {
		return fmt.Errorf("locating current fnOS executable: %w", executableErr)
	}
	executable, executableErr = filepath.EvalSymlinks(executable)
	if executableErr != nil {
		return fmt.Errorf("resolving current fnOS executable: %w", executableErr)
	}
	if !processMatches(record.PID, executable) {
		_ = removePIDFile(paths)
		if healthCheck(paths.SocketPath()) == nil {
			return errors.New("gateway socket is active but the recorded service PID does not match this application")
		}
		_ = removeSocket(paths.SocketPath())
		return nil
	}
	if err := terminateProcess(record.PID, executable, timeout); err != nil {
		return err
	}
	_ = removePIDFile(paths)
	if err := removeSocket(paths.SocketPath()); err != nil {
		return fmt.Errorf("removing gateway socket: %w", err)
	}
	return nil
}

func terminateProcess(pid int, executable string, timeout time.Duration) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return nil
	}
	if err := process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("stopping fnOS service: %w", err)
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processMatches(pid, executable) {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	if processMatches(pid, executable) {
		if err := process.Signal(syscall.SIGKILL); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("force-stopping fnOS service: %w", err)
		}
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processMatches(pid, executable) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("fnOS service did not stop")
}

func serviceRunning(paths Paths) (bool, error) {
	record, ok, err := readPID(paths)
	if err != nil || !ok {
		return false, err
	}
	executable, err := os.Executable()
	if err != nil {
		return false, err
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return false, err
	}
	if !processMatches(record.PID, executable) {
		return false, nil
	}
	if err := healthCheck(paths.SocketPath()); err != nil {
		return false, nil
	}
	return true, nil
}

func processMatches(pid int, executable string) bool {
	if pid <= 1 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil || process.Signal(syscall.Signal(0)) != nil {
		return false
	}
	exePath, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err == nil {
		cleanExe := strings.TrimSuffix(exePath, " (deleted)")
		if filepath.Clean(cleanExe) != filepath.Clean(executable) {
			return false
		}
		commandLine, readErr := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		return readErr == nil && bytes.Contains(commandLine, []byte("\x00serve\x00"))
	}
	// The packaged service only runs on Linux. This fallback keeps local build
	// tests useful without treating an unrelated PID as this application.
	return strings.HasPrefix(filepath.Base(executable), "openmailx-fnos-")
}

func healthCheck(socketPath string) error {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socketPath)
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	request, err := http.NewRequest(http.MethodGet, "http://127.0.0.1"+gatewayPrefix+"/healthz", nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("gateway health returned HTTP %d", response.StatusCode)
	}
	return nil
}

func lockLifecycle(paths Paths) (*flock.Flock, error) {
	for _, directory := range []string{paths.PkgEtc, paths.PkgVar, paths.PkgTmp, paths.PkgHome} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil, fmt.Errorf("creating application runtime directory: %w", err)
		}
	}
	lock := flock.New(filepath.Join(paths.PkgVar, lifecycleLockName))
	locked, err := lock.TryLock()
	if err != nil {
		return nil, fmt.Errorf("locking service control: %w", err)
	}
	if !locked {
		return nil, errors.New("another lifecycle operation is in progress")
	}
	return lock, nil
}

func readPID(paths Paths) (processRecord, bool, error) {
	path := filepath.Join(paths.PkgVar, lifecyclePIDName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return processRecord{}, false, nil
	}
	if err != nil {
		return processRecord{}, false, fmt.Errorf("reading service PID: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return processRecord{}, false, errors.New("service PID file is invalid")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return processRecord{}, false, err
	}
	var record processRecord
	if err := json.Unmarshal(data, &record); err != nil || record.PID <= 1 {
		return processRecord{}, false, errors.New("service PID file is invalid")
	}
	return record, true, nil
}

func removeStalePID(paths Paths) error {
	record, ok, err := readPID(paths)
	if err != nil {
		return err
	}
	if !ok {
		return removeRegularFile(filepath.Join(paths.PkgVar, lifecyclePIDName))
	}
	process, findErr := os.FindProcess(record.PID)
	if findErr != nil || process.Signal(syscall.Signal(0)) != nil {
		return removePIDFile(paths)
	}
	return errors.New("service PID refers to a running process that is not this application")
}

func removePIDFile(paths Paths) error {
	return removeRegularFile(filepath.Join(paths.PkgVar, lifecyclePIDName))
}

func removeRegularFile(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to remove non-regular file: %s", path)
	}
	return os.Remove(path)
}

func writeJSONAtomic(path string, value any, mode os.FileMode) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}

func copyExecutable(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	temp, err := os.CreateTemp(filepath.Dir(destination), "."+uninstallHelperName+".tmp-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o700); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := io.Copy(temp, input); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, destination)
}

func parseSharePaths(value string) ([]string, error) {
	if value == "" {
		return nil, nil
	}
	result := make([]string, 0)
	seen := make(map[string]bool)
	for _, item := range strings.Split(value, ":") {
		if item == "" || !filepath.IsAbs(item) || strings.IndexByte(item, 0) >= 0 {
			return nil, errors.New("fnOS returned an invalid declared share path")
		}
		clean := filepath.Clean(item)
		if clean == "/" {
			return nil, errors.New("fnOS returned an unsafe declared share path")
		}
		if !seen[clean] {
			seen[clean] = true
			result = append(result, clean)
		}
	}
	return result, nil
}

func loadUninstallState(path string) (uninstallState, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return uninstallState{}, false, nil
	}
	if err != nil {
		return uninstallState{}, false, err
	}
	if !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return uninstallState{}, false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return uninstallState{}, false, err
	}
	var state uninstallState
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return uninstallState{}, false, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return uninstallState{}, false, errors.New("uninstall state contains trailing data")
	}
	if state.Version != 1 || state.Choice != "keep" && state.Choice != "delete" {
		return uninstallState{}, false, nil
	}
	return state, true, nil
}

func clearDirectoryTree(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("root is not a real directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := root.RemoveAll(entry.Name()); err != nil {
			return err
		}
	}
	return nil
}
