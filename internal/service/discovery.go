package service

import (
	"context"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/maildiscovery"
	"github.com/openmailx/openmailx/internal/model"
)

// MailPresets returns the server-side provider presets shared by the desktop
// and web connection dialogs.
func (s *Service) MailPresets() []maildiscovery.Preset {
	return maildiscovery.Presets()
}

// DiscoverMailbox returns the recommended sign-in method and servers for an
// address. Discovery is read-only and never sends credentials to the provider.
func (s *Service) DiscoverMailbox(
	ctx context.Context,
	principal model.Principal,
	email string,
) (maildiscovery.Result, error) {
	if principal.Kind != "user" {
		return maildiscovery.Result{}, apperrors.ErrForbidden
	}
	email = strings.TrimSpace(email)
	if email == "" || len(email) > 320 {
		return maildiscovery.Result{}, invalidField("email", "Enter a valid email address.")
	}
	discoveryCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	result, err := s.mailDiscovery.Discover(discoveryCtx, email)
	if err != nil {
		return maildiscovery.Result{}, invalidField("email", "Enter a valid email address.")
	}
	return result, nil
}
