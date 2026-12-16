package security

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zalando/go-keyring"
)

type KeySource interface {
	LoadOrCreate(profileID string) ([]byte, error)
}

type SystemKeySource struct {
	DataDir string
	Service string
}

func (s SystemKeySource) LoadOrCreate(profileID string) ([]byte, error) {
	if env := strings.TrimSpace(os.Getenv("OPENMAILX_DATA_KEY")); env != "" {
		key, err := base64.RawStdEncoding.DecodeString(env)
		if err != nil || len(key) != 32 {
			return nil, errors.New("OPENMAILX_DATA_KEY must be a base64-encoded 32-byte key")
		}
		return key, nil
	}

	service := s.Service
	if service == "" {
		service = "app.openmailx.desktop"
	}
	if encoded, err := keyring.Get(service, profileID); err == nil {
		key, decodeErr := base64.RawStdEncoding.DecodeString(encoded)
		if decodeErr == nil && len(key) == 32 {
			return key, nil
		}
	}

	// Linux installations without a Secret Service still need a deterministic
	// unlock path. The fallback file is owner-only and lives inside the profile.
	fallback := filepath.Join(s.DataDir, "profile.key")
	if encoded, err := os.ReadFile(fallback); err == nil {
		key, decodeErr := base64.RawStdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
		if decodeErr == nil && len(key) == 32 {
			return key, nil
		}
	}

	key, err := RandomBytes(32)
	if err != nil {
		return nil, err
	}
	encoded := base64.RawStdEncoding.EncodeToString(key)
	if err := keyring.Set(service, profileID, encoded); err == nil {
		return key, nil
	}
	if err := os.MkdirAll(s.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating profile directory: %w", err)
	}
	if err := os.WriteFile(fallback, []byte(encoded+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("writing fallback profile key: %w", err)
	}
	return key, nil
}

type StaticKeySource struct {
	Key []byte
}

func (s StaticKeySource) LoadOrCreate(string) ([]byte, error) {
	if len(s.Key) != 32 {
		return nil, errors.New("static key must contain exactly 32 bytes")
	}
	return append([]byte(nil), s.Key...), nil
}
