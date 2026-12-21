package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	runtimeDiscoveryFilename      = "runtime.json"
	runtimeDiscoverySchema        = 1
	runtimeDiscoveryRetryInterval = 50 * time.Millisecond
)

type runtimeDiscoveryRecord struct {
	Schema     int    `json:"schema"`
	InstanceID string `json:"instanceId"`
	Address    string `json:"address"`
	PID        int    `json:"pid"`
	Version    string `json:"version,omitempty"`
	StartedAt  string `json:"startedAt,omitempty"`
}

func runtimeDiscoveryPath(dataDir string) string {
	return filepath.Join(dataDir, runtimeDiscoveryFilename)
}

func writeRuntimeDiscovery(dataDir string, record runtimeDiscoveryRecord) (string, error) {
	record.Schema = runtimeDiscoverySchema
	if err := validateRuntimeDiscovery(record); err != nil {
		return "", err
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return "", fmt.Errorf("encoding runtime discovery: %w", err)
	}
	raw = append(raw, '\n')
	path := runtimeDiscoveryPath(dataDir)
	temp, err := os.CreateTemp(dataDir, ".runtime-*.tmp")
	if err != nil {
		return "", fmt.Errorf("creating runtime discovery: %w", err)
	}
	tempPath := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return "", fmt.Errorf("securing runtime discovery: %w", err)
	}
	if _, err := temp.Write(raw); err != nil {
		_ = temp.Close()
		return "", fmt.Errorf("writing runtime discovery: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return "", fmt.Errorf("syncing runtime discovery: %w", err)
	}
	if err := temp.Close(); err != nil {
		return "", fmt.Errorf("closing runtime discovery: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return "", fmt.Errorf("publishing runtime discovery: %w", err)
	}
	cleanup = false
	return path, nil
}

func readRuntimeDiscovery(path string) (runtimeDiscoveryRecord, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return runtimeDiscoveryRecord{}, err
	}
	var record runtimeDiscoveryRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return runtimeDiscoveryRecord{}, fmt.Errorf("decoding runtime discovery: %w", err)
	}
	if err := validateRuntimeDiscovery(record); err != nil {
		return runtimeDiscoveryRecord{}, err
	}
	return record, nil
}

func validateRuntimeDiscovery(record runtimeDiscoveryRecord) error {
	if record.Schema != runtimeDiscoverySchema {
		return errors.New("unsupported runtime discovery schema")
	}
	if strings.TrimSpace(record.InstanceID) == "" {
		return errors.New("runtime discovery is missing an instance identifier")
	}
	host, portText, err := net.SplitHostPort(record.Address)
	if err != nil {
		return errors.New("runtime discovery has an invalid address")
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
	default:
		return errors.New("runtime discovery address must be loopback")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return errors.New("runtime discovery has an invalid port")
	}
	if record.PID <= 0 {
		return errors.New("runtime discovery is missing a process identifier")
	}
	return nil
}

func runtimeDiscoveryURL(record runtimeDiscoveryRecord) string {
	return "http://" + record.Address
}

func probeRuntimeDiscovery(ctx context.Context, path string) (runtimeDiscoveryRecord, bool) {
	record, err := readRuntimeDiscovery(path)
	if err != nil {
		return runtimeDiscoveryRecord{}, false
	}
	probeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(
		probeCtx,
		http.MethodGet,
		runtimeDiscoveryURL(record)+"/healthz",
		nil,
	)
	if err != nil {
		return runtimeDiscoveryRecord{}, false
	}
	request.Header.Set("Accept", "application/json")
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return runtimeDiscoveryRecord{}, false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return runtimeDiscoveryRecord{}, false
	}
	var health struct {
		Service    string `json:"service"`
		Status     string `json:"status"`
		InstanceID string `json:"instanceId"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<10)).Decode(&health); err != nil {
		return runtimeDiscoveryRecord{}, false
	}
	if health.Service != "openmailx" || health.Status != "ok" || health.InstanceID != record.InstanceID {
		return runtimeDiscoveryRecord{}, false
	}
	return record, true
}

func waitRuntimeDiscovery(
	ctx context.Context,
	path string,
	timeout time.Duration,
) (runtimeDiscoveryRecord, bool) {
	deadline := time.Now().Add(timeout)
	for {
		if record, ok := probeRuntimeDiscovery(ctx, path); ok {
			return record, true
		}
		if ctx.Err() != nil || !time.Now().Before(deadline) {
			return runtimeDiscoveryRecord{}, false
		}
		wait := time.Until(deadline)
		if wait > runtimeDiscoveryRetryInterval {
			wait = runtimeDiscoveryRetryInterval
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return runtimeDiscoveryRecord{}, false
		case <-timer.C:
		}
	}
}

func removeRuntimeDiscovery(path, instanceID string) error {
	record, err := readRuntimeDiscovery(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || record.InstanceID != instanceID {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing runtime discovery: %w", err)
	}
	return nil
}
