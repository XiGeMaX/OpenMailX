package service

import (
	"testing"

	"github.com/openmailx/openmailx/internal/model"
)

func TestCompleteMcpManagesOwnSettingsButCannotReadWholeProfileBackups(t *testing.T) {
	app := newTestService(t, true)
	principal := createGrant(t, app, model.TierComplete)
	setting, err := app.UpdateSetting(t.Context(), principal, "mail.page_size", "80")
	requireNoError(t, err)
	if setting.Value != "80" {
		t.Fatalf("setting value = %q, want 80", setting.Value)
	}
	settings, err := app.ListSettings(t.Context(), principal)
	requireNoError(t, err)
	if len(settings) != 1 || settings[0].Key != "mail.page_size" {
		t.Fatalf("unexpected settings: %+v", settings)
	}
	_, err = app.UpdateSetting(t.Context(), principal, "Bad Key", "value")
	requireErrorCode(t, err, "VALIDATION_ERROR")

	_, err = app.CreateBackup(t.Context(), principal)
	requireErrorCode(t, err, "FORBIDDEN")

	backup, err := app.CreateBackup(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if !backup.Verified || !backup.Encrypted {
		t.Fatalf("backup was not verified and encrypted: %+v", backup)
	}
	backups, err := app.ListBackups(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(backups) != 1 || backups[0].Filename != backup.Filename {
		t.Fatalf("unexpected backups: %+v", backups)
	}
	audit, err := app.ListAudit(t.Context(), principal, 20)
	requireNoError(t, err)
	if len(audit) == 0 {
		t.Fatal("management actions did not produce audit events")
	}
}

func TestMailContentPolicySettingOnlyAcceptsSupportedModes(t *testing.T) {
	app := newTestService(t, false)
	principal := app.UserPrincipal()
	for _, mode := range []string{"allow_all", "limit_trackers", "block_remote"} {
		setting, err := app.UpdateSetting(t.Context(), principal, settingMailContentPolicy, mode)
		requireNoError(t, err)
		if setting.Value != mode {
			t.Fatalf("content policy = %q, want %q", setting.Value, mode)
		}
	}
	_, err := app.UpdateSetting(t.Context(), principal, settingMailContentPolicy, "load_everything")
	requireErrorCode(t, err, "VALIDATION_ERROR")
	settings, err := app.ListSettings(t.Context(), principal)
	requireNoError(t, err)
	if len(settings) != 1 || settings[0].Key != settingMailContentPolicy || settings[0].Value != "block_remote" {
		t.Fatalf("invalid content policy changed persisted settings: %+v", settings)
	}
}

func TestCompleteMcpCredentialRevocationNeedsDesktopApproval(t *testing.T) {
	app := newTestService(t, true)
	principal := createGrant(t, app, model.TierComplete)
	token, err := app.CreateApiToken(t.Context(), app.UserPrincipal(), CreateApiTokenInput{
		Name: "to revoke", Scopes: []string{"mail.read"},
	})
	requireNoError(t, err)

	err = app.RevokeApiToken(t.Context(), principal, token.Token.ID)
	requireErrorCode(t, err, "DESKTOP_APPROVAL_REQUIRED")
	approvals, err := app.ListApprovals(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(approvals) != 1 || approvals[0].Kind != "api_token.revoke" {
		t.Fatalf("revocation approval was not queued: %+v", approvals)
	}
	_, err = app.DecideApproval(t.Context(), app.UserPrincipal(), approvals[0].ID, true)
	requireNoError(t, err)
	requireNoError(t, app.RevokeApiToken(t.Context(), principal, token.Token.ID))
	_, err = app.AuthenticateApiToken(t.Context(), token.Value)
	requireErrorCode(t, err, "UNAUTHORIZED")
}
