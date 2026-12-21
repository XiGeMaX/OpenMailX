package service

import (
	"testing"
	"time"
)

func TestPINManualAndAutomaticLockWithLocalPasswordReset(t *testing.T) {
	app := newTestService(t, false)
	now := testEpoch
	app.clock = func() time.Time { return now }
	registered := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	principal, err := app.AuthenticateUserSession(t.Context(), registered.Session.SessionToken)
	requireNoError(t, err)

	status, err := app.GetPINStatus(t.Context(), principal)
	requireNoError(t, err)
	if status.Configured || status.Locked {
		t.Fatalf("initial PIN status = %+v", status)
	}
	autoLockEnabled := true
	status, err = app.ConfigurePIN(t.Context(), principal, ConfigurePINInput{
		PIN:             "4826",
		TimeoutSeconds:  300,
		AutoLockEnabled: &autoLockEnabled,
	})
	requireNoError(t, err)
	if !status.Configured || status.Locked || status.UnlockedUntil == nil {
		t.Fatalf("configured PIN status = %+v", status)
	}

	status, err = app.LockPIN(t.Context(), principal)
	requireNoError(t, err)
	if !status.Locked {
		t.Fatalf("manual lock status = %+v", status)
	}
	_, err = app.TouchPINUnlocked(t.Context(), principal)
	requireErrorCode(t, err, "PIN_LOCKED")
	_, err = app.UnlockPIN(t.Context(), principal, "0000")
	requireErrorCode(t, err, "PIN_INCORRECT")
	status, err = app.UnlockPIN(t.Context(), principal, "4826")
	requireNoError(t, err)
	if status.Locked || status.UnlockedUntil == nil {
		t.Fatalf("unlocked PIN status = %+v", status)
	}

	now = now.Add(301 * time.Second)
	status, err = app.GetPINStatus(t.Context(), principal)
	requireNoError(t, err)
	if !status.Locked || status.RetryAfterSeconds != 0 {
		t.Fatalf("expired PIN status = %+v", status)
	}
	_, err = app.ResetPIN(t.Context(), principal, ResetPINInput{Password: "wrong-password", PIN: "135790"})
	requireErrorCode(t, err, "INVALID_CREDENTIALS")
	status, err = app.ResetPIN(t.Context(), principal, ResetPINInput{Password: "admin-password-123", PIN: "135790"})
	requireNoError(t, err)
	if status.Locked || status.UnlockedUntil == nil {
		t.Fatalf("reset PIN status = %+v", status)
	}

	_, err = app.LockPIN(t.Context(), principal)
	requireNoError(t, err)
	_, err = app.UnlockPIN(t.Context(), principal, "4826")
	requireErrorCode(t, err, "PIN_INCORRECT")
	_, err = app.UnlockPIN(t.Context(), principal, "135790")
	requireNoError(t, err)
}

func TestPINAttemptRateLimitAndAutomationCredentialBoundary(t *testing.T) {
	app := newTestService(t, false)
	now := testEpoch
	app.clock = func() time.Time { return now }
	registered := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	principal, err := app.AuthenticateUserSession(t.Context(), registered.Session.SessionToken)
	requireNoError(t, err)
	_, err = app.ConfigurePIN(t.Context(), principal, ConfigurePINInput{PIN: "4826", TimeoutSeconds: 300})
	requireNoError(t, err)
	_, err = app.LockPIN(t.Context(), principal)
	requireNoError(t, err)

	for attempt := 1; attempt < pinMaxAttempts; attempt++ {
		_, err = app.UnlockPIN(t.Context(), principal, "0000")
		requireErrorCode(t, err, "PIN_INCORRECT")
	}
	_, err = app.UnlockPIN(t.Context(), principal, "0000")
	requireErrorCode(t, err, "PIN_RATE_LIMITED")
	status, err := app.GetPINStatus(t.Context(), principal)
	requireNoError(t, err)
	if status.RetryAfterSeconds != 300 {
		t.Fatalf("rate-limited PIN status = %+v", status)
	}
	_, err = app.UnlockPIN(t.Context(), principal, "4826")
	requireErrorCode(t, err, "PIN_RATE_LIMITED")

	secret, err := app.CreateApiToken(t.Context(), principal, CreateApiTokenInput{
		Name: "Automation", Scopes: []string{"mail.read"},
	})
	requireNoError(t, err)
	automation, err := app.AuthenticateApiToken(t.Context(), secret.Value)
	requireNoError(t, err)
	unlockedUntil, err := app.TouchPINUnlocked(t.Context(), automation)
	requireNoError(t, err)
	if unlockedUntil != nil {
		t.Fatalf("automation token received a PIN lease: %v", unlockedUntil)
	}

	now = now.Add(pinAttemptLockDuration)
	_, err = app.UnlockPIN(t.Context(), principal, "4826")
	requireNoError(t, err)
}

func TestPINAutoLockDefaultsOffAndCanBeEnabled(t *testing.T) {
	app := newTestService(t, false)
	now := testEpoch
	app.clock = func() time.Time { return now }
	registered := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	principal, err := app.AuthenticateUserSession(t.Context(), registered.Session.SessionToken)
	requireNoError(t, err)

	status, err := app.ConfigurePIN(t.Context(), principal, ConfigurePINInput{
		PIN:            "4826",
		TimeoutSeconds: 60,
	})
	requireNoError(t, err)
	if !status.Configured || status.AutoLockEnabled || status.Locked || status.UnlockedUntil != nil {
		t.Fatalf("default manual-only PIN status = %+v", status)
	}

	now = now.Add(24 * time.Hour)
	if err := app.CheckPINUnlocked(t.Context(), principal); err != nil {
		t.Fatalf("manual-only workspace locked after inactivity: %v", err)
	}
	unlockedUntil, err := app.TouchPINUnlocked(t.Context(), principal)
	requireNoError(t, err)
	if unlockedUntil != nil {
		t.Fatalf("manual-only activity created a lease: %v", unlockedUntil)
	}
	status, err = app.GetPINStatus(t.Context(), principal)
	requireNoError(t, err)
	if status.Locked || status.UnlockedUntil != nil {
		t.Fatalf("manual-only status after inactivity = %+v", status)
	}

	status, err = app.LockPIN(t.Context(), principal)
	requireNoError(t, err)
	if !status.Locked {
		t.Fatalf("manual lock with automatic lock disabled = %+v", status)
	}
	status, err = app.UnlockPIN(t.Context(), principal, "4826")
	requireNoError(t, err)
	if status.Locked {
		t.Fatalf("unlock with automatic lock disabled = %+v", status)
	}

	autoLockEnabled := true
	status, err = app.ConfigurePIN(t.Context(), principal, ConfigurePINInput{
		CurrentPIN:      "4826",
		TimeoutSeconds:  60,
		AutoLockEnabled: &autoLockEnabled,
	})
	requireNoError(t, err)
	if !status.AutoLockEnabled || status.Locked || status.UnlockedUntil == nil {
		t.Fatalf("re-enabled automatic lock status = %+v", status)
	}
	now = now.Add(61 * time.Second)
	requireErrorCode(t, app.CheckPINUnlocked(t.Context(), principal), "PIN_LOCKED")
}

func TestPINStatusIsScopedToEachSession(t *testing.T) {
	app := newTestService(t, false)
	now := testEpoch
	app.clock = func() time.Time { return now }
	registered := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	first, err := app.AuthenticateUserSession(t.Context(), registered.Session.SessionToken)
	requireNoError(t, err)
	autoLockEnabled := true
	_, err = app.ConfigurePIN(t.Context(), first, ConfigurePINInput{
		PIN:             "4826",
		TimeoutSeconds:  300,
		AutoLockEnabled: &autoLockEnabled,
	})
	requireNoError(t, err)
	login, err := app.Login(t.Context(), LoginInput{Username: "admin", Password: "admin-password-123"})
	requireNoError(t, err)
	second, err := app.AuthenticateUserSession(t.Context(), login.SessionToken)
	requireNoError(t, err)

	_, err = app.LockPIN(t.Context(), first)
	requireNoError(t, err)
	_, err = app.TouchPINUnlocked(t.Context(), first)
	requireErrorCode(t, err, "PIN_LOCKED")
	unlockedUntil, err := app.TouchPINUnlocked(t.Context(), second)
	requireNoError(t, err)
	if unlockedUntil == nil {
		t.Fatal("second unlocked session did not retain its own PIN lease")
	}
}
