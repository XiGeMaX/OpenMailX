package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"golang.org/x/crypto/bcrypt"
)

const (
	defaultPINTimeoutSeconds = 300
	pinMaxAttempts           = 5
	pinAttemptLockDuration   = 5 * time.Minute
)

var (
	pinPattern          = regexp.MustCompile(`^[0-9]{4,8}$`)
	pinTimeoutOptions   = map[int]bool{60: true, 300: true, 900: true, 1800: true}
	errPINLocked        = apperrors.New(423, "PIN_LOCKED", "Enter your PIN to access this workspace.")
	errPINNotConfigured = apperrors.New(409, "PIN_NOT_CONFIGURED", "Set a PIN before using this action.")
)

type ConfigurePINInput struct {
	PIN             string `json:"pin,omitempty"`
	CurrentPIN      string `json:"currentPin,omitempty"`
	TimeoutSeconds  int    `json:"timeoutSeconds"`
	AutoLockEnabled *bool  `json:"autoLockEnabled,omitempty"`
}

type UnlockPINInput struct {
	PIN string `json:"pin"`
}

type ResetPINInput struct {
	Password string `json:"password"`
	PIN      string `json:"pin"`
}

func (s *Service) GetPINStatus(ctx context.Context, principal model.Principal) (model.PINStatus, error) {
	if err := requirePINUserSession(principal); err != nil {
		return model.PINStatus{}, err
	}
	return s.pinStatus(ctx, principal, s.clock())
}

func (s *Service) ConfigurePIN(ctx context.Context, principal model.Principal, input ConfigurePINInput) (model.PINStatus, error) {
	if err := requirePINUserSession(principal); err != nil {
		return model.PINStatus{}, err
	}
	timeout := input.TimeoutSeconds
	if timeout == 0 {
		timeout = defaultPINTimeoutSeconds
	}
	if !pinTimeoutOptions[timeout] {
		return model.PINStatus{}, invalidPINField("timeoutSeconds", "Choose a lock timeout of 1, 5, 15, or 30 minutes.")
	}

	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	now := s.clock()
	var existingHash string
	var existingAutoLockEnabled int
	err := s.store.DB().QueryRowContext(ctx,
		"SELECT pin_hash, auto_lock_enabled FROM user_pin_settings WHERE user_id = ?",
		principal.ID,
	).Scan(&existingHash, &existingAutoLockEnabled)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return model.PINStatus{}, err
	}
	autoLockEnabled := false
	if exists {
		autoLockEnabled = existingAutoLockEnabled != 0
	}
	if input.AutoLockEnabled != nil {
		autoLockEnabled = *input.AutoLockEnabled
	}
	autoLockValue := 0
	if autoLockEnabled {
		autoLockValue = 1
	}

	newPIN := normalizePIN(input.PIN)
	currentPIN := normalizePIN(input.CurrentPIN)
	if exists {
		if _, err := s.verifyPIN(ctx, principal.ID, currentPIN, now); err != nil {
			return model.PINStatus{}, err
		}
	} else {
		if newPIN == "" {
			return model.PINStatus{}, invalidPINField("pin", "Enter a 4 to 8 digit PIN.")
		}
		if err := validatePIN(newPIN); err != nil {
			return model.PINStatus{}, err
		}
	}

	hash := existingHash
	if newPIN != "" {
		if err := validatePIN(newPIN); err != nil {
			return model.PINStatus{}, err
		}
		if !exists || newPIN != currentPIN {
			hashBytes, hashErr := bcrypt.GenerateFromPassword([]byte(newPIN), bcrypt.DefaultCost)
			if hashErr != nil {
				return model.PINStatus{}, fmt.Errorf("hashing PIN: %w", hashErr)
			}
			hash = string(hashBytes)
		}
	}

	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.PINStatus{}, err
	}
	defer tx.Rollback()
	if exists {
		if newPIN != "" {
			_, err = tx.ExecContext(ctx, `UPDATE user_pin_settings
				SET pin_hash = ?, timeout_seconds = ?, auto_lock_enabled = ?, failed_attempts = 0, locked_until = NULL, updated_at = ?
				WHERE user_id = ?`, hash, timeout, autoLockValue, formatTime(now), principal.ID)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE user_pin_settings
				SET timeout_seconds = ?, auto_lock_enabled = ?, updated_at = ?
				WHERE user_id = ?`, timeout, autoLockValue, formatTime(now), principal.ID)
		}
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO user_pin_settings(
			user_id, pin_hash, timeout_seconds, auto_lock_enabled, failed_attempts, updated_at
		) VALUES (?, ?, ?, ?, 0, ?)`, principal.ID, hash, timeout, autoLockValue, formatTime(now))
	}
	if err != nil {
		return model.PINStatus{}, fmt.Errorf("saving PIN settings: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE user_sessions SET pin_last_activity_at = ? WHERE id = ? AND user_id = ?",
		formatTime(now), principal.SessionID, principal.ID); err != nil {
		return model.PINStatus{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.PINStatus{}, err
	}
	action := "pin.configure"
	if exists && newPIN != "" {
		action = "pin.change"
	}
	s.audit(ctx, principal, action, "user", principal.ID, "succeeded", "")
	return s.pinStatus(ctx, principal, now)
}

func (s *Service) DisablePIN(ctx context.Context, principal model.Principal, currentPIN string) (model.PINStatus, error) {
	if err := requirePINUserSession(principal); err != nil {
		return model.PINStatus{}, err
	}
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	now := s.clock()
	if _, err := s.verifyPIN(ctx, principal.ID, currentPIN, now); err != nil {
		return model.PINStatus{}, err
	}
	if _, err := s.store.DB().ExecContext(ctx, "DELETE FROM user_pin_settings WHERE user_id = ?", principal.ID); err != nil {
		return model.PINStatus{}, err
	}
	s.audit(ctx, principal, "pin.disable", "user", principal.ID, "succeeded", "")
	return s.pinStatus(ctx, principal, now)
}

func (s *Service) LockPIN(ctx context.Context, principal model.Principal) (model.PINStatus, error) {
	if err := requirePINUserSession(principal); err != nil {
		return model.PINStatus{}, err
	}
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx,
		"UPDATE user_sessions SET pin_last_activity_at = NULL WHERE id = ? AND user_id = ?",
		principal.SessionID, principal.ID); err != nil {
		return model.PINStatus{}, err
	}
	s.audit(ctx, principal, "pin.lock", "session", principal.SessionID, "locked", "")
	return s.pinStatus(ctx, principal, now)
}

func (s *Service) UnlockPIN(ctx context.Context, principal model.Principal, pin string) (model.PINStatus, error) {
	if err := requirePINUserSession(principal); err != nil {
		return model.PINStatus{}, err
	}
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	now := s.clock()
	if _, err := s.verifyPIN(ctx, principal.ID, pin, now); err != nil {
		return model.PINStatus{}, err
	}
	if _, err := s.store.DB().ExecContext(ctx,
		"UPDATE user_sessions SET pin_last_activity_at = ? WHERE id = ? AND user_id = ?",
		formatTime(now), principal.SessionID, principal.ID); err != nil {
		return model.PINStatus{}, err
	}
	s.audit(ctx, principal, "pin.unlock", "session", principal.SessionID, "succeeded", "")
	return s.pinStatus(ctx, principal, now)
}

// unlockPINForVerifiedSession clears the inactivity lock of the caller's
// session without asking for the PIN again. Only a transport that already
// authenticated the very same account (the fnOS unified gateway) calls it, so
// the PIN keeps guarding the transports that did not authenticate the user.
func (s *Service) unlockPINForVerifiedSession(
	ctx context.Context,
	principal model.Principal,
	auditAction string,
) (model.PINStatus, error) {
	if err := requirePINUserSession(principal); err != nil {
		return model.PINStatus{}, err
	}
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	now := s.clock()
	var configured int
	err := s.store.DB().QueryRowContext(ctx,
		"SELECT 1 FROM user_pin_settings WHERE user_id = ?", principal.ID).Scan(&configured)
	if errors.Is(err, sql.ErrNoRows) {
		return model.PINStatus{}, errPINNotConfigured
	}
	if err != nil {
		return model.PINStatus{}, err
	}
	if _, err := s.store.DB().ExecContext(ctx,
		"UPDATE user_sessions SET pin_last_activity_at = ? WHERE id = ? AND user_id = ?",
		formatTime(now), principal.SessionID, principal.ID); err != nil {
		return model.PINStatus{}, err
	}
	s.audit(ctx, principal, auditAction, "session", principal.SessionID, "succeeded", "")
	return s.pinStatus(ctx, principal, now)
}

func (s *Service) ResetPIN(ctx context.Context, principal model.Principal, input ResetPINInput) (model.PINStatus, error) {
	return s.resetPIN(ctx, principal, input.PIN, func() error {
		var passwordHash string
		if err := s.store.DB().QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id = ?", principal.ID).Scan(&passwordHash); err != nil {
			return err
		}
		if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(input.Password)) != nil {
			return invalidCredentials()
		}
		return nil
	}, "pin.reset")
}

func (s *Service) resetPIN(
	ctx context.Context,
	principal model.Principal,
	pinValue string,
	authorize func() error,
	auditAction string,
) (model.PINStatus, error) {
	if err := requirePINUserSession(principal); err != nil {
		return model.PINStatus{}, err
	}
	pin := normalizePIN(pinValue)
	if err := validatePIN(pin); err != nil {
		return model.PINStatus{}, err
	}
	hashBytes, err := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
	if err != nil {
		return model.PINStatus{}, fmt.Errorf("hashing PIN: %w", err)
	}

	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	if authorize != nil {
		if err := authorize(); err != nil {
			return model.PINStatus{}, err
		}
	}
	timeout := defaultPINTimeoutSeconds
	var configuredTimeout int
	err = s.store.DB().QueryRowContext(ctx, "SELECT timeout_seconds FROM user_pin_settings WHERE user_id = ?", principal.ID).Scan(&configuredTimeout)
	if err == nil {
		timeout = configuredTimeout
	} else if !errors.Is(err, sql.ErrNoRows) {
		return model.PINStatus{}, err
	}

	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.PINStatus{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_pin_settings(
		user_id, pin_hash, timeout_seconds, auto_lock_enabled, failed_attempts, updated_at
	) VALUES (?, ?, ?, 0, 0, ?)
	ON CONFLICT(user_id) DO UPDATE SET
		pin_hash = excluded.pin_hash,
		timeout_seconds = excluded.timeout_seconds,
		failed_attempts = 0,
		locked_until = NULL,
		updated_at = excluded.updated_at`,
		principal.ID, string(hashBytes), timeout, formatTime(now)); err != nil {
		return model.PINStatus{}, fmt.Errorf("resetting PIN: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE user_sessions SET pin_last_activity_at = ? WHERE id = ? AND user_id = ?",
		formatTime(now), principal.SessionID, principal.ID); err != nil {
		return model.PINStatus{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.PINStatus{}, err
	}
	s.audit(ctx, principal, auditAction, "user", principal.ID, "succeeded", "")
	return s.pinStatus(ctx, principal, now)
}

func (s *Service) TouchPINUnlocked(ctx context.Context, principal model.Principal) (*time.Time, error) {
	if principal.Kind != "user" || principal.SessionID == "" {
		return nil, nil
	}
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	now := s.clock()
	var timeout int
	var autoLockEnabled int
	var activity sql.NullString
	err := s.store.DB().QueryRowContext(ctx, `SELECT p.timeout_seconds, p.auto_lock_enabled, s.pin_last_activity_at
		FROM user_pin_settings p JOIN user_sessions s ON s.user_id = p.user_id
		WHERE p.user_id = ? AND s.id = ?`, principal.ID, principal.SessionID).Scan(&timeout, &autoLockEnabled, &activity)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !activity.Valid {
		return nil, errPINLocked
	}
	if autoLockEnabled == 0 {
		return nil, nil
	}
	if !now.Before(unixTime(activity.String).Add(time.Duration(timeout) * time.Second)) {
		return nil, errPINLocked
	}
	if _, err := s.store.DB().ExecContext(ctx, "UPDATE user_sessions SET pin_last_activity_at = ? WHERE id = ? AND user_id = ?",
		formatTime(now), principal.SessionID, principal.ID); err != nil {
		return nil, err
	}
	unlockedUntil := now.Add(time.Duration(timeout) * time.Second)
	return &unlockedUntil, nil
}

func (s *Service) CheckPINUnlocked(ctx context.Context, principal model.Principal) error {
	if principal.Kind != "user" || principal.SessionID == "" {
		return nil
	}
	var timeout int
	var autoLockEnabled int
	var activity sql.NullString
	err := s.store.DB().QueryRowContext(ctx, `SELECT p.timeout_seconds, p.auto_lock_enabled, s.pin_last_activity_at
		FROM user_pin_settings p JOIN user_sessions s ON s.user_id = p.user_id
		WHERE p.user_id = ? AND s.id = ?`, principal.ID, principal.SessionID).Scan(&timeout, &autoLockEnabled, &activity)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !activity.Valid {
		return errPINLocked
	}
	if autoLockEnabled == 0 {
		return nil
	}
	if !s.clock().Before(unixTime(activity.String).Add(time.Duration(timeout) * time.Second)) {
		return errPINLocked
	}
	return nil
}

func (s *Service) pinStatus(ctx context.Context, principal model.Principal, now time.Time) (model.PINStatus, error) {
	var status model.PINStatus
	var lockedUntil sql.NullString
	var autoLockEnabled int
	err := s.store.DB().QueryRowContext(ctx, `SELECT timeout_seconds, auto_lock_enabled, locked_until
		FROM user_pin_settings WHERE user_id = ?`, principal.ID).Scan(
		&status.TimeoutSeconds, &autoLockEnabled, &lockedUntil,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	status.Configured = true
	status.AutoLockEnabled = autoLockEnabled != 0
	if lockedUntil.Valid && now.Before(unixTime(lockedUntil.String)) {
		status.RetryAfterSeconds = max(1, int(math.Ceil(unixTime(lockedUntil.String).Sub(now).Seconds())))
	}

	var activity sql.NullString
	if err := s.store.DB().QueryRowContext(ctx,
		"SELECT pin_last_activity_at FROM user_sessions WHERE id = ? AND user_id = ?",
		principal.SessionID, principal.ID).Scan(&activity); err != nil {
		return status, err
	}
	if activity.Valid {
		if !status.AutoLockEnabled {
			status.Locked = false
			return status, nil
		}
		unlockedUntil := unixTime(activity.String).Add(time.Duration(status.TimeoutSeconds) * time.Second)
		if now.Before(unlockedUntil) {
			status.UnlockedUntil = &unlockedUntil
		}
	}
	status.Locked = status.UnlockedUntil == nil
	return status, nil
}

func (s *Service) verifyPIN(ctx context.Context, userID, pin string, now time.Time) (int, error) {
	var hash, lockedRaw string
	var timeout, attempts int
	var lockedUntil sql.NullString
	err := s.store.DB().QueryRowContext(ctx, `SELECT pin_hash, timeout_seconds, failed_attempts, locked_until
		FROM user_pin_settings WHERE user_id = ?`, userID).Scan(&hash, &timeout, &attempts, &lockedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return timeout, errPINNotConfigured
	}
	if err != nil {
		return timeout, err
	}
	if lockedUntil.Valid && lockedUntil.String != "" {
		lockedRaw = lockedUntil.String
	}
	if lockedRaw != "" && now.Before(unixTime(lockedRaw)) {
		seconds := max(1, int(math.Ceil(unixTime(lockedRaw).Sub(now).Seconds())))
		return timeout, pinRateLimitError(seconds)
	}
	if lockedRaw != "" {
		attempts = 0
		if _, err := s.store.DB().ExecContext(ctx,
			"UPDATE user_pin_settings SET failed_attempts = 0, locked_until = NULL WHERE user_id = ?", userID); err != nil {
			return timeout, err
		}
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(normalizePIN(pin))) != nil {
		attempts++
		if attempts >= pinMaxAttempts {
			until := now.Add(pinAttemptLockDuration)
			if _, err := s.store.DB().ExecContext(ctx,
				"UPDATE user_pin_settings SET failed_attempts = 0, locked_until = ? WHERE user_id = ?",
				formatTime(until), userID); err != nil {
				return timeout, err
			}
			return timeout, pinRateLimitError(int(pinAttemptLockDuration.Seconds()))
		}
		if _, err := s.store.DB().ExecContext(ctx,
			"UPDATE user_pin_settings SET failed_attempts = ? WHERE user_id = ?", attempts, userID); err != nil {
			return timeout, err
		}
		remaining := pinMaxAttempts - attempts
		incorrect := apperrors.New(403, "PIN_INCORRECT",
			fmt.Sprintf("That PIN is incorrect. %d attempt%s remaining.", remaining, map[bool]string{true: "", false: "s"}[remaining == 1]))
		return timeout, apperrors.WithDetails(incorrect, map[string]int{"attemptsRemaining": remaining})
	}
	if attempts != 0 || lockedUntil.Valid {
		if _, err := s.store.DB().ExecContext(ctx,
			"UPDATE user_pin_settings SET failed_attempts = 0, locked_until = NULL WHERE user_id = ?", userID); err != nil {
			return timeout, err
		}
	}
	return timeout, nil
}

func requirePINUserSession(principal model.Principal) error {
	if principal.Kind != "user" || principal.ID == "" || principal.SessionID == "" {
		return apperrors.ErrForbidden
	}
	return nil
}

func normalizePIN(value string) string {
	return strings.TrimSpace(value)
}

func validatePIN(value string) error {
	if !pinPattern.MatchString(value) {
		return invalidPINField("pin", "Use 4 to 8 digits for your PIN.")
	}
	return nil
}

func invalidPINField(field, message string) error {
	return apperrors.WithDetails(apperrors.New(422, "INVALID_PIN_SETTINGS", message), map[string]string{"field": field})
}

func pinRateLimitError(seconds int) error {
	message := fmt.Sprintf("Too many incorrect PIN attempts. Try again in %d seconds.", seconds)
	return apperrors.WithDetails(apperrors.New(429, "PIN_RATE_LIMITED", message),
		map[string]int{"retryAfterSeconds": seconds})
}
