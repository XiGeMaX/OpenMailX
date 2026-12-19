//go:build fnos

package service

import (
	"testing"

	"github.com/openmailx/openmailx/internal/model"
)

func TestGatewaySessionMapsIdentityAndRole(t *testing.T) {
	app := newTestService(t, false)
	user, token, err := app.GatewaySession(t.Context(), "1000", "nas-admin", true)
	if err != nil {
		t.Fatalf("GatewaySession(): %v", err)
	}
	if user.Role != model.RoleAdmin || user.Status != "active" {
		t.Fatalf("mapped user = %#v", user)
	}
	principal, err := app.AuthenticateUserSession(t.Context(), token)
	if err != nil || principal.OwnerID != user.ID {
		t.Fatalf("authenticate mapped session = %#v, %v", principal, err)
	}
	again, sameToken, err := app.GatewaySession(t.Context(), "1000", "nas-admin", true)
	if err != nil || again.ID != user.ID || sameToken != token {
		t.Fatalf("cached gateway mapping changed identity or session: %#v, %v", again, err)
	}
	demoted, _, err := app.GatewaySession(t.Context(), "1000", "nas-member", false)
	if err != nil || demoted.Role != model.RoleUser || demoted.Name != "nas-member" {
		t.Fatalf("gateway role synchronization = %#v, %v", demoted, err)
	}
	other, _, err := app.GatewaySession(t.Context(), "1001", "second-user", false)
	if err != nil || other.ID == user.ID {
		t.Fatalf("different fnOS users shared a local account: %#v, %v", other, err)
	}
}

func TestGatewayPasswordChangePreservesCurrentSessionOnly(t *testing.T) {
	app := newTestService(t, false)
	user, currentToken, err := app.GatewaySession(t.Context(), "2000", "member", false)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := app.AuthenticateUserSession(t.Context(), currentToken)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := app.store.DB().BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	otherSession, err := app.createUserSessionTx(t.Context(), tx, user, testEpoch)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := app.ChangeGatewayPassword(t.Context(), principal, "new-password-42"); err != nil {
		t.Fatalf("ChangeGatewayPassword(): %v", err)
	}
	if _, err := app.AuthenticateUserSession(t.Context(), currentToken); err != nil {
		t.Fatalf("current gateway session was revoked: %v", err)
	}
	if _, err := app.AuthenticateUserSession(t.Context(), otherSession.SessionToken); err == nil {
		t.Fatal("another session remained valid after password change")
	}
	if err := app.ChangeGatewayPassword(t.Context(), principal, "123"); err == nil {
		t.Fatal("weak gateway password was accepted")
	}
}
