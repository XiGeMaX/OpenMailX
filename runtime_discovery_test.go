package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
	"time"
)

func TestRuntimeDiscoveryRoundTripAndOwnershipOnRemove(t *testing.T) {
	dataDir := t.TempDir()
	path, err := writeRuntimeDiscovery(dataDir, runtimeDiscoveryRecord{
		InstanceID: "runtime_test",
		Address:    "127.0.0.1:49231",
		PID:        os.Getpid(),
		Version:    "test",
		StartedAt:  "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("writeRuntimeDiscovery: %v", err)
	}
	if want := filepath.Join(dataDir, runtimeDiscoveryFilename); path != want {
		t.Fatalf("runtime discovery path = %q, want %q", path, want)
	}
	if goruntime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("runtime discovery permissions = %o, want 600", got)
		}
	}
	record, err := readRuntimeDiscovery(path)
	if err != nil {
		t.Fatalf("readRuntimeDiscovery: %v", err)
	}
	if record.InstanceID != "runtime_test" || record.Address != "127.0.0.1:49231" || record.Schema != runtimeDiscoverySchema {
		t.Fatalf("runtime discovery record = %+v", record)
	}
	if err := removeRuntimeDiscovery(path, "runtime_other"); err != nil {
		t.Fatalf("remove foreign runtime discovery: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("foreign runtime discovery was removed: %v", err)
	}
	if err := removeRuntimeDiscovery(path, "runtime_test"); err != nil {
		t.Fatalf("removeRuntimeDiscovery: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("runtime discovery still exists after close: %v", err)
	}
}

func TestRuntimeDiscoveryRejectsInvalidRecords(t *testing.T) {
	tests := []runtimeDiscoveryRecord{
		{Schema: 2, InstanceID: "runtime_test", Address: "127.0.0.1:49231", PID: 1},
		{Schema: 1, Address: "127.0.0.1:49231", PID: 1},
		{Schema: 1, InstanceID: "runtime_test", Address: "example.com:49231", PID: 1},
		{Schema: 1, InstanceID: "runtime_test", Address: "127.0.0.1:70000", PID: 1},
		{Schema: 1, InstanceID: "runtime_test", Address: "127.0.0.1:49231", PID: 0},
	}
	for _, record := range tests {
		if err := validateRuntimeDiscovery(record); err == nil {
			t.Fatalf("validateRuntimeDiscovery(%+v) unexpectedly succeeded", record)
		}
	}
}

func TestProbeRuntimeDiscoveryMatchesTheRunningInstance(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	const instanceID = "runtime_live"
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"service":    "openmailx",
			"status":     "ok",
			"instanceId": instanceID,
		})
	})}
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = server.Close()
	})

	path, err := writeRuntimeDiscovery(t.TempDir(), runtimeDiscoveryRecord{
		InstanceID: instanceID,
		Address:    listener.Addr().String(),
		PID:        os.Getpid(),
	})
	if err != nil {
		t.Fatal(err)
	}
	record, ok := probeRuntimeDiscovery(context.Background(), path)
	if !ok || record.InstanceID != instanceID {
		t.Fatalf("probeRuntimeDiscovery() = %+v, %v", record, ok)
	}

	if _, err := writeRuntimeDiscovery(filepath.Dir(path), runtimeDiscoveryRecord{
		InstanceID: "runtime_stale",
		Address:    listener.Addr().String(),
		PID:        os.Getpid(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := probeRuntimeDiscovery(context.Background(), path); ok {
		t.Fatal("stale runtime discovery matched a different running instance")
	}
}

func TestWaitRuntimeDiscoveryAllowsStartupPublication(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	const instanceID = "runtime_delayed"
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"service":    "openmailx",
			"status":     "ok",
			"instanceId": instanceID,
		})
	})}
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = server.Close()
	})

	dataDir := t.TempDir()
	path := runtimeDiscoveryPath(dataDir)
	published := make(chan struct{})
	go func() {
		defer close(published)
		time.Sleep(runtimeDiscoveryRetryInterval)
		_, _ = writeRuntimeDiscovery(dataDir, runtimeDiscoveryRecord{
			InstanceID: instanceID,
			Address:    listener.Addr().String(),
			PID:        os.Getpid(),
		})
	}()

	record, ok := waitRuntimeDiscovery(
		context.Background(),
		path,
		time.Second,
	)
	<-published
	if !ok || record.InstanceID != instanceID {
		t.Fatalf("waitRuntimeDiscovery() = %+v, %v", record, ok)
	}
}
