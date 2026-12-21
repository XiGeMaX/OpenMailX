//go:build fnos

package fnos

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
)

const maxNetworkConfigBytes = 64 << 10

type Paths struct {
	AppDest string
	PkgEtc  string
	PkgVar  string
	PkgTmp  string
	PkgHome string
}

func LoadPaths() (Paths, error) {
	paths := Paths{
		AppDest: os.Getenv("TRIM_APPDEST"),
		PkgEtc:  os.Getenv("TRIM_PKGETC"),
		PkgVar:  os.Getenv("TRIM_PKGVAR"),
		PkgTmp:  os.Getenv("TRIM_PKGTMP"),
		PkgHome: os.Getenv("TRIM_PKGHOME"),
	}
	for name, value := range map[string]string{
		"TRIM_APPDEST": paths.AppDest,
		"TRIM_PKGETC":  paths.PkgEtc,
		"TRIM_PKGVAR":  paths.PkgVar,
		"TRIM_PKGTMP":  paths.PkgTmp,
		"TRIM_PKGHOME": paths.PkgHome,
	} {
		if value == "" || strings.IndexByte(value, 0) >= 0 || !filepath.IsAbs(value) {
			return Paths{}, fmt.Errorf("%s must be an absolute runtime path", name)
		}
	}
	return paths, nil
}

func (p Paths) SocketPath() string {
	return filepath.Join(p.AppDest, "app.sock")
}

func (p Paths) NetworkConfigPath() string {
	return filepath.Join(p.PkgEtc, "network.json")
}

func (p Paths) DataDirectory() string {
	return filepath.Join(p.PkgHome, "data")
}

func (p Paths) NotificationLogPath() string {
	return filepath.Join(p.PkgVar, "openmailx.log")
}

type networkConfig struct {
	BindAddress string `json:"bind_address"`
	ServicePort int    `json:"service_port"`
}

// LoadNetworkConfig returns enabled=false for an absent, partial, malformed,
// or invalid configuration. Callers keep the gateway listener running and do
// not mount standalone API routes unless a TCP listener was opened.
func LoadNetworkConfig(path string) (config networkConfig, enabled bool, err error) {
	info, statErr := os.Lstat(path)
	if errors.Is(statErr, os.ErrNotExist) {
		return networkConfig{}, false, nil
	}
	if statErr != nil {
		return networkConfig{}, false, fmt.Errorf("reading network configuration: %w", statErr)
	}
	if !info.Mode().IsRegular() {
		return networkConfig{}, false, errors.New("network configuration must be a regular file")
	}
	if info.Size() > maxNetworkConfigBytes {
		return networkConfig{}, false, errors.New("network configuration is too large")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return networkConfig{}, false, fmt.Errorf("reading network configuration: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return networkConfig{}, false, errors.New("network configuration is not valid JSON")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return networkConfig{}, false, errors.New("network configuration contains trailing data")
	}
	return validateNetworkConfig(config)
}

func validateNetworkConfig(config networkConfig) (networkConfig, bool, error) {
	config.BindAddress = strings.TrimSpace(config.BindAddress)
	if config.BindAddress == "" && config.ServicePort == 0 {
		return networkConfig{}, false, nil
	}
	if config.BindAddress == "" || config.ServicePort < 1 || config.ServicePort > 65535 {
		return networkConfig{}, false, errors.New("network configuration must set both bind_address and a service_port from 1 to 65535")
	}
	if net.ParseIP(config.BindAddress) == nil {
		return networkConfig{}, false, errors.New("network bind_address must be an IP address")
	}
	return config, true, nil
}

func (c networkConfig) ListenAddress() string {
	return net.JoinHostPort(c.BindAddress, fmt.Sprintf("%d", c.ServicePort))
}

func writeNetworkConfig(path string, config networkConfig) error {
	normalized, _, err := validateNetworkConfig(config)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding network configuration: %w", err)
	}
	data = append(data, '\n')

	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".network.json.*")
	if err != nil {
		return fmt.Errorf("creating temporary network configuration: %w", err)
	}
	temporaryPath := temporary.Name()
	removeTemporary := true
	defer func() {
		if removeTemporary {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("securing temporary network configuration: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("writing temporary network configuration: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("syncing temporary network configuration: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("closing temporary network configuration: %w", err)
	}
	// Rename replaces the destination entry itself, so an existing symlink is
	// never followed or allowed to redirect this write.
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("replacing network configuration: %w", err)
	}
	removeTemporary = false
	if directoryHandle, openErr := os.Open(directory); openErr == nil {
		_ = directoryHandle.Sync()
		_ = directoryHandle.Close()
	}
	return nil
}
