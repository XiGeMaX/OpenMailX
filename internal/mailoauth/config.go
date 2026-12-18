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

type fileConfig struct {
	Gmail struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	} `json:"gmail"`
	Microsoft struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
		Tenant       string `json:"tenant"`
	} `json:"microsoft"`
}

// LoadConfig reads optional provider registration details from <dataDir>/oauth.json
// and then applies environment overrides. Client IDs are not credentials; PKCE remains
// the authorization-code protection for every desktop and headless installation.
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

	config := Config{
		Gmail: ProviderConfig{
			ClientID:     firstNonEmpty(os.Getenv("OPENMAILX_GMAIL_CLIENT_ID"), file.Gmail.ClientID),
			ClientSecret: firstNonEmpty(os.Getenv("OPENMAILX_GMAIL_CLIENT_SECRET"), file.Gmail.ClientSecret),
		},
		Microsoft: ProviderConfig{
			ClientID:     firstNonEmpty(os.Getenv("OPENMAILX_MICROSOFT_CLIENT_ID"), file.Microsoft.ClientID),
			ClientSecret: firstNonEmpty(os.Getenv("OPENMAILX_MICROSOFT_CLIENT_SECRET"), file.Microsoft.ClientSecret),
			Tenant:       firstNonEmpty(os.Getenv("OPENMAILX_MICROSOFT_TENANT"), file.Microsoft.Tenant),
		},
	}
	config.Gmail.ClientID = strings.TrimSpace(config.Gmail.ClientID)
	config.Gmail.ClientSecret = strings.TrimSpace(config.Gmail.ClientSecret)
	config.Microsoft.ClientID = strings.TrimSpace(config.Microsoft.ClientID)
	config.Microsoft.ClientSecret = strings.TrimSpace(config.Microsoft.ClientSecret)
	config.Microsoft.Tenant = strings.TrimSpace(config.Microsoft.Tenant)
	if config.Microsoft.Tenant == "" {
		config.Microsoft.Tenant = "common"
	}
	if err := validateTenant(config.Microsoft.Tenant); err != nil {
		return Config{}, err
	}
	return config, nil
}

func firstNonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}
