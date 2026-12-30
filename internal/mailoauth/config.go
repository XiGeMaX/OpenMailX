package mailoauth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const configFilename = "oauth.json"

// These values are populated for official builds so a packaged desktop app can
// offer Microsoft browser sign-in without asking the user to create or edit
// oauth.json. A local oauth.json file and environment variables remain
// deployment-level overrides.
var (
	bundledMicrosoftClientID string
	bundledMicrosoftSecret   string
	bundledMicrosoftTenant   string
)

type fileConfig struct {
	CallbackURL string `json:"callbackUrl"`
	Microsoft   struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
		Tenant       string `json:"tenant"`
	} `json:"microsoft"`
	// LegacyGmail is the OAuth client registration OpenMailX 0.6.0 and earlier
	// wrote for Gmail. Gmail mailboxes now sign in with app passwords, so the
	// block is accepted and ignored: an oauth.json left behind by an earlier
	// version must never keep the local service from starting.
	LegacyGmail json.RawMessage `json:"gmail"`
}

// LoadConfig reads Microsoft OAuth client registration details in this order:
// <dataDir>/oauth.json, environment variables, then registrations embedded in
// an official build. Client IDs are public identifiers. Public clients use
// PKCE without a secret; self-hosted confidential clients may provide one.
func LoadConfig(dataDir string) (Config, error) {
	var file fileConfig
	path := filepath.Join(dataDir, configFilename)
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&file); err != nil {
			return Config{}, fmt.Errorf("reading %s: %w", configFilename, err)
		}
		if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			if err == nil {
				err = errors.New("multiple JSON values are not allowed")
			}
			return Config{}, fmt.Errorf("reading %s: %w", configFilename, err)
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return Config{}, fmt.Errorf("reading %s: %w", configFilename, err)
	}
	return resolveConfig(file)
}

// DefaultConfig resolves Microsoft OAuth client registration from environment
// variables and the values embedded at build time only. It lets a caller keep
// Microsoft sign-in working from the official bundled client when an oauth.json
// left on disk is unreadable or invalid.
func DefaultConfig() Config {
	config, err := resolveConfig(fileConfig{})
	if err != nil {
		return Config{}
	}
	return config
}

func resolveConfig(file fileConfig) (Config, error) {
	config := Config{
		CallbackURL: firstConfigured(file.CallbackURL, os.Getenv("OPENMAILX_OAUTH_CALLBACK_URL")),
		Microsoft: ProviderConfig{
			ClientID:     firstConfigured(file.Microsoft.ClientID, os.Getenv("OPENMAILX_MICROSOFT_CLIENT_ID"), bundledMicrosoftClientID),
			ClientSecret: firstConfigured(file.Microsoft.ClientSecret, os.Getenv("OPENMAILX_MICROSOFT_CLIENT_SECRET"), bundledMicrosoftSecret),
			Tenant:       firstConfigured(file.Microsoft.Tenant, os.Getenv("OPENMAILX_MICROSOFT_TENANT"), bundledMicrosoftTenant),
		},
	}
	config.Microsoft.ClientID = strings.TrimSpace(config.Microsoft.ClientID)
	config.Microsoft.ClientSecret = strings.TrimSpace(config.Microsoft.ClientSecret)
	config.Microsoft.Tenant = strings.TrimSpace(config.Microsoft.Tenant)
	config.CallbackURL = strings.TrimSpace(config.CallbackURL)
	if config.Microsoft.Tenant == "" {
		config.Microsoft.Tenant = "common"
	}
	if err := validateTenant(config.Microsoft.Tenant); err != nil {
		return Config{}, err
	}
	if err := ValidateCallbackURL(config.CallbackURL); err != nil {
		return Config{}, fmt.Errorf("validating OAuth callback URL: %w", err)
	}
	return config, nil
}

func firstConfigured(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
