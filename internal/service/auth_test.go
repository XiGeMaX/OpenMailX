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
