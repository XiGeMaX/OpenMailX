package service

import (
	"testing"

	"github.com/openmailx/openmailx/internal/model"
)

func TestCreateMcpGrantRiskAcknowledgementAndBackupChoice(t *testing.T) {
	app := newTestService(t, false)
	user := app.UserPrincipal()
	base := CreateMcpGrantInput{Name: "Desktop agent", Client: "test", Tier: model.TierComplete}
	_, err := app.CreateMcpGrant(t.Context(), user, base)
	requireErrorCode(t, err, "VALIDATION_ERROR")

	withAck := base
	withAck.WarningAck = true
	_, err = app.CreateMcpGrant(t.Context(), user, withAck)
	requireErrorCode(t, err, "BACKUP_CHOICE_REQUIRED")

	withAck.BackupChoice = "created"
	secret, err := app.CreateMcpGrant(t.Context(), user, withAck)
	requireNoError(t, err)
	if secret.Grant.WarningAckAt.IsZero() || secret.Grant.BackupChoice != "created" {
		t.Fatalf("risk acknowledgement was not persisted: %+v", secret.Grant)
	}
	if secret.Token == "" {
		t.Fatal("grant creation did not return a one-time token")
	}
}

func TestAutomationCredentialsKeepEmptyAccountSnapshots(t *testing.T) {
	app := newTestService(t, false)
	user := app.UserPrincipal()
	apiSecret, err := app.CreateApiToken(t.Context(), user, CreateApiTokenInput{
		Name: "empty snapshot", Scopes: []string{"mail.read"},
	})
	requireNoError(t, err)
	grantSecret, err := app.CreateMcpGrant(t.Context(), user, CreateMcpGrantInput{
		Name: "empty snapshot", Client: "test", Tier: model.TierBasic,
	})
	requireNoError(t, err)
	if len(apiSecret.Token.AccountIDs) != 0 || len(grantSecret.Grant.AccountIDs) != 0 {
		t.Fatalf("empty workspace did not preserve empty snapshots: api=%v mcp=%v", apiSecret.Token.AccountIDs, grantSecret.Grant.AccountIDs)
	}

	first, err := app.CreateAccount(t.Context(), user, model.Account{Name: "First", Email: "first@example.test"})
	requireNoError(t, err)
	apiPrincipal, err := app.AuthenticateApiToken(t.Context(), apiSecret.Value)
	requireNoError(t, err)
	mcpPrincipal, err := app.AuthenticateMcp(t.Context(), grantSecret.Token)
	requireNoError(t, err)
	if apiPrincipal.CanAccount(first.ID) || mcpPrincipal.CanAccount(first.ID) {
		t.Fatal("an empty automation snapshot expanded to an account created later")
	}
	if !user.CanAccount(first.ID) {
		t.Fatal("desktop user lost access to an owned account")
	}

	currentSecret, err := app.CreateApiToken(t.Context(), user, CreateApiTokenInput{
		Name: "current snapshot", Scopes: []string{"mail.read"},
	})
	requireNoError(t, err)
	second, err := app.CreateAccount(t.Context(), user, model.Account{Name: "Second", Email: "second@example.test"})
	requireNoError(t, err)
	currentPrincipal, err := app.AuthenticateApiToken(t.Context(), currentSecret.Value)
	requireNoError(t, err)
	if !currentPrincipal.CanAccount(first.ID) || currentPrincipal.CanAccount(second.ID) {
		t.Fatal("an all-current-account snapshot changed when another account was added")
	}
}

func TestApiTokenRejectsUnsupportedScopes(t *testing.T) {
	app := newTestService(t, false)
	for _, scope := range []string{"backup.read", "backup.write", "mail.execute"} {
		_, err := app.CreateApiToken(t.Context(), app.UserPrincipal(), CreateApiTokenInput{
			Name: "unsupported", Scopes: []string{scope},
		})
		requireErrorCode(t, err, "VALIDATION_ERROR")
	}
}
