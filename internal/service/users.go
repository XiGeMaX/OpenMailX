package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
	"golang.org/x/crypto/bcrypt"
)

const (
	userSessionDuration    = 30 * 24 * time.Hour
	userSessionRenewWindow = 24 * time.Hour
	inviteAlphabet         = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

const maxUserAvatarLength = 400000

var (
	inviteCodePattern  = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{3,47}$`)
	usernamePattern    = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}._-]{1,31}$`)
	avatarImagePattern = regexp.MustCompile(`^data:image/(png|jpeg|webp);base64,[A-Za-z0-9+/]+={0,2}$`)
	avatarPresets      = map[string]struct{}{
		"star": {}, "shield": {}, "rocket": {}, "book": {},
		"heart": {}, "coffee": {}, "sparkles": {}, "compass": {},
		"cat": {}, "dog": {}, "bird": {}, "leaf": {},
		"flame": {}, "music": {}, "camera": {}, "mountain": {},
	}
	dummyPasswordHash = func() []byte {
		hash, _ := bcrypt.GenerateFromPassword([]byte("openmailx-invalid-password"), bcrypt.DefaultCost)
		return hash
	}()
)

type RegisterInput struct {
	Name       string `json:"name"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	InviteCode string `json:"inviteCode,omitempty"`
}

type LoginInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type GenerateRecoveryCodeInput struct {
	Password string `json:"password"`
}

type RecoveryCodeStatus struct {
	Configured bool `json:"configured"`
}

type RecoveryCodeResult struct {
	RecoveryCode string `json:"recoveryCode"`
}

type ResetPasswordInput struct {
	Username     string `json:"username"`
	RecoveryCode string `json:"recoveryCode"`
	NewPassword  string `json:"newPassword"`
}

type CreateInvitationInput struct {
	Code      string     `json:"code,omitempty"`
	Label     string     `json:"label,omitempty"`
	MaxUses   int        `json:"maxUses"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

type UpdateUserInput struct {
	Name     *string `json:"name,omitempty"`
	Username *string `json:"username,omitempty"`
	Password *string `json:"password,omitempty"`
	Role     *string `json:"role,omitempty"`
	Status   *string `json:"status,omitempty"`
	Avatar   *string `json:"avatar,omitempty"`
}

type UpdateInvitationInput struct {
	Label          *string    `json:"label,omitempty"`
	MaxUses        *int       `json:"maxUses,omitempty"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	ClearExpiresAt bool       `json:"clearExpiresAt,omitempty"`
}

func (s *Service) AuthStatus(ctx context.Context, sessionToken string) (model.AuthStatus, error) {
	var count int
	if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return model.AuthStatus{}, err
	}
	status := model.AuthStatus{SetupRequired: count == 0}
	if strings.TrimSpace(sessionToken) == "" {
		return status, nil
	}
	principal, err := s.AuthenticateUserSession(ctx, sessionToken)
	if err != nil {
		return status, nil
	}
	user, err := s.userByID(ctx, principal.ID)
	if err != nil {
		return status, err
	}
	status.Authenticated = true
	status.User = &user
	return status, nil
}

func (s *Service) Register(ctx context.Context, input RegisterInput) (model.RegistrationResult, error) {
	name := strings.TrimSpace(input.Name)
	username, err := normalizeUsername(input.Username)
	if err != nil {
		return model.RegistrationResult{}, err
	}
	if name == "" || len([]rune(name)) > 120 {
		return model.RegistrationResult{}, invalidField("name", "Enter a name between 1 and 120 characters.")
	}
	if err := validatePassword(input.Password); err != nil {
		return model.RegistrationResult{}, err
	}
	inviteCode := normalizeInvitationCode(input.InviteCode)
	if inviteCode != "" && !inviteCodePattern.MatchString(inviteCode) {
		return model.RegistrationResult{}, invalidInviteCode()
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return model.RegistrationResult{}, fmt.Errorf("hashing password: %w", err)
	}
	userID, err := security.NewID("usr")
	if err != nil {
		return model.RegistrationResult{}, err
	}
	s.registerMu.Lock()
	defer s.registerMu.Unlock()
	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.RegistrationResult{}, fmt.Errorf("starting registration: %w", err)
	}
	defer tx.Rollback()

	// Registration is serialized in-process because the first account
	// receives administrator access.
	_, err = tx.ExecContext(ctx, `INSERT INTO users(
		id, username, name, password_hash, role, status, created_at, approved_at
	) SELECT ?, ?, ?, ?,
		CASE WHEN NOT EXISTS (SELECT 1 FROM users) THEN 'admin' ELSE 'user' END,
		CASE WHEN NOT EXISTS (SELECT 1 FROM users) THEN 'active' ELSE 'pending' END,
		?,
		CASE WHEN NOT EXISTS (SELECT 1 FROM users) THEN ? ELSE NULL END`,
		userID, username, name, string(passwordHash), formatTime(now), formatTime(now))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "users.username") {
			return model.RegistrationResult{}, apperrors.New(409, "USERNAME_ALREADY_REGISTERED", "An account with this username already exists.")
		}
		return model.RegistrationResult{}, fmt.Errorf("creating user: %w", err)
	}

	user, err := s.userByIDTx(ctx, tx, userID)
	if err != nil {
		return model.RegistrationResult{}, err
	}
	if user.Role == model.RoleUser && inviteCode != "" {
		invitation, inviteErr := invitationByCodeTx(ctx, tx, inviteCode)
		if inviteErr != nil {
			return model.RegistrationResult{}, inviteErr
		}
		if !invitationAvailable(invitation, now) {
			return model.RegistrationResult{}, invalidInviteCode()
		}
		result, updateErr := tx.ExecContext(ctx, `UPDATE invitations SET used_count = used_count + 1
			WHERE id = ? AND revoked_at IS NULL AND used_count = ?`,
			invitation.ID, invitation.UsedCount)
		if updateErr != nil {
			return model.RegistrationResult{}, fmt.Errorf("redeeming invitation: %w", updateErr)
		}
		affected, _ := result.RowsAffected()
		if affected != 1 {
			return model.RegistrationResult{}, invalidInviteCode()
		}
		approvedAt := formatTime(now)
		if _, err := tx.ExecContext(ctx, `UPDATE users SET status = 'active', approved_at = ?, approved_by = ? WHERE id = ?`,
			approvedAt, invitation.CreatedBy, user.ID); err != nil {
			return model.RegistrationResult{}, fmt.Errorf("activating invited user: %w", err)
		}
		user.Status = "active"
		user.ApprovedAt = &now
	}

	result := model.RegistrationResult{
		User: user, RequiresApproval: user.Status == "pending",
	}
	if user.Status == "active" {
		recoveryCode, recoveryErr := s.replaceRecoveryCodeTx(ctx, tx, user.ID, now)
		if recoveryErr != nil {
			return model.RegistrationResult{}, recoveryErr
		}
		result.RecoveryCode = recoveryCode
		session, sessionErr := s.createUserSessionTx(ctx, tx, user, now)
		if sessionErr != nil {
			return model.RegistrationResult{}, sessionErr
		}
		result.Session = &session
	}
	if err := tx.Commit(); err != nil {
		return model.RegistrationResult{}, fmt.Errorf("committing registration: %w", err)
	}
	actor := model.Principal{Kind: "user", ID: user.ID, OwnerID: user.ID, Role: user.Role, Now: s.clock}
	s.audit(ctx, actor, "user.register", "user", user.ID, user.Status, "")
	return result, nil
}

func (s *Service) Login(ctx context.Context, input LoginInput) (model.AuthSession, error) {
	username, err := normalizeUsername(input.Username)
	if err != nil {
		return model.AuthSession{}, invalidCredentials()
	}
	var user model.User
	var passwordHash string
	err = s.store.DB().QueryRowContext(ctx, `SELECT id, username, name, password_hash, role, status, created_at, approved_at, last_login_at
		FROM users WHERE username = ?`, username).Scan(
		&user.ID, &user.Username, &user.Name, &passwordHash, &user.Role, &user.Status,
		new(string), new(sql.NullString), new(sql.NullString),
	)
	if errors.Is(err, sql.ErrNoRows) {
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(input.Password))
		return model.AuthSession{}, invalidCredentials()
	}
	if err != nil {
		return model.AuthSession{}, fmt.Errorf("loading login: %w", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(input.Password)) != nil {
		return model.AuthSession{}, invalidCredentials()
	}
	switch user.Status {
	case "pending":
		return model.AuthSession{}, apperrors.New(403, "REGISTRATION_PENDING", "This account is waiting for an administrator to approve it.")
	case "active":
	default:
		return model.AuthSession{}, apperrors.New(403, "ACCOUNT_NOT_ACTIVE", "This account is not active.")
	}
	user, err = s.userByID(ctx, user.ID)
	if err != nil {
		return model.AuthSession{}, err
	}
	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.AuthSession{}, err
	}
	defer tx.Rollback()
	session, err := s.createUserSessionTx(ctx, tx, user, now)
	if err != nil {
		return model.AuthSession{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE users SET last_login_at = ? WHERE id = ?", formatTime(now), user.ID); err != nil {
		return model.AuthSession{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.AuthSession{}, err
	}
	session.User.LastLoginAt = &now
	return session, nil
}

func (s *Service) AuthenticateUserSession(ctx context.Context, token string) (model.Principal, error) {
	var principal model.Principal
	var sessionID string
	var expiresRaw, createdAt string
	var revokedAt sql.NullString
	var username, name, role, status string
	err := s.store.DB().QueryRowContext(ctx, `SELECT s.id, s.expires_at, s.revoked_at, s.created_at,
		u.id, u.username, u.name, u.role, u.status
		FROM user_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ?`, security.HashToken(strings.TrimSpace(token))).Scan(
		&sessionID, &expiresRaw, &revokedAt, &createdAt,
		&principal.OwnerID, &username, &name, &role, &status,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return principal, apperrors.ErrUnauthorized
	}
	if err != nil {
		return principal, err
	}
	expiresAt := unixTime(expiresRaw)
	if revokedAt.Valid || status != "active" || !s.clock().Before(expiresAt) {
		return principal, apperrors.ErrUnauthorized
	}
	principal.Kind = "user"
	principal.ID = principal.OwnerID
	principal.SessionID = sessionID
	principal.Role = role
	principal.Now = s.clock
	now := s.clock()
	if expiresAt.Sub(now) <= userSessionRenewWindow {
		_, _ = s.store.DB().ExecContext(
			ctx,
			"UPDATE user_sessions SET last_used_at = ?, expires_at = ? WHERE id = ?",
			formatTime(now),
			formatTime(now.Add(userSessionDuration)),
			sessionID,
		)
	} else {
		_, _ = s.store.DB().ExecContext(
			ctx,
			"UPDATE user_sessions SET last_used_at = ? WHERE id = ?",
			formatTime(now),
			sessionID,
		)
	}
	return principal, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	_, err := s.store.DB().ExecContext(ctx, "UPDATE user_sessions SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL",
		formatTime(s.clock()), security.HashToken(strings.TrimSpace(token)))
	return err
}

func (s *Service) GetRecoveryCodeStatus(
	ctx context.Context,
	principal model.Principal,
) (RecoveryCodeStatus, error) {
	if principal.Kind != "user" {
		return RecoveryCodeStatus{}, apperrors.ErrForbidden
	}
	var configured bool
	if err := s.store.DB().QueryRowContext(
		ctx,
		`SELECT EXISTS(SELECT 1 FROM user_recovery_codes WHERE user_id = ?)`,
		principal.ID,
	).Scan(&configured); err != nil {
		return RecoveryCodeStatus{}, fmt.Errorf("checking password recovery code: %w", err)
	}
	return RecoveryCodeStatus{Configured: configured}, nil
}

func (s *Service) GenerateRecoveryCode(
	ctx context.Context,
	principal model.Principal,
	input GenerateRecoveryCodeInput,
) (RecoveryCodeResult, error) {
	if principal.Kind != "user" {
		return RecoveryCodeResult{}, apperrors.ErrForbidden
	}
	if err := s.verifyCurrentPassword(ctx, principal.ID, input.Password); err != nil {
		return RecoveryCodeResult{}, err
	}
	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return RecoveryCodeResult{}, fmt.Errorf("starting recovery code update: %w", err)
	}
	defer tx.Rollback()
	code, err := s.replaceRecoveryCodeTx(ctx, tx, principal.ID, now)
	if err != nil {
		return RecoveryCodeResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return RecoveryCodeResult{}, fmt.Errorf("committing recovery code update: %w", err)
	}
	s.audit(ctx, principal, "user.recovery_code.rotate", "user", principal.ID, "succeeded", "")
	return RecoveryCodeResult{RecoveryCode: code}, nil
}

func (s *Service) ResetPasswordWithRecovery(
	ctx context.Context,
	input ResetPasswordInput,
) error {
	if err := validatePassword(input.NewPassword); err != nil {
		return err
	}
	username, err := normalizeUsername(input.Username)
	if err != nil {
		return invalidRecoveryCode()
	}
	code := normalizeRecoveryCode(input.RecoveryCode)
	if code == "" {
		return invalidRecoveryCode()
	}
	var userID, status, codeHash string
	err = s.store.DB().QueryRowContext(ctx, `SELECT u.id, u.status, r.code_hash
		FROM users u JOIN user_recovery_codes r ON r.user_id = u.id
		WHERE u.username = ?`, username).Scan(&userID, &status, &codeHash)
	if errors.Is(err, sql.ErrNoRows) {
		return invalidRecoveryCode()
	}
	if err != nil {
		return fmt.Errorf("loading password recovery code: %w", err)
	}
	if status != "active" || !security.TokenMatches(code, codeHash) {
		return invalidRecoveryCode()
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(input.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hashing replacement password: %w", err)
	}
	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting password recovery: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ?
		WHERE id = ? AND status = 'active'
			AND EXISTS (
				SELECT 1 FROM user_recovery_codes
				WHERE user_id = users.id AND code_hash = ?
			)`,
		string(passwordHash), userID, codeHash,
	)
	if err != nil {
		return fmt.Errorf("updating recovered password: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking recovered password update: %w", err)
	}
	if affected != 1 {
		return invalidRecoveryCode()
	}
	result, err = tx.ExecContext(ctx,
		"DELETE FROM user_recovery_codes WHERE user_id = ? AND code_hash = ?",
		userID, codeHash,
	)
	if err != nil {
		return fmt.Errorf("consuming recovery code: %w", err)
	}
	affected, err = result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking consumed recovery code: %w", err)
	}
	if affected != 1 {
		return invalidRecoveryCode()
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE user_sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL",
		formatTime(now), userID,
	); err != nil {
		return fmt.Errorf("revoking sessions after password recovery: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing password recovery: %w", err)
	}
	actor := model.Principal{
		Kind: "user", ID: userID, OwnerID: userID, Now: s.clock,
	}
	s.audit(ctx, actor, "user.password.recovered", "user", userID, "succeeded", "")
	return nil
}

func (s *Service) CurrentUser(ctx context.Context, principal model.Principal) (model.User, error) {
	if principal.Kind != "user" {
		return model.User{}, apperrors.ErrForbidden
	}
	return s.userByID(ctx, principal.ID)
}

func (s *Service) ListUsers(ctx context.Context, principal model.Principal) ([]model.User, error) {
	if err := s.requireAdmin(principal); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, username, name, role, status, avatar, created_at, approved_at, last_login_at
		FROM users ORDER BY CASE status WHEN 'pending' THEN 0 WHEN 'active' THEN 1 ELSE 2 END, created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.User
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, user)
	}
	if result == nil {
		result = []model.User{}
	}
	return result, rows.Err()
}

func (s *Service) UpdateUser(ctx context.Context, principal model.Principal, userID string, input UpdateUserInput) (model.User, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.User{}, err
	}
	if input.Name == nil && input.Username == nil && input.Password == nil && input.Role == nil && input.Status == nil && input.Avatar == nil {
		return model.User{}, invalidField("user", "Choose at least one account field to update.")
	}

	var name, username, role, status, avatar *string
	if input.Name != nil {
		value := strings.TrimSpace(*input.Name)
		if value == "" || utf8.RuneCountInString(value) > 120 {
			return model.User{}, invalidField("name", "Enter a name between 1 and 120 characters.")
		}
		name = &value
	}
	if input.Username != nil {
		value, err := normalizeUsername(*input.Username)
		if err != nil {
			return model.User{}, err
		}
		username = &value
	}
	if input.Role != nil {
		value := strings.ToLower(strings.TrimSpace(*input.Role))
		if value != model.RoleAdmin && value != model.RoleUser {
			return model.User{}, invalidField("role", "Choose either administrator or member.")
		}
		role = &value
	}
	if input.Status != nil {
		value := strings.ToLower(strings.TrimSpace(*input.Status))
		if value != "active" && value != "disabled" {
			return model.User{}, invalidField("status", "Choose either active or disabled.")
		}
		status = &value
	}
	if input.Avatar != nil {
		value, avatarErr := normalizeUserAvatar(*input.Avatar)
		if avatarErr != nil {
			return model.User{}, avatarErr
		}
		avatar = &value
	}
	var passwordHash []byte
	if input.Password != nil {
		if err := validatePassword(*input.Password); err != nil {
			return model.User{}, err
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(*input.Password), bcrypt.DefaultCost)
		if err != nil {
			return model.User{}, fmt.Errorf("hashing password: %w", err)
		}
		passwordHash = hash
	}

	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.User{}, fmt.Errorf("starting user update: %w", err)
	}
	defer tx.Rollback()
	existing, err := s.userByIDTx(ctx, tx, userID)
	if err != nil {
		return model.User{}, err
	}

	sets := make([]string, 0, 5)
	args := make([]any, 0, 6)
	passwordChanged := false
	if name != nil && *name != existing.Name {
		sets = append(sets, "name = ?")
		args = append(args, *name)
	}
	if username != nil && *username != existing.Username {
		sets = append(sets, "username = ?")
		args = append(args, *username)
	}
	if passwordHash != nil {
		sets = append(sets, "password_hash = ?")
		args = append(args, string(passwordHash))
		passwordChanged = true
	}
	roleChanged := false
	if role != nil && *role != existing.Role {
		if existing.ID == principal.ID {
			return model.User{}, apperrors.New(409, "USER_SELF_PROTECTED", "You cannot change your own administrator role or disable your own account.")
		}
		if existing.Status != "active" && existing.Status != "disabled" {
			return model.User{}, apperrors.New(409, "USER_NOT_EDITABLE", "Approve or reject pending registrations before changing their access.")
		}
		sets = append(sets, "role = ?")
		args = append(args, *role)
		roleChanged = true
	}
	avatarChanged := false
	if avatar != nil && *avatar != existing.Avatar {
		sets = append(sets, "avatar = ?")
		args = append(args, *avatar)
		avatarChanged = true
	}
	statusChanged := false
	if status != nil && *status != existing.Status {
		if existing.ID == principal.ID {
			return model.User{}, apperrors.New(409, "USER_SELF_PROTECTED", "You cannot change your own administrator role or disable your own account.")
		}
		if existing.Status != "active" && existing.Status != "disabled" {
			return model.User{}, apperrors.New(409, "USER_NOT_EDITABLE", "Approve or reject pending registrations before changing their access.")
		}
		sets = append(sets, "status = ?")
		args = append(args, *status)
		statusChanged = true
	}
	if len(sets) == 0 {
		return existing, nil
	}

	args = append(args, userID)
	if _, err := tx.ExecContext(ctx, "UPDATE users SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "users.username") {
			return model.User{}, apperrors.New(409, "USERNAME_ALREADY_REGISTERED", "An account with this username already exists.")
		}
		return model.User{}, fmt.Errorf("updating user: %w", err)
	}

	revokeSessions := statusChanged && status != nil && *status == "disabled"
	if passwordChanged || revokeSessions {
		query := "UPDATE user_sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL"
		sessionArgs := []any{formatTime(s.clock()), userID}
		if passwordChanged && !revokeSessions && existing.ID == principal.ID && principal.SessionID != "" {
			query += " AND id <> ?"
			sessionArgs = append(sessionArgs, principal.SessionID)
		}
		if _, err := tx.ExecContext(ctx, query, sessionArgs...); err != nil {
			return model.User{}, fmt.Errorf("revoking user sessions: %w", err)
		}
	}
	if passwordChanged {
		if _, err := tx.ExecContext(ctx, "DELETE FROM user_recovery_codes WHERE user_id = ?", userID); err != nil {
			return model.User{}, fmt.Errorf("invalidating password recovery code: %w", err)
		}
	}

	updated, err := s.userByIDTx(ctx, tx, userID)
	if err != nil {
		return model.User{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.User{}, fmt.Errorf("committing user update: %w", err)
	}
	action := "user.update"
	if passwordChanged && !roleChanged && !statusChanged && !avatarChanged && (name == nil || *name == existing.Name) && (username == nil || *username == existing.Username) {
		action = "user.password.reset"
	}
	s.audit(ctx, principal, action, "user", userID, "succeeded", "")
	return updated, nil
}

func (s *Service) ApproveUser(ctx context.Context, principal model.Principal, userID string) (model.User, error) {
	return s.decideUser(ctx, principal, userID, "active")
}

func (s *Service) RejectUser(ctx context.Context, principal model.Principal, userID string) (model.User, error) {
	return s.decideUser(ctx, principal, userID, "rejected")
}

func (s *Service) decideUser(ctx context.Context, principal model.Principal, userID, status string) (model.User, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.User{}, err
	}
	now := formatTime(s.clock())
	result, err := s.store.DB().ExecContext(ctx, `UPDATE users SET status = ?, approved_at = ?, approved_by = ?
		WHERE id = ? AND status = 'pending'`, status, now, principal.ID, userID)
	if err != nil {
		return model.User{}, err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return model.User{}, apperrors.New(409, "USER_NOT_PENDING", "This registration is no longer waiting for approval.")
	}
	action := "user.approve"
	if status == "rejected" {
		action = "user.reject"
	}
	s.audit(ctx, principal, action, "user", userID, "succeeded", "")
	return s.userByID(ctx, userID)
}

func (s *Service) ListInvitations(ctx context.Context, principal model.Principal) ([]model.Invitation, error) {
	if err := s.requireAdmin(principal); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT i.id, i.code, i.label, i.max_uses, i.used_count,
		i.expires_at, i.revoked_at, i.created_by, u.name, i.created_at
		FROM invitations i JOIN users u ON u.id = i.created_by ORDER BY i.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.Invitation
	for rows.Next() {
		invitation, err := scanInvitation(rows)
		if err != nil {
			return nil, err
		}
		invitation.Status = invitationStatus(invitation, s.clock())
		result = append(result, invitation)
	}
	if result == nil {
		result = []model.Invitation{}
	}
	return result, rows.Err()
}

func (s *Service) CreateInvitation(ctx context.Context, principal model.Principal, input CreateInvitationInput) (model.Invitation, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.Invitation{}, err
	}
	label := strings.TrimSpace(input.Label)
	if len([]rune(label)) > 120 {
		return model.Invitation{}, invalidField("label", "Keep the invitation label under 120 characters.")
	}
	if input.MaxUses < 0 || input.MaxUses > 100 {
		return model.Invitation{}, invalidField("maxUses", "Choose between 0 and 100 uses; 0 means unlimited.")
	}
	now := s.clock()
	if input.ExpiresAt != nil && !input.ExpiresAt.After(now) {
		return model.Invitation{}, invalidField("expiresAt", "Choose an expiry time in the future.")
	}
	code := normalizeInvitationCode(input.Code)
	custom := code != ""
	if custom && !inviteCodePattern.MatchString(code) {
		return model.Invitation{}, invalidField("code", "Use 4 to 48 letters, numbers, hyphens, or underscores.")
	}
	id, err := security.NewID("inv")
	if err != nil {
		return model.Invitation{}, err
	}
	var expires any
	if input.ExpiresAt != nil {
		expires = formatTime(input.ExpiresAt.UTC())
	}
	attempts := 1
	if !custom {
		attempts = 8
	}
	for attempt := 0; attempt < attempts; attempt++ {
		if !custom {
			code, err = newInvitationCode()
			if err != nil {
				return model.Invitation{}, err
			}
		}
		_, err = s.store.DB().ExecContext(ctx, `INSERT INTO invitations(
			id, code, label, max_uses, used_count, expires_at, created_by, created_at
		) VALUES (?, ?, ?, ?, 0, ?, ?, ?)`, id, code, label, input.MaxUses, expires, principal.ID, formatTime(now))
		if err == nil {
			break
		}
		if !custom && strings.Contains(strings.ToLower(err.Error()), "invitations.code") {
			continue
		}
		if custom && strings.Contains(strings.ToLower(err.Error()), "invitations.code") {
			return model.Invitation{}, apperrors.New(409, "INVITE_CODE_TAKEN", "That invitation code is already in use.")
		}
		return model.Invitation{}, fmt.Errorf("creating invitation: %w", err)
	}
	if err != nil {
		return model.Invitation{}, fmt.Errorf("creating invitation code: %w", err)
	}
	creator, err := s.CurrentUser(ctx, principal)
	if err != nil {
		return model.Invitation{}, err
	}
	invitation := model.Invitation{
		ID: id, Code: code, Label: label, MaxUses: input.MaxUses, ExpiresAt: input.ExpiresAt,
		CreatedBy: principal.ID, CreatorName: creator.Name, CreatedAt: now,
	}
	invitation.Status = invitationStatus(invitation, now)
	s.audit(ctx, principal, "invitation.create", "invitation", id, "succeeded", "")
	return invitation, nil
}

func (s *Service) UpdateInvitation(ctx context.Context, principal model.Principal, id string, input UpdateInvitationInput) (model.Invitation, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.Invitation{}, err
	}
	if input.Label == nil && input.MaxUses == nil && input.ExpiresAt == nil && !input.ClearExpiresAt {
		return model.Invitation{}, invalidField("invitation", "Choose at least one invitation field to update.")
	}
	if input.ClearExpiresAt && input.ExpiresAt != nil {
		return model.Invitation{}, invalidField("expiresAt", "Leave the expiry empty to remove it.")
	}
	invitation, err := s.invitationByID(ctx, id)
	if err != nil {
		return model.Invitation{}, err
	}
	if invitation.RevokedAt != nil {
		return model.Invitation{}, apperrors.New(409, "INVITATION_REVOKED", "Revoked invitations cannot be edited.")
	}
	if input.Label != nil {
		label := strings.TrimSpace(*input.Label)
		if len([]rune(label)) > 120 {
			return model.Invitation{}, invalidField("label", "Keep the invitation label under 120 characters.")
		}
		invitation.Label = label
	}
	if input.MaxUses != nil {
		if *input.MaxUses < 0 || *input.MaxUses > 100 {
			return model.Invitation{}, invalidField("maxUses", "Choose between 0 and 100 uses; 0 means unlimited.")
		}
		if *input.MaxUses > 0 && *input.MaxUses < invitation.UsedCount {
			return model.Invitation{}, invalidField("maxUses", "The use limit cannot be lower than the number of times this invitation has already been used.")
		}
		invitation.MaxUses = *input.MaxUses
	}
	now := s.clock()
	if input.ClearExpiresAt {
		invitation.ExpiresAt = nil
	} else if input.ExpiresAt != nil {
		expiresAt := input.ExpiresAt.UTC()
		if !expiresAt.After(now) {
			return model.Invitation{}, invalidField("expiresAt", "Choose an expiry time in the future.")
		}
		invitation.ExpiresAt = &expiresAt
	}
	var expires any
	if invitation.ExpiresAt != nil {
		expires = formatTime(invitation.ExpiresAt.UTC())
	}
	result, err := s.store.DB().ExecContext(ctx, `UPDATE invitations SET label = ?, max_uses = ?, expires_at = ?
		WHERE id = ? AND revoked_at IS NULL`, invitation.Label, invitation.MaxUses, expires, id)
	if err != nil {
		return model.Invitation{}, fmt.Errorf("updating invitation: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return model.Invitation{}, apperrors.New(409, "INVITATION_REVOKED", "Revoked invitations cannot be edited.")
	}
	updated, err := s.invitationByID(ctx, id)
	if err != nil {
		return model.Invitation{}, err
	}
	updated.Status = invitationStatus(updated, s.clock())
	s.audit(ctx, principal, "invitation.update", "invitation", id, "succeeded", "")
	return updated, nil
}

func (s *Service) RevokeInvitation(ctx context.Context, principal model.Principal, id string) (model.Invitation, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.Invitation{}, err
	}
	now := s.clock()
	result, err := s.store.DB().ExecContext(ctx, "UPDATE invitations SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL", formatTime(now), id)
	if err != nil {
		return model.Invitation{}, err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return model.Invitation{}, apperrors.ErrNotFound
	}
	s.audit(ctx, principal, "invitation.revoke", "invitation", id, "succeeded", "")
	var invitation model.Invitation
	var expires, revoked sql.NullString
	var created string
	err = s.store.DB().QueryRowContext(ctx, `SELECT i.id, i.code, i.label, i.max_uses, i.used_count,
		i.expires_at, i.revoked_at, i.created_by, u.name, i.created_at
		FROM invitations i JOIN users u ON u.id = i.created_by WHERE i.id = ?`, id).Scan(
		&invitation.ID, &invitation.Code, &invitation.Label, &invitation.MaxUses, &invitation.UsedCount,
		&expires, &revoked, &invitation.CreatedBy, &invitation.CreatorName, &created,
	)
	if err != nil {
		return model.Invitation{}, err
	}
	invitation.CreatedAt = unixTime(created)
	if expires.Valid {
		value := unixTime(expires.String)
		invitation.ExpiresAt = &value
	}
	if revoked.Valid {
		value := unixTime(revoked.String)
		invitation.RevokedAt = &value
	}
	invitation.Status = invitationStatus(invitation, s.clock())
	return invitation, nil
}

func (s *Service) createUserSessionTx(ctx context.Context, tx *sql.Tx, user model.User, now time.Time) (model.AuthSession, error) {
	token, _, hash, err := security.NewToken("omx_user")
	if err != nil {
		return model.AuthSession{}, err
	}
	id, err := security.NewID("ses")
	if err != nil {
		return model.AuthSession{}, err
	}
	expiresAt := now.Add(userSessionDuration)
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_sessions(id, user_id, token_hash, created_at, expires_at, pin_last_activity_at)
		VALUES (?, ?, ?, ?, ?, ?)`, id, user.ID, hash, formatTime(now), formatTime(expiresAt), formatTime(now)); err != nil {
		return model.AuthSession{}, fmt.Errorf("creating user session: %w", err)
	}
	_, _ = tx.ExecContext(ctx, "DELETE FROM user_sessions WHERE expires_at < ? OR revoked_at IS NOT NULL", formatTime(now.Add(-24*time.Hour)))
	return model.AuthSession{User: user, SessionToken: token, ExpiresAt: expiresAt}, nil
}

func (s *Service) verifyCurrentPassword(ctx context.Context, userID, password string) error {
	var passwordHash string
	err := s.store.DB().QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id = ?", userID).Scan(&passwordHash)
	if errors.Is(err, sql.ErrNoRows) {
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
		return invalidCredentials()
	}
	if err != nil {
		return fmt.Errorf("loading current password: %w", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) != nil {
		return invalidCredentials()
	}
	return nil
}

func (s *Service) replaceRecoveryCodeTx(
	ctx context.Context,
	tx *sql.Tx,
	userID string,
	now time.Time,
) (string, error) {
	code, err := newRecoveryCode()
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_recovery_codes(user_id, code_hash, created_at)
		VALUES (?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET code_hash = excluded.code_hash, created_at = excluded.created_at`,
		userID, security.HashToken(normalizeRecoveryCode(code)), formatTime(now),
	); err != nil {
		return "", fmt.Errorf("saving password recovery code: %w", err)
	}
	return code, nil
}

func (s *Service) userByID(ctx context.Context, id string) (model.User, error) {
	user, err := scanUser(s.store.DB().QueryRowContext(ctx, `SELECT id, username, name, role, status, avatar, created_at, approved_at, last_login_at
		FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, apperrors.ErrNotFound
	}
	return user, err
}

func (s *Service) userByIDTx(ctx context.Context, tx *sql.Tx, id string) (model.User, error) {
	user, err := scanUser(tx.QueryRowContext(ctx, `SELECT id, username, name, role, status, avatar, created_at, approved_at, last_login_at
		FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, apperrors.ErrNotFound
	}
	return user, err
}

func scanUser(row scanner) (model.User, error) {
	var user model.User
	var created string
	var approved, lastLogin sql.NullString
	if err := row.Scan(&user.ID, &user.Username, &user.Name, &user.Role, &user.Status, &user.Avatar, &created, &approved, &lastLogin); err != nil {
		return user, err
	}
	user.CreatedAt = unixTime(created)
	if approved.Valid {
		value := unixTime(approved.String)
		user.ApprovedAt = &value
	}
	if lastLogin.Valid {
		value := unixTime(lastLogin.String)
		user.LastLoginAt = &value
	}
	return user, nil
}

func scanInvitation(row scanner) (model.Invitation, error) {
	var invitation model.Invitation
	var expires, revoked sql.NullString
	var created string
	if err := row.Scan(
		&invitation.ID, &invitation.Code, &invitation.Label, &invitation.MaxUses, &invitation.UsedCount,
		&expires, &revoked, &invitation.CreatedBy, &invitation.CreatorName, &created,
	); err != nil {
		return invitation, err
	}
	invitation.CreatedAt = unixTime(created)
	if expires.Valid {
		value := unixTime(expires.String)
		invitation.ExpiresAt = &value
	}
	if revoked.Valid {
		value := unixTime(revoked.String)
		invitation.RevokedAt = &value
	}
	return invitation, nil
}

func invitationByCodeTx(ctx context.Context, tx *sql.Tx, code string) (model.Invitation, error) {
	invitation, err := scanInvitation(tx.QueryRowContext(ctx, `SELECT i.id, i.code, i.label, i.max_uses, i.used_count,
		i.expires_at, i.revoked_at, i.created_by, u.name, i.created_at
		FROM invitations i JOIN users u ON u.id = i.created_by WHERE i.code = ?`, code))
	if errors.Is(err, sql.ErrNoRows) {
		return invitation, invalidInviteCode()
	}
	return invitation, err
}

func (s *Service) invitationByID(ctx context.Context, id string) (model.Invitation, error) {
	invitation, err := scanInvitation(s.store.DB().QueryRowContext(ctx, `SELECT i.id, i.code, i.label, i.max_uses, i.used_count,
		i.expires_at, i.revoked_at, i.created_by, u.name, i.created_at
		FROM invitations i JOIN users u ON u.id = i.created_by WHERE i.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return model.Invitation{}, apperrors.ErrNotFound
	}
	return invitation, err
}

func invitationAvailable(invitation model.Invitation, now time.Time) bool {
	if invitation.RevokedAt != nil {
		return false
	}
	if invitation.ExpiresAt != nil && !invitation.ExpiresAt.After(now) {
		return false
	}
	return invitation.MaxUses == 0 || invitation.UsedCount < invitation.MaxUses
}

func invitationStatus(invitation model.Invitation, now time.Time) string {
	if invitation.RevokedAt != nil {
		return "revoked"
	}
	if invitation.ExpiresAt != nil && !invitation.ExpiresAt.After(now) {
		return "expired"
	}
	if invitation.MaxUses > 0 && invitation.UsedCount >= invitation.MaxUses {
		return "exhausted"
	}
	return "active"
}

// normalizeUserAvatar accepts an empty value (clear the avatar), a preset icon
// id such as "preset:star", or a small inline image so avatars stay inside the
// encrypted database instead of the filesystem.
func normalizeUserAvatar(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > maxUserAvatarLength {
		return "", invalidField("avatar", "The avatar image is too large.")
	}
	if name, ok := strings.CutPrefix(trimmed, "preset:"); ok {
		if _, valid := avatarPresets[name]; valid {
			return trimmed, nil
		}
		return "", invalidField("avatar", "Choose one of the preset avatars or upload an image.")
	}
	if avatarImagePattern.MatchString(trimmed) {
		return trimmed, nil
	}
	return "", invalidField("avatar", "Choose one of the preset avatars or upload a PNG, JPEG, or WebP image.")
}

func normalizeUsername(value string) (string, error) {
	username := strings.ToLower(strings.TrimSpace(value))
	if utf8.RuneCountInString(username) < 2 || utf8.RuneCountInString(username) > 32 || !usernamePattern.MatchString(username) {
		return "", invalidField("username", "Use a username between 2 and 32 letters, numbers, dots, hyphens, or underscores.")
	}
	return username, nil
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < 6 || len(password) > 72 {
		return invalidField("password", "Use a password between 6 and 72 characters.")
	}
	return nil
}

func normalizeInvitationCode(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}

func newInvitationCode() (string, error) {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generating invitation code: %w", err)
	}
	encoded := make([]byte, len(random))
	for index, value := range random {
		encoded[index] = inviteAlphabet[int(value)%len(inviteAlphabet)]
	}
	return "OMX-" + string(encoded[:4]) + "-" + string(encoded[4:]), nil
}

func newRecoveryCode() (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generating password recovery code: %w", err)
	}
	encoded := make([]byte, len(random))
	for index, value := range random {
		encoded[index] = inviteAlphabet[int(value)%len(inviteAlphabet)]
	}
	return "OMX-RCV-" + string(encoded[:4]) + "-" + string(encoded[4:8]) + "-" +
		string(encoded[8:12]) + "-" + string(encoded[12:]), nil
}

func normalizeRecoveryCode(value string) string {
	replacer := strings.NewReplacer("-", "", " ", "")
	return replacer.Replace(strings.ToUpper(strings.TrimSpace(value)))
}

func invalidCredentials() error {
	return apperrors.New(401, "INVALID_CREDENTIALS", "The username or password is incorrect.")
}

func invalidRecoveryCode() error {
	return apperrors.New(401, "INVALID_RECOVERY_CODE", "The username or recovery code is invalid.")
}

func invalidInviteCode() error {
	return apperrors.New(422, "INVITE_CODE_INVALID", "This invitation code is invalid, expired, revoked, or no longer available.")
}
