package service

import (
	"testing"

	"github.com/openmailx/openmailx/internal/model"
)

func TestDiscoverMailboxKnownProvidersAndPresets(t *testing.T) {
	app := newTestService(t, false)
	user := app.UserPrincipal()
	presets := app.MailPresets()
	if len(presets) < 9 {
		t.Fatalf("mail presets = %d, want at least 9", len(presets))
	}
	for _, test := range []struct {
		email      string
		providerID string
		authType   string
		imapHost   string
		smtpHost   string
	}{
		{"person@gmail.com", "gmail", "password", "imap.gmail.com", "smtp.gmail.com"},
		{"person@outlook.com", "microsoft", "oauth2", "outlook.office365.com", "smtp.office365.com"},
		{"person@icloud.com", "icloud", "password", "imap.mail.me.com", "smtp.mail.me.com"},
	} {
		result, err := app.DiscoverMailbox(t.Context(), user, test.email)
		requireNoError(t, err)
		if result.ProviderID != test.providerID || result.AuthType != test.authType ||
			result.IMAPHost != test.imapHost || result.SMTPHost != test.smtpHost ||
			result.Source != "known" {
			t.Fatalf("discovery %s = %+v", test.email, result)
		}
	}
	_, err := app.DiscoverMailbox(t.Context(), user, "invalid-address")
	requireErrorCode(t, err, "VALIDATION_ERROR")
	apiPrincipal := createGrant(t, app, model.TierBasic)
	_, err = app.DiscoverMailbox(t.Context(), apiPrincipal, "person@gmail.com")
	requireErrorCode(t, err, "FORBIDDEN")
}
