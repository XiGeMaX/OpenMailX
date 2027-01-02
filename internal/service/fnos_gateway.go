//go:build fnos

package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
	"golang.org/x/crypto/bcrypt"
)

type gatewaySessionCacheKey struct {
	service      *Service
	externalUser string
}

type gatewaySessionCacheEntry struct {
	token     string
	name      string
	role      string
	expiresAt time.Time
}

var (
	gatewaySessionCache sync.Map
	gatewaySessionMu    sync.Mutex
)

// GatewaySession maps a verified fnOS gateway identity to a local OpenMailX
// account and returns a short-lived bridge token for the existing HTTP auth
// layer. The token never leaves the fnOS process.
func (s *Service) GatewaySession(ctx context.Context, externalUserID, fnosUsername string, administrator bool) (model.User, string, error) {
	externalUserID = strings.TrimSpace(externalUserID)
	if externalUserID == "" || len(externalUserID) > 256 || strings.IndexByte(externalUserID, 0) >= 0 {
		return model.User{}, "", apperrors.ErrUnauthorized
	}

	loginName := gatewayAccountName(fnosUsername, externalUserID)
	role := model.RoleUser
	if administrator {
		role = model.RoleAdmin
	}
	cacheKey := gatewaySessionCacheKey{service: s, externalUser: externalUserID}
	if cached, ok := cachedGatewaySession(cacheKey); ok {
		if principal, err := s.AuthenticateUserSession(ctx, cached.token); err == nil {
			user, userErr := s.userByID(ctx, principal.ID)
			if userErr == nil {
				if gatewayAccountMatches(user, loginName, role) {
					return user, cached.token, nil
				}
				updated, updateErr := s.syncGatewayAccount(ctx, principal.ID, fnosUsername, externalUserID, role)
				if updateErr != nil {
					return model.User{}, "", updateErr
				}
				cached.name = updated.Name
				cached.role = updated.Role
				gatewaySessionCache.Store(cacheKey, cached)
				return updated, cached.token, nil
			}
		}
		gatewaySessionCache.Delete(cacheKey)
	}

	gatewaySessionMu.Lock()
	defer gatewaySessionMu.Unlock()
	if cached, ok := cachedGatewaySession(cacheKey); ok {
		if principal, err := s.AuthenticateUserSession(ctx, cached.token); err == nil {
			user, userErr := s.userByID(ctx, principal.ID)
			if userErr == nil {
				if gatewayAccountMatches(user, loginName, role) {
					return user, cached.token, nil
				}
				updated, updateErr := s.syncGatewayAccount(ctx, principal.ID, fnosUsername, externalUserID, role)
				if updateErr != nil {
					return model.User{}, "", updateErr
				}
				cached.name = updated.Name
				cached.role = updated.Role
				gatewaySessionCache.Store(cacheKey, cached)
				return updated, cached.token, nil
			}
		}
		gatewaySessionCache.Delete(cacheKey)
	}

	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.User{}, "", fmt.Errorf("starting fnOS identity mapping: %w", err)
	}
	defer tx.Rollback()

	var userID string
	err = tx.QueryRowContext(ctx, `SELECT user_id FROM fnos_identities WHERE fnos_user_id = ?`, externalUserID).
		Scan(&userID)
	now := s.clock()
	switch {
	case err == sql.ErrNoRows:
		userID, err = security.NewID("usr")
		if err != nil {
			return model.User{}, "", err
		}
		randomPassword, randomErr := security.RandomBytes(32)
		if randomErr != nil {
			return model.User{}, "", randomErr
		}
		passwordHash, hashErr := bcrypt.GenerateFromPassword(randomPassword, bcrypt.DefaultCost)
		if hashErr != nil {
			return model.User{}, "", fmt.Errorf("preparing fnOS account: %w", hashErr)
		}
		username, usernameErr := gatewayLoginUsername(ctx, tx, userID, fnosUsername, externalUserID)
		if usernameErr != nil {
			return model.User{}, "", usernameErr
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users(
			id, username, name, password_hash, role, status, created_at, approved_at
		) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)`,
			userID, username, username, string(passwordHash), role, formatTime(now), formatTime(now)); err != nil {
			return model.User{}, "", fmt.Errorf("creating fnOS account: %w", err)
		}
	case err != nil:
		return model.User{}, "", fmt.Errorf("loading fnOS identity mapping: %w", err)
	default:
		if _, err := s.syncGatewayAccountTx(ctx, tx, userID, fnosUsername, externalUserID, role); err != nil {
			return model.User{}, "", err
		}
	}

	user, err := s.userByIDTx(ctx, tx, userID)
	if err != nil {
		return model.User{}, "", err
	}
	session, err := s.createUserSessionTx(ctx, tx, user, now)
	if err != nil {
		return model.User{}, "", err
	}
	var sessionID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM user_sessions WHERE token_hash = ?`,
		security.HashToken(session.SessionToken)).Scan(&sessionID); err != nil {
		return model.User{}, "", fmt.Errorf("loading fnOS gateway session: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO fnos_identities(
		fnos_user_id, user_id, session_id, updated_at
	) VALUES (?, ?, ?, ?)
		ON CONFLICT(fnos_user_id) DO UPDATE SET
			user_id = excluded.user_id,
			session_id = excluded.session_id,
			updated_at = excluded.updated_at`,
		externalUserID, userID, sessionID, formatTime(now)); err != nil {
		return model.User{}, "", fmt.Errorf("saving fnOS identity mapping: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return model.User{}, "", fmt.Errorf("committing fnOS identity mapping: %w", err)
	}

	role = user.Role
	gatewaySessionCache.Store(cacheKey, gatewaySessionCacheEntry{
		token:     session.SessionToken,
		name:      user.Name,
		role:      role,
		expiresAt: session.ExpiresAt,
	})
	principal := model.Principal{
		Kind: "user", ID: user.ID, OwnerID: user.ID, Role: user.Role, Now: s.clock,
	}
	s.audit(ctx, principal, "fnos.identity.authenticate", "user", user.ID, "succeeded", "")
	return user, session.SessionToken, nil
}

// GatewayLogin creates a distinct browser session for every explicit login.
// GatewaySession remains a cached internal bridge and must never be shared
// between browser clients.
func (s *Service) GatewayLogin(ctx context.Context, externalUserID, fnosUsername string, administrator bool) (model.AuthSession, error) {
	user, _, err := s.GatewaySession(ctx, externalUserID, fnosUsername, administrator)
	if err != nil {
		return model.AuthSession{}, err
	}
	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.AuthSession{}, fmt.Errorf("starting fnOS browser session: %w", err)
	}
	defer tx.Rollback()
	session, err := s.createUserSessionTx(ctx, tx, user, now)
	if err != nil {
		return model.AuthSession{}, err
	}
	var sessionID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM user_sessions WHERE token_hash = ?`,
		security.HashToken(session.SessionToken)).Scan(&sessionID); err != nil {
		return model.AuthSession{}, fmt.Errorf("loading fnOS browser session: %w", err)
	}
	result, err := tx.ExecContext(ctx, `UPDATE fnos_identities
		SET session_id = ?, updated_at = ?
		WHERE fnos_user_id = ? AND user_id = ?`,
		sessionID, formatTime(now), strings.TrimSpace(externalUserID), user.ID)
	if err != nil {
		return model.AuthSession{}, fmt.Errorf("mapping fnOS browser session: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return model.AuthSession{}, fmt.Errorf("checking fnOS browser session mapping: %w", err)
	}
	if affected != 1 {
		return model.AuthSession{}, apperrors.ErrForbidden
	}
	if err := tx.Commit(); err != nil {
		return model.AuthSession{}, fmt.Errorf("committing fnOS browser session: %w", err)
	}
	principal := model.Principal{
		Kind: "user", ID: user.ID, OwnerID: user.ID, SessionID: sessionID,
		Role: user.Role, Now: s.clock,
	}
	s.audit(ctx, principal, "fnos.identity.login", "user", user.ID, "succeeded", "")
	return session, nil
}

// ResetGatewayPIN lets an explicitly authenticated fnOS identity replace the
// PIN of the matching local account without knowing its local password. The
// caller must already hold a valid local session for that same mapped account.
func (s *Service) ResetGatewayPIN(
	ctx context.Context,
	externalUserID string,
	localSessionToken string,
	pin string,
) (model.PINStatus, error) {
	principal, err := s.gatewayIdentityPrincipal(ctx, externalUserID, localSessionToken)
	if err != nil {
		return model.PINStatus{}, err
	}
	return s.resetPIN(ctx, principal, pin, nil, "fnos.pin.reset")
}

// UnlockGatewayPIN releases the workspace lock of the session that belongs to
// the verified fnOS identity. The unified gateway already authenticated that
// identity, so the PIN is not requested again; a session signed in as a
// different local account is rejected.
func (s *Service) UnlockGatewayPIN(
	ctx context.Context,
	externalUserID string,
	localSessionToken string,
) (model.PINStatus, error) {
	principal, err := s.gatewayIdentityPrincipal(ctx, externalUserID, localSessionToken)
	if err != nil {
		return model.PINStatus{}, err
	}
	return s.unlockPINForVerifiedSession(ctx, principal, "fnos.pin.unlock")
}

func (s *Service) gatewayIdentityPrincipal(
	ctx context.Context,
	externalUserID string,
	localSessionToken string,
) (model.Principal, error) {
	externalUserID = strings.TrimSpace(externalUserID)
	localSessionToken = strings.TrimSpace(localSessionToken)
	if externalUserID == "" || localSessionToken == "" {
		return model.Principal{}, apperrors.ErrUnauthorized
	}
	principal, err := s.AuthenticateUserSession(ctx, localSessionToken)
	if err != nil {
		return model.Principal{}, err
	}
	var mappedUserID string
	err = s.store.DB().QueryRowContext(ctx,
		"SELECT user_id FROM fnos_identities WHERE fnos_user_id = ?",
		externalUserID,
	).Scan(&mappedUserID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.Principal{}, apperrors.ErrForbidden
		}
		return model.Principal{}, fmt.Errorf("checking fnOS account identity: %w", err)
	}
	if mappedUserID != principal.ID {
		return model.Principal{}, apperrors.ErrForbidden
	}
	return principal, nil
}

// ChangeGatewayPasswordForIdentity verifies that the supplied browser session
// belongs to the fnOS identity before rotating the matching local password.
func (s *Service) ChangeGatewayPasswordForIdentity(
	ctx context.Context,
	externalUserID string,
	localSessionToken string,
	password string,
) error {
	principal, err := s.gatewayIdentityPrincipal(ctx, externalUserID, localSessionToken)
	if err != nil {
		return err
	}
	return s.ChangeGatewayPassword(ctx, principal, password)
}

// ChangeGatewayPassword changes only the authenticated gateway user's local
// password. It is called after the fnOS transport has verified the trusted
// Unix-socket identity and same-origin request boundary.
func (s *Service) ChangeGatewayPassword(ctx context.Context, principal model.Principal, password string) error {
	if principal.Kind != "user" || principal.ID == "" || principal.OwnerID != principal.ID {
		return apperrors.ErrUnauthorized
	}
	if err := validatePassword(password); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hashing gateway password: %w", err)
	}
	now := formatTime(s.clock())
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting gateway password change: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE users SET password_hash = ? WHERE id = ? AND status = 'active'", string(hash), principal.ID)
	if err != nil {
		return fmt.Errorf("updating gateway password: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return apperrors.ErrUnauthorized
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM user_recovery_codes WHERE user_id = ?", principal.ID); err != nil {
		return fmt.Errorf("invalidating gateway password recovery code: %w", err)
	}
	if principal.SessionID != "" {
		_, err = tx.ExecContext(ctx, `UPDATE user_sessions SET revoked_at = ?
			WHERE user_id = ? AND revoked_at IS NULL AND id <> ?`, now, principal.ID, principal.SessionID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE user_sessions SET revoked_at = ?
			WHERE user_id = ? AND revoked_at IS NULL`, now, principal.ID)
	}
	if err != nil {
		return fmt.Errorf("rotating sessions after gateway password change: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing gateway password change: %w", err)
	}
	s.audit(ctx, principal, "fnos.password.change", "user", principal.ID, "succeeded", "")
	return nil
}

// gatewayAccountName is the login username a fnOS identity should use. The
// fnOS user name is what the account is known by, so the login username and
// the display name carry the same value. The hashed fnos_<id> identifier is
// only an account identifier: it is used when the fnOS name cannot be an
// OpenMailX username at all.
func gatewayAccountName(fnosUsername, externalUserID string) string {
	if username, err := normalizeUsername(fnosUsername); err == nil {
		return username
	}
	return gatewayUsername(externalUserID)
}

// gatewayLoginUsername resolves the login username inside a transaction: the
// fnOS user name wins while no other account owns it, otherwise the fnos_<id>
// identifier keeps the account reachable and unique.
func gatewayLoginUsername(ctx context.Context, tx *sql.Tx, userID, fnosUsername, externalUserID string) (string, error) {
	preferred := gatewayAccountName(fnosUsername, externalUserID)
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, preferred).Scan(&owner)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return preferred, nil
	case err != nil:
		return "", fmt.Errorf("checking fnOS login username: %w", err)
	case owner == userID:
		return preferred, nil
	}
	return gatewayUsername(externalUserID), nil
}

func gatewayAccountMatches(user model.User, loginName, role string) bool {
	return user.Username == loginName && user.Name == loginName &&
		user.Role == role && user.Status == "active"
}

// syncGatewayAccount keeps the fnOS-backed account in step with the gateway
// identity: the login username and the display name stay identical, and the
// role and status follow the fnOS administrator flag.
func (s *Service) syncGatewayAccount(ctx context.Context, userID, fnosUsername, externalUserID, role string) (model.User, error) {
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.User{}, fmt.Errorf("starting fnOS account sync: %w", err)
	}
	defer tx.Rollback()
	user, err := s.syncGatewayAccountTx(ctx, tx, userID, fnosUsername, externalUserID, role)
	if err != nil {
		return model.User{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.User{}, fmt.Errorf("committing fnOS account sync: %w", err)
	}
	return user, nil
}

func (s *Service) syncGatewayAccountTx(
	ctx context.Context,
	tx *sql.Tx,
	userID, fnosUsername, externalUserID, role string,
) (model.User, error) {
	username, err := gatewayLoginUsername(ctx, tx, userID, fnosUsername, externalUserID)
	if err != nil {
		return model.User{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users
		SET username = ?, name = ?, role = ?, status = 'active' WHERE id = ?`,
		username, username, role, userID); err != nil {
		return model.User{}, fmt.Errorf("synchronizing fnOS account: %w", err)
	}
	return s.userByIDTx(ctx, tx, userID)
}

func cachedGatewaySession(key gatewaySessionCacheKey) (gatewaySessionCacheEntry, bool) {
	value, ok := gatewaySessionCache.Load(key)
	if !ok {
		return gatewaySessionCacheEntry{}, false
	}
	entry, ok := value.(gatewaySessionCacheEntry)
	if !ok || entry.token == "" || !time.Now().UTC().Before(entry.expiresAt) {
		gatewaySessionCache.Delete(key)
		return gatewaySessionCacheEntry{}, false
	}
	return entry, true
}

func gatewayUsername(externalUserID string) string {
	sum := sha256.Sum256([]byte(externalUserID))
	return "fnos_" + hex.EncodeToString(sum[:10])
}
