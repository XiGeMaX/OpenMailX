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
		oauth      string
		imapHost   string
		smtpHost   string
	}{
		{"person@gmail.com", "gmail", "gmail", "imap.gmail.com", "smtp.gmail.com"},
		{"person@outlook.com", "microsoft", "microsoft", "outlook.office365.com", "smtp.office365.com"},
		{"person@icloud.com", "icloud", "", "imap.mail.me.com", "smtp.mail.me.com"},
	} {
		result, err := app.DiscoverMailbox(t.Context(), user, test.email)
		requireNoError(t, err)
		if result.ProviderID != test.providerID || result.OAuthProvider != test.oauth ||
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

func TestMicrosoftPasswordConnectionIsRejected(t *testing.T) {
	app := newTestService(t, false)
	user := app.UserPrincipal()
	for _, input := range []IMAPConnectionInput{
		{
			Name: "Outlook", Email: "person@outlook.com", Accent: "#2563d9",
			IMAPHost: "outlook.office365.com", IMAPPort: 993, IMAPSecurity: "tls",
			IMAPUsername: "person@outlook.com", IMAPPassword: "password",
			SMTPHost: "smtp.office365.com", SMTPPort: 587, SMTPSecurity: "starttls",
			SMTPUsername: "person@outlook.com", SMTPPassword: "password",
			SyncIntervalMinutes: 5, SyncMessageLimit: 100,
		},
		{
			Name: "Consumer", Email: "person@outlook.com", Accent: "#2563d9",
			IMAPHost: "outlook.office365.com", IMAPPort: 993, IMAPSecurity: "tls",
			IMAPUsername: "person@outlook.com", IMAPPassword: "password",
			SMTPHost: "smtp-mail.outlook.com", SMTPPort: 587, SMTPSecurity: "starttls",
			SMTPUsername: "person@outlook.com", SMTPPassword: "password",
			SyncIntervalMinutes: 5, SyncMessageLimit: 100,
		},
	} {
		_, _, err := app.CreateIMAPAccount(t.Context(), user, input)
		requireErrorCode(t, err, "MICROSOFT_DEVICE_CODE_ONLY")
	}
}
