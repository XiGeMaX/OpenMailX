//go:build fnos

package service

import (
	"strings"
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

func TestGatewayLoginReturnsBrowserSessionForExplicitChoice(t *testing.T) {
	app := newTestService(t, false)

	session, err := app.GatewayLogin(t.Context(), "3000", "nas-member", false)
	requireNoError(t, err)
	if session.User.Role != model.RoleUser || session.SessionToken == "" || session.ExpiresAt.IsZero() {
		t.Fatalf("explicit gateway session = %+v", session)
	}
	principal, err := app.AuthenticateUserSession(t.Context(), session.SessionToken)
	requireNoError(t, err)
	if principal.OwnerID != session.User.ID {
		t.Fatalf("authenticated principal = %+v, want owner %s", principal, session.User.ID)
	}
}

func TestGatewayLoginCreatesIndependentBrowserSessions(t *testing.T) {
	app := newTestService(t, false)
	first, err := app.GatewayLogin(t.Context(), "3500", "nas-member", false)
	requireNoError(t, err)
	second, err := app.GatewayLogin(t.Context(), "3500", "nas-member", false)
	requireNoError(t, err)
	if first.SessionToken == second.SessionToken {
		t.Fatal("two explicit browser logins received the same session token")
	}
	if _, err := app.AuthenticateUserSession(t.Context(), first.SessionToken); err != nil {
		t.Fatalf("first browser session: %v", err)
	}
	secondPrincipal, err := app.AuthenticateUserSession(t.Context(), second.SessionToken)
	requireNoError(t, err)
	var mappedSessionID string
	err = app.store.DB().QueryRowContext(t.Context(),
		"SELECT session_id FROM fnos_identities WHERE fnos_user_id = ?", "3500",
	).Scan(&mappedSessionID)
	requireNoError(t, err)
	if mappedSessionID != secondPrincipal.SessionID {
		t.Fatalf("mapped session = %q, want latest browser session %q", mappedSessionID, secondPrincipal.SessionID)
	}

	requireNoError(t, app.Logout(t.Context(), first.SessionToken))
	if _, err := app.AuthenticateUserSession(t.Context(), first.SessionToken); err == nil {
		t.Fatal("logged-out browser session remained valid")
	}
	if _, err := app.AuthenticateUserSession(t.Context(), second.SessionToken); err != nil {
		t.Fatalf("logging out the first browser revoked the second: %v", err)
	}

	gatewaySessionCache.Delete(gatewaySessionCacheKey{service: app, externalUser: "3500"})
	if _, bridgeToken, err := app.GatewaySession(t.Context(), "3500", "nas-member", false); err != nil {
		t.Fatalf("GatewaySession(): %v", err)
	} else if bridgeToken == second.SessionToken {
		t.Fatal("internal bridge reused an explicit browser session")
	}
	if _, err := app.AuthenticateUserSession(t.Context(), second.SessionToken); err != nil {
		t.Fatalf("rotating the internal bridge revoked a browser session: %v", err)
	}
}

func TestGatewayPasswordChangeRequiresMatchingBrowserSession(t *testing.T) {
	app := newTestService(t, false)
	owner, err := app.GatewayLogin(t.Context(), "3600", "nas-owner", true)
	requireNoError(t, err)
	other, err := app.GatewayLogin(t.Context(), "3601", "nas-other", false)
	requireNoError(t, err)

	err = app.ChangeGatewayPasswordForIdentity(t.Context(), "3600", other.SessionToken, "new-password-42")
	requireErrorCode(t, err, "FORBIDDEN")
	if _, err := app.AuthenticateUserSession(t.Context(), owner.SessionToken); err != nil {
		t.Fatalf("owner session became invalid after rejected password change: %v", err)
	}

	requireNoError(t, app.ChangeGatewayPasswordForIdentity(
		t.Context(), "3600", owner.SessionToken, "new-password-42",
	))
	if _, err := app.AuthenticateUserSession(t.Context(), owner.SessionToken); err != nil {
		t.Fatalf("current browser session was revoked: %v", err)
	}
	if _, err := app.AuthenticateUserSession(t.Context(), other.SessionToken); err != nil {
		t.Fatalf("changing one fnOS user's password revoked another user: %v", err)
	}
	if _, err := app.Login(t.Context(), LoginInput{
		Username: owner.User.Username, Password: "new-password-42",
	}); err != nil {
		t.Fatalf("login with changed gateway password: %v", err)
	}
}

func TestGatewayPasswordChangeInvalidatesRecoveryCode(t *testing.T) {
	app := newTestService(t, false)
	registered := registerTestUser(t, app, "Owner", "owner", "initial-password", "")
	principal, err := app.AuthenticateUserSession(t.Context(), registered.Session.SessionToken)
	requireNoError(t, err)

	requireNoError(t, app.ChangeGatewayPassword(t.Context(), principal, "new-password-42"))
	err = app.ResetPasswordWithRecovery(t.Context(), ResetPasswordInput{
		Username:     registered.User.Username,
		RecoveryCode: registered.RecoveryCode,
		NewPassword:  "replacement-password",
	})
	requireErrorCode(t, err, "INVALID_RECOVERY_CODE")
	status, err := app.GetRecoveryCodeStatus(t.Context(), principal)
	requireNoError(t, err)
	if status.Configured {
		t.Fatal("gateway password change left a recovery code configured")
	}
}

func TestGatewayPINResetRequiresMatchingFnOSIdentity(t *testing.T) {
	app := newTestService(t, false)
	session, err := app.GatewayLogin(t.Context(), "4000", "nas-owner", true)
	requireNoError(t, err)
	principal, err := app.AuthenticateUserSession(t.Context(), session.SessionToken)
	requireNoError(t, err)
	_, err = app.ConfigurePIN(t.Context(), principal, ConfigurePINInput{
		PIN:            "4826",
		TimeoutSeconds: 300,
	})
	requireNoError(t, err)
	_, err = app.LockPIN(t.Context(), principal)
	requireNoError(t, err)

	other, err := app.GatewayLogin(t.Context(), "4001", "nas-other", false)
	requireNoError(t, err)
	_, err = app.ResetGatewayPIN(t.Context(), "4000", other.SessionToken, "135790")
	requireErrorCode(t, err, "FORBIDDEN")

	status, err := app.ResetGatewayPIN(t.Context(), "4000", session.SessionToken, "135790")
	requireNoError(t, err)
	if !status.Configured || status.Locked {
		t.Fatalf("gateway PIN reset status = %+v", status)
	}
	locked, err := app.LockPIN(t.Context(), principal)
	requireNoError(t, err)
	if !locked.Locked {
		t.Fatalf("PIN status after reset and lock = %+v", locked)
	}
	_, err = app.UnlockPIN(t.Context(), principal, "4826")
	requireErrorCode(t, err, "PIN_INCORRECT")
	_, err = app.UnlockPIN(t.Context(), principal, "135790")
	requireNoError(t, err)
}

func TestGatewayPINUnlockRequiresMatchingFnOSIdentity(t *testing.T) {
	app := newTestService(t, false)
	session, err := app.GatewayLogin(t.Context(), "4100", "nas-owner", true)
	requireNoError(t, err)
	principal, err := app.AuthenticateUserSession(t.Context(), session.SessionToken)
	requireNoError(t, err)
	autoLock := true
	_, err = app.ConfigurePIN(t.Context(), principal, ConfigurePINInput{
		PIN:             "4826",
		TimeoutSeconds:  300,
		AutoLockEnabled: &autoLock,
	})
	requireNoError(t, err)
	locked, err := app.LockPIN(t.Context(), principal)
	requireNoError(t, err)
	if !locked.Locked {
		t.Fatalf("PIN status after lock = %+v", locked)
	}

	other, err := app.GatewayLogin(t.Context(), "4101", "nas-other", false)
	requireNoError(t, err)
	_, err = app.UnlockGatewayPIN(t.Context(), "4100", other.SessionToken)
	requireErrorCode(t, err, "FORBIDDEN")

	status, err := app.UnlockGatewayPIN(t.Context(), "4100", session.SessionToken)
	requireNoError(t, err)
	if status.Locked || status.UnlockedUntil == nil {
		t.Fatalf("gateway PIN unlock status = %+v", status)
	}
	if err := app.CheckPINUnlocked(t.Context(), principal); err != nil {
		t.Fatalf("session was still PIN locked after the gateway unlock: %v", err)
	}
}

func TestGatewayAccountUsesFnOSNameAsLoginUsername(t *testing.T) {
	app := newTestService(t, false)
	session, err := app.GatewayLogin(t.Context(), "5000", "XiGeMaX", true)
	requireNoError(t, err)
	if session.User.Username != "xigemax" || session.User.Name != "xigemax" {
		t.Fatalf("gateway account = %q / %q, want the fnOS user name for both login username and display name",
			session.User.Username, session.User.Name)
	}
	if v := gatewayUsername("5000"); session.User.Username == v || session.User.Name == v {
		t.Fatalf("gateway account leaked the fnos_ identifier %q into the login username or display name", v)
	}

	// Older installations stored the fnos_ identifier as the login username.
	// The next gateway login renames the account to the fnOS user name.
	if _, err := app.store.DB().ExecContext(t.Context(),
		`UPDATE users SET username = ?, name = 'XiGeMaX' WHERE id = ?`,
		gatewayUsername("5000"), session.User.ID); err != nil {
		t.Fatalf("simulate legacy gateway account: %v", err)
	}
	migrated, err := app.GatewayLogin(t.Context(), "5000", "XiGeMaX", true)
	requireNoError(t, err)
	if migrated.User.Username != "xigemax" || migrated.User.Name != "xigemax" {
		t.Fatalf("legacy gateway account was not migrated: %+v", migrated.User)
	}

	// Renaming the fnOS user keeps the local login username and display name
	// in step, without creating a second account.
	renamed, err := app.GatewayLogin(t.Context(), "5000", "nas.editor", false)
	requireNoError(t, err)
	if renamed.User.ID != session.User.ID {
		t.Fatalf("fnOS rename created another account: %s != %s", renamed.User.ID, session.User.ID)
	}
	if renamed.User.Username != "nas.editor" || renamed.User.Name != "nas.editor" || renamed.User.Role != model.RoleUser {
		t.Fatalf("renamed gateway account = %+v", renamed.User)
	}
	if _, err := app.Login(t.Context(), LoginInput{Username: "xigemax", Password: "unused"}); err == nil {
		t.Fatal("the previous fnOS user name still resolved to an account after a rename")
	}

	// The fnOS user name is a real login name once the account has a password.
	requireNoError(t, app.ChangeGatewayPasswordForIdentity(t.Context(), "5000", renamed.SessionToken, "new-password-42"))
	if signedIn, err := app.Login(t.Context(), LoginInput{Username: "NAS.EDITOR", Password: "new-password-42"}); err != nil {
		t.Fatalf("login with the fnOS user name: %v", err)
	} else if signedIn.User.ID != session.User.ID {
		t.Fatalf("login with the fnOS user name reached %s, want %s", signedIn.User.ID, session.User.ID)
	}
}

func TestGatewayAccountKeepsIdentifierWhenFnOSNameIsUnavailable(t *testing.T) {
	app := newTestService(t, false)
	existing := registerTestUser(t, app, "Owner", "owner", "initial-password", "")

	// An existing local account already owns the fnOS user name.
	collided, err := app.GatewayLogin(t.Context(), "5100", "Owner", false)
	requireNoError(t, err)
	if collided.User.ID == existing.User.ID {
		t.Fatal("fnOS identity took over the existing local account")
	}
	if collided.User.Username != gatewayUsername("5100") || collided.User.Name != collided.User.Username {
		t.Fatalf("collided gateway account = %+v, want the fnos_ identifier", collided.User)
	}
	if signedIn, err := app.Login(t.Context(), LoginInput{Username: "owner", Password: "initial-password"}); err != nil {
		t.Fatalf("existing local account stopped working: %v", err)
	} else if signedIn.User.ID != existing.User.ID {
		t.Fatalf("local login reached %s, want %s", signedIn.User.ID, existing.User.ID)
	}

	// fnOS names that are not valid OpenMailX usernames fall back to the identifier.
	for _, name := range []string{"", "a", "john doe", strings.Repeat("长", 33)} {
		session, err := app.GatewayLogin(t.Context(), "5101", name, false)
		requireNoError(t, err)
		if session.User.Username != gatewayUsername("5101") || session.User.Name != session.User.Username {
			t.Fatalf("unusable fnOS name %q produced account %+v", name, session.User)
		}
	}
}
