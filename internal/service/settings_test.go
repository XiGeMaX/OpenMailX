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

func TestMailSyncIntervalSettingValidatesAndPersistsMinutes(t *testing.T) {
	app := newTestService(t, false)
	principal := app.UserPrincipal()
	setting, err := app.UpdateSetting(t.Context(), principal, settingMailSyncInterval, "15")
	requireNoError(t, err)
	if setting.Value != "15" {
		t.Fatalf("sync interval = %q, want 15", setting.Value)
	}
	for _, value := range []string{"", "0", "-1", "1441", "2.5", "two", "02", "+2"} {
		_, err := app.UpdateSetting(t.Context(), principal, settingMailSyncInterval, value)
		requireErrorCode(t, err, "VALIDATION_ERROR")
	}
	other := model.Principal{
		Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleAdmin, Now: app.clock,
	}
	_, err = app.UpdateSetting(t.Context(), other, settingMailSyncInterval, "45")
	requireNoError(t, err)

	settings, err := app.ListSettings(t.Context(), principal)
	requireNoError(t, err)
	if len(settings) != 1 || settings[0].Key != settingMailSyncInterval || settings[0].Value != "15" {
		t.Fatalf("invalid values changed persisted sync settings: %+v", settings)
	}
	otherSettings, err := app.ListSettings(t.Context(), other)
	requireNoError(t, err)
	if len(otherSettings) != 1 || otherSettings[0].Value != "45" {
		t.Fatalf("sync setting leaked to another user: %+v", otherSettings)
	}
}

func TestMailSyncIntervalControlsAutomaticSchedule(t *testing.T) {
	app := newTestService(t, false)
	principal := app.UserPrincipal()
	account, err := app.CreateAccount(t.Context(), principal, model.Account{
		Provider: "imap",
		Name:     "Scheduled mailbox",
		Email:    "scheduled@example.test",
	})
	requireNoError(t, err)
	now := formatTime(testEpoch)
	_, err = app.store.DB().ExecContext(t.Context(), `INSERT INTO account_connections(
		account_id, imap_host, imap_port, imap_security, imap_username,
		smtp_host, smtp_port, smtp_security, smtp_username, next_sync_at, created_at, updated_at
	) VALUES (?, 'imap.example.test', 993, 'tls', 'mailbox',
		'smtp.example.test', 465, 'tls', 'mailbox', ?, ?, ?)`,
		account.ID, now, now, now)
	requireNoError(t, err)

	app.finishAccountSync(t.Context(), account.ID, nil, true)
	connection, err := app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.NextSyncAt == nil || !connection.NextSyncAt.Equal(testEpoch.Add(2*time.Minute)) {
		t.Fatalf("default next sync = %v, want %v", connection.NextSyncAt, testEpoch.Add(2*time.Minute))
	}

	_, err = app.UpdateSetting(t.Context(), principal, settingMailSyncInterval, "17")
	requireNoError(t, err)
	connection, err = app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.NextSyncAt == nil || !connection.NextSyncAt.Equal(testEpoch.Add(17*time.Minute)) {
		t.Fatalf("rescheduled next sync = %v, want %v", connection.NextSyncAt, testEpoch.Add(17*time.Minute))
	}

	app.finishAccountSync(t.Context(), account.ID, nil, true)
	connection, err = app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.NextSyncAt == nil || !connection.NextSyncAt.Equal(testEpoch.Add(17*time.Minute)) {
		t.Fatalf("custom next sync = %v, want %v", connection.NextSyncAt, testEpoch.Add(17*time.Minute))
	}

	_, err = app.store.DB().ExecContext(t.Context(), `UPDATE account_connections
		SET sync_interval_minutes = 9, sync_message_limit = 1400 WHERE account_id = ?`, account.ID)
	requireNoError(t, err)
	_, err = app.UpdateSetting(t.Context(), principal, settingMailSyncInterval, "29")
	requireNoError(t, err)
	connection, err = app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.NextSyncAt == nil || !connection.NextSyncAt.Equal(testEpoch.Add(17*time.Minute)) ||
		connection.SyncIntervalMinutes != 9 || connection.SyncMessageLimit != 1400 {
		t.Fatalf("account override was rescheduled by the global setting: %+v", connection)
	}
	app.finishAccountSync(t.Context(), account.ID, nil, true)
	connection, err = app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.NextSyncAt == nil || !connection.NextSyncAt.Equal(testEpoch.Add(9*time.Minute)) {
		t.Fatalf("account override next sync = %v, want %v", connection.NextSyncAt, testEpoch.Add(9*time.Minute))
	}

	app.finishAccountSync(t.Context(), account.ID, errors.New("network timeout"), false)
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
