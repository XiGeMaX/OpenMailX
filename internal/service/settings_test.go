package service

import (
	"errors"
	"testing"
	"time"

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

func TestLogoLockGestureSettingOnlyAcceptsSupportedStates(t *testing.T) {
	app := newTestService(t, false)
	principal := app.UserPrincipal()
	for _, value := range []string{"enabled", "disabled"} {
		setting, err := app.UpdateSetting(t.Context(), principal, settingLogoLockGesture, value)
		requireNoError(t, err)
		if setting.Value != value {
			t.Fatalf("logo lock setting = %q, want %q", setting.Value, value)
		}
	}
	_, err := app.UpdateSetting(t.Context(), principal, settingLogoLockGesture, "default")
	requireErrorCode(t, err, "VALIDATION_ERROR")
	settings, err := app.ListSettings(t.Context(), principal)
	requireNoError(t, err)
	if len(settings) != 1 || settings[0].Key != settingLogoLockGesture || settings[0].Value != "disabled" {
		t.Fatalf("invalid logo lock setting changed persisted settings: %+v", settings)
	}
}

func TestAppearanceSyncSettingOnlyAcceptsSupportedStates(t *testing.T) {
	app := newTestService(t, false)
	principal := app.UserPrincipal()
	for _, value := range []string{"enabled", "disabled"} {
		setting, err := app.UpdateSetting(t.Context(), principal, settingAppearanceSync, value)
		requireNoError(t, err)
		if setting.Value != value {
			t.Fatalf("appearance sync setting = %q, want %q", setting.Value, value)
		}
	}
	_, err := app.UpdateSetting(t.Context(), principal, settingAppearanceSync, "sometimes")
	requireErrorCode(t, err, "VALIDATION_ERROR")
	settings, err := app.ListSettings(t.Context(), principal)
	requireNoError(t, err)
	if len(settings) != 1 || settings[0].Key != settingAppearanceSync || settings[0].Value != "disabled" {
		t.Fatalf("invalid appearance sync setting changed persisted settings: %+v", settings)
	}
}

func TestMailSyncIntervalControlsAutomaticSchedule(t *testing.T) {
	app := newTestService(t, false)
	principal := app.UserPrincipal()
	account := createTestAccount(t, app, principal, "imap", "Scheduled mailbox", "scheduled@example.test", "")
	now := formatTime(testEpoch)
	_, err := app.store.DB().ExecContext(t.Context(), `INSERT INTO account_connections(
		account_id, imap_host, imap_port, imap_security, imap_username,
		smtp_host, smtp_port, smtp_security, smtp_username, next_sync_at, created_at, updated_at
	) VALUES (?, 'imap.example.test', 993, 'tls', 'mailbox',
		'smtp.example.test', 465, 'tls', 'mailbox', ?, ?, ?)`,
		account.ID, now, now, now)
	requireNoError(t, err)

	app.finishAccountSync(t.Context(), account.ID, nil, true, false)
	connection, err := app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.NextSyncAt == nil || !connection.NextSyncAt.Equal(testEpoch.Add(2*time.Minute)) {
		t.Fatalf("default next sync = %v, want %v", connection.NextSyncAt, testEpoch.Add(2*time.Minute))
	}

	interval := 17
	limit := 1400
	updated, err := app.UpdateAccountSettings(t.Context(), principal, account.ID, AccountSettingsInput{
		SyncIntervalMinutes: &interval, SyncMessageLimit: &limit,
	})
	requireNoError(t, err)
	if updated.SyncIntervalMinutes != 17 || updated.SyncMessageLimit != 1400 ||
		updated.NextSyncAt == nil || !updated.NextSyncAt.Equal(testEpoch.Add(17*time.Minute)) {
		t.Fatalf("account settings = %+v", updated)
	}

	app.finishAccountSync(t.Context(), account.ID, nil, true, false)
	connection, err = app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.NextSyncAt == nil || !connection.NextSyncAt.Equal(testEpoch.Add(17*time.Minute)) {
		t.Fatalf("custom next sync = %v, want %v", connection.NextSyncAt, testEpoch.Add(17*time.Minute))
	}

	app.finishAccountSync(t.Context(), account.ID, errors.New("network timeout"), false, false)
	connection, err = app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.NextSyncAt == nil || !connection.NextSyncAt.Equal(testEpoch.Add(5*time.Minute)) {
		t.Fatalf("retry next sync = %v, want %v", connection.NextSyncAt, testEpoch.Add(5*time.Minute))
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

func TestUpdateAccountSettingsStoresPerAccountDeleteBehavior(t *testing.T) {
	app := newTestService(t, false)
	principal := app.UserPrincipal()
	account := createTestAccount(t, app, principal, "imap", "Policy mailbox", "policy@example.test", "")
	now := formatTime(testEpoch)
	_, err := app.store.DB().ExecContext(t.Context(), `INSERT INTO account_connections(
		account_id, imap_host, imap_port, imap_security, imap_username,
		smtp_host, smtp_port, smtp_security, smtp_username, next_sync_at, created_at, updated_at
	) VALUES (?, 'imap.example.test', 993, 'tls', 'mailbox',
		'smtp.example.test', 465, 'tls', 'mailbox', ?, ?, ?)`,
		account.ID, now, now, now)
	requireNoError(t, err)

	connection, err := app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.DeleteBehavior != "ask" {
		t.Fatalf("default delete behavior = %q, want ask", connection.DeleteBehavior)
	}

	behavior := "server"
	updated, err := app.UpdateAccountSettings(t.Context(), principal, account.ID, AccountSettingsInput{
		DeleteBehavior: &behavior,
	})
	requireNoError(t, err)
	if updated.DeleteBehavior != "server" ||
		updated.SyncIntervalMinutes != defaultMailSyncMinutes ||
		updated.SyncMessageLimit != defaultMessagesPerRun {
		t.Fatalf("updated account settings = %+v", updated)
	}

	invalid := "everywhere"
	_, err = app.UpdateAccountSettings(t.Context(), principal, account.ID, AccountSettingsInput{
		DeleteBehavior: &invalid,
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")
	tooFast := 0
	_, err = app.UpdateAccountSettings(t.Context(), principal, account.ID, AccountSettingsInput{
		SyncIntervalMinutes: &tooFast,
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")
	tooMany := 9000
	_, err = app.UpdateAccountSettings(t.Context(), principal, account.ID, AccountSettingsInput{
		SyncMessageLimit: &tooMany,
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")

	connection, err = app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.DeleteBehavior != "server" {
		t.Fatalf("rejected update changed delete behavior: %+v", connection)
	}
}
