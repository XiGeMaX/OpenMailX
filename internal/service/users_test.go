package service

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

func registerTestUser(t *testing.T, app *Service, name, username, password, invite string) model.RegistrationResult {
	t.Helper()
	result, err := app.Register(t.Context(), RegisterInput{
		Name: name, Username: username, Password: password, InviteCode: invite,
	})
	requireNoError(t, err)
	return result
}

func TestRegistrationUsesUsernameAndSixCharacterPasswordMinimum(t *testing.T) {
	app := newTestService(t, false)
	_, err := app.Register(t.Context(), RegisterInput{
		Name: "Owner", Username: "Owner.Name", Password: "12345",
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")

	result, err := app.Register(t.Context(), RegisterInput{
		Name: "Owner", Username: "Owner.Name", Password: "123456",
	})
	requireNoError(t, err)
	if result.User.Username != "owner.name" {
		t.Fatalf("registered username = %q, want owner.name", result.User.Username)
	}
	session, err := app.Login(t.Context(), LoginInput{Username: "OWNER.NAME", Password: "123456"})
	requireNoError(t, err)
	if session.User.ID != result.User.ID {
		t.Fatalf("login user = %+v, want %s", session.User, result.User.ID)
	}
}

func TestRecoveryCodeResetsPasswordAndRevokesSessions(t *testing.T) {
	app := newTestService(t, false)
	registered := registerTestUser(t, app, "Owner", "owner", "initial-password", "")
	if registered.RecoveryCode == "" || registered.Session == nil {
		t.Fatalf("registration = %+v, want a one-time recovery code and session", registered)
	}
	principal, err := app.AuthenticateUserSession(t.Context(), registered.Session.SessionToken)
	requireNoError(t, err)
	status, err := app.GetRecoveryCodeStatus(t.Context(), principal)
	requireNoError(t, err)
	if !status.Configured {
		t.Fatal("new account recovery code is not configured")
	}

	rotated, err := app.GenerateRecoveryCode(t.Context(), principal, GenerateRecoveryCodeInput{
		Password: "initial-password",
	})
	requireNoError(t, err)
	if rotated.RecoveryCode == "" || rotated.RecoveryCode == registered.RecoveryCode {
		t.Fatal("rotating the recovery code did not issue a new code")
	}
	err = app.ResetPasswordWithRecovery(t.Context(), ResetPasswordInput{
		Username:     registered.User.Username,
		RecoveryCode: registered.RecoveryCode,
		NewPassword:  "replacement-password",
	})
	requireErrorCode(t, err, "INVALID_RECOVERY_CODE")
	err = app.ResetPasswordWithRecovery(t.Context(), ResetPasswordInput{
		Username:     registered.User.Username,
		RecoveryCode: rotated.RecoveryCode,
		NewPassword:  "replacement-password",
	})
	requireNoError(t, err)

	_, err = app.AuthenticateUserSession(t.Context(), registered.Session.SessionToken)
	requireErrorIs(t, err, apperrors.ErrUnauthorized)
	_, err = app.Login(t.Context(), LoginInput{Username: "owner", Password: "initial-password"})
	requireErrorCode(t, err, "INVALID_CREDENTIALS")
	session, err := app.Login(t.Context(), LoginInput{Username: "owner", Password: "replacement-password"})
	requireNoError(t, err)
	if session.User.ID != registered.User.ID {
		t.Fatalf("recovered login user = %s, want %s", session.User.ID, registered.User.ID)
	}
	recoveredPrincipal, err := app.AuthenticateUserSession(t.Context(), session.SessionToken)
	requireNoError(t, err)
	err = app.ResetPasswordWithRecovery(t.Context(), ResetPasswordInput{
		Username:     registered.User.Username,
		RecoveryCode: rotated.RecoveryCode,
		NewPassword:  "another-password",
	})
	requireErrorCode(t, err, "INVALID_RECOVERY_CODE")
	status, err = app.GetRecoveryCodeStatus(t.Context(), recoveredPrincipal)
	requireNoError(t, err)
	if status.Configured {
		t.Fatal("consumed recovery code is still configured")
	}
}

func TestConcurrentRegistrationCreatesExactlyOneAdmin(t *testing.T) {
	app := newTestService(t, false)
	const attempts = 6
	results := make(chan model.RegistrationResult, attempts)
	errs := make(chan error, attempts)
	var wait sync.WaitGroup
	for index := range attempts {
		wait.Add(1)
		go func() {
			defer wait.Done()
			result, err := app.Register(t.Context(), RegisterInput{
				Name:     "Founder",
				Username: fmt.Sprintf("founder-%d", index),
				Password: "correct-horse-battery",
			})
			results <- result
			errs <- err
		}()
	}
	wait.Wait()
	close(results)
	close(errs)
	for err := range errs {
		requireNoError(t, err)
	}
	adminCount := 0
	for result := range results {
		switch result.User.Role {
		case model.RoleAdmin:
			adminCount++
			if result.User.Status != "active" || result.Session == nil {
				t.Fatalf("admin registration = %+v", result)
			}
		case model.RoleUser:
			if result.User.Status != "pending" || !result.RequiresApproval || result.Session != nil {
				t.Fatalf("later registration = %+v", result)
			}
		default:
			t.Fatalf("unexpected role in %+v", result)
		}
	}
	if adminCount != 1 {
		t.Fatalf("admin registrations = %d, want 1", adminCount)
	}
}

func TestRegistrationRequiresApprovalWithoutInvitation(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	adminPrincipal, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireNoError(t, err)

	pending := registerTestUser(t, app, "Member", "member", "member-password-123", "")
	if pending.User.Role != model.RoleUser || pending.User.Status != "pending" || !pending.RequiresApproval || pending.Session != nil {
		t.Fatalf("pending registration = %+v", pending)
	}
	_, err = app.Login(t.Context(), LoginInput{Username: "member", Password: "member-password-123"})
	requireErrorCode(t, err, "REGISTRATION_PENDING")

	users, err := app.ListUsers(t.Context(), adminPrincipal)
	requireNoError(t, err)
	if len(users) != 2 || users[0].Status != "pending" {
		t.Fatalf("users = %+v", users)
	}
	approved, err := app.ApproveUser(t.Context(), adminPrincipal, pending.User.ID)
	requireNoError(t, err)
	if approved.Status != "active" || approved.ApprovedAt == nil {
		t.Fatalf("approved user = %+v", approved)
	}
	session, err := app.Login(t.Context(), LoginInput{Username: "member", Password: "member-password-123"})
	requireNoError(t, err)
	if session.User.ID != pending.User.ID {
		t.Fatalf("login user = %+v", session.User)
	}
}

func TestCustomInvitationActivatesUserAndHonorsLimits(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	adminPrincipal, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireNoError(t, err)
	expires := testEpoch.Add(24 * time.Hour)
	invitation, err := app.CreateInvitation(t.Context(), adminPrincipal, CreateInvitationInput{
		Code: "team-2026", Label: "Launch team", MaxUses: 1, ExpiresAt: &expires,
	})
	requireNoError(t, err)
	if invitation.Code != "TEAM-2026" || invitation.Status != "active" {
		t.Fatalf("invitation = %+v", invitation)
	}

	invited := registerTestUser(t, app, "Invited", "invited", "invited-password-123", "team-2026")
	if invited.User.Status != "active" || invited.User.Role != model.RoleUser || invited.Session == nil || invited.RequiresApproval {
		t.Fatalf("invited registration = %+v", invited)
	}
	_, err = app.Register(t.Context(), RegisterInput{
		Name: "Too late", Username: "late", Password: "late-password-123", InviteCode: "TEAM-2026",
	})
	requireErrorCode(t, err, "INVITE_CODE_INVALID")

	invitations, err := app.ListInvitations(t.Context(), adminPrincipal)
	requireNoError(t, err)
	if len(invitations) != 1 || invitations[0].UsedCount != 1 || invitations[0].Status != "exhausted" {
		t.Fatalf("invitations = %+v", invitations)
	}
}

func TestInvitationExpiryAndRevocationRejectRegistration(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	adminPrincipal, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireNoError(t, err)
	expires := testEpoch.Add(time.Hour)
	expired, err := app.CreateInvitation(t.Context(), adminPrincipal, CreateInvitationInput{
		Code: "EXPIRE-ME", MaxUses: 1, ExpiresAt: &expires,
	})
	requireNoError(t, err)

	now := expires.Add(time.Second)
	app.clock = func() time.Time { return now }
	_, err = app.Register(t.Context(), RegisterInput{
		Name: "Expired", Username: "expired", Password: "expired-password-123", InviteCode: "EXPIRE-ME",
	})
	requireErrorCode(t, err, "INVITE_CODE_INVALID")

	revoked, err := app.CreateInvitation(t.Context(), adminPrincipal, CreateInvitationInput{
		Code: "REVOKE-ME", MaxUses: 1,
	})
	requireNoError(t, err)
	_, err = app.RevokeInvitation(t.Context(), adminPrincipal, revoked.ID)
	requireNoError(t, err)
	_, err = app.Register(t.Context(), RegisterInput{
		Name: "Revoked", Username: "revoked", Password: "revoked-password-123", InviteCode: "REVOKE-ME",
	})
	requireErrorCode(t, err, "INVITE_CODE_INVALID")

	invitations, err := app.ListInvitations(t.Context(), adminPrincipal)
	requireNoError(t, err)
	statusByID := make(map[string]string, len(invitations))
	for _, invitation := range invitations {
		statusByID[invitation.ID] = invitation.Status
	}
	if statusByID[expired.ID] != "expired" || statusByID[revoked.ID] != "revoked" {
		t.Fatalf("invitation statuses = %+v", statusByID)
	}
}

func TestAdminCanUpdateMemberIdentityPasswordAndAccess(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	adminPrincipal, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireNoError(t, err)
	member := registerTestUser(t, app, "Member", "member", "member-password-123", "")
	_, err = app.ApproveUser(t.Context(), adminPrincipal, member.User.ID)
	requireNoError(t, err)
	memberSession, err := app.Login(t.Context(), LoginInput{Username: "member", Password: "member-password-123"})
	requireNoError(t, err)
	memberPrincipal, err := app.AuthenticateUserSession(t.Context(), memberSession.SessionToken)
	requireNoError(t, err)

	name, username, password := "Renamed Member", "renamed.member", "new-member-password-456"
	updated, err := app.UpdateUser(t.Context(), adminPrincipal, member.User.ID, UpdateUserInput{
		Name: &name, Username: &username, Password: &password,
	})
	requireNoError(t, err)
	if updated.Name != name || updated.Username != username || updated.Status != "active" {
		t.Fatalf("updated member = %+v", updated)
	}
	_, err = app.AuthenticateUserSession(t.Context(), memberSession.SessionToken)
	requireErrorIs(t, err, apperrors.ErrUnauthorized)
	_, err = app.Login(t.Context(), LoginInput{Username: "member", Password: "member-password-123"})
	requireErrorCode(t, err, "INVALID_CREDENTIALS")
	newSession, err := app.Login(t.Context(), LoginInput{Username: username, Password: password})
	requireNoError(t, err)

	_, err = app.UpdateUser(t.Context(), memberPrincipal, admin.User.ID, UpdateUserInput{Name: &name})
	requireErrorIs(t, err, apperrors.ErrForbidden)

	adminPassword := "admin-password-456"
	adminUpdateName := "Renamed Admin"
	updatedAdmin, err := app.UpdateUser(t.Context(), adminPrincipal, admin.User.ID, UpdateUserInput{
		Name: &adminUpdateName, Password: &adminPassword,
	})
	requireNoError(t, err)
	if updatedAdmin.Name != adminUpdateName {
		t.Fatalf("updated admin = %+v", updatedAdmin)
	}
	_, err = app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireNoError(t, err)
	_, err = app.Login(t.Context(), LoginInput{Username: "admin", Password: adminPassword})
	requireNoError(t, err)

	disabled := "disabled"
	updated, err = app.UpdateUser(t.Context(), adminPrincipal, member.User.ID, UpdateUserInput{Status: &disabled})
	requireNoError(t, err)
	if updated.Status != "disabled" {
		t.Fatalf("disabled member = %+v", updated)
	}
	_, err = app.AuthenticateUserSession(t.Context(), newSession.SessionToken)
	requireErrorIs(t, err, apperrors.ErrUnauthorized)
	_, err = app.Login(t.Context(), LoginInput{Username: username, Password: password})
	requireErrorCode(t, err, "ACCOUNT_NOT_ACTIVE")

	role := model.RoleUser
	_, err = app.UpdateUser(t.Context(), adminPrincipal, admin.User.ID, UpdateUserInput{Role: &role})
	requireErrorCode(t, err, "USER_SELF_PROTECTED")
}

func TestMemberAvatarAcceptsPresetsAndInlineImages(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	adminPrincipal, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireNoError(t, err)

	for _, preset := range []string{"preset:rocket", "preset:cat", "preset:mountain"} {
		updated, err := app.UpdateUser(t.Context(), adminPrincipal, admin.User.ID, UpdateUserInput{Avatar: &preset})
		requireNoError(t, err)
		if updated.Avatar != preset {
			t.Fatalf("avatar = %q, want %q", updated.Avatar, preset)
		}
	}

	image := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	updated, err := app.UpdateUser(t.Context(), adminPrincipal, admin.User.ID, UpdateUserInput{Avatar: &image})
	requireNoError(t, err)
	if updated.Avatar != image {
		t.Fatalf("avatar = %q, want the uploaded image", updated.Avatar)
	}
	current, err := app.CurrentUser(t.Context(), adminPrincipal)
	requireNoError(t, err)
	if current.Avatar != image {
		t.Fatalf("reloaded avatar = %q, want the uploaded image", current.Avatar)
	}

	unknownPreset := "preset:unknown"
	_, err = app.UpdateUser(t.Context(), adminPrincipal, admin.User.ID, UpdateUserInput{Avatar: &unknownPreset})
	requireErrorCode(t, err, "VALIDATION_ERROR")
	script := "data:image/svg+xml;base64,PHN2Zz48L3N2Zz4="
	_, err = app.UpdateUser(t.Context(), adminPrincipal, admin.User.ID, UpdateUserInput{Avatar: &script})
	requireErrorCode(t, err, "VALIDATION_ERROR")

	cleared := ""
	updated, err = app.UpdateUser(t.Context(), adminPrincipal, admin.User.ID, UpdateUserInput{Avatar: &cleared})
	requireNoError(t, err)
	if updated.Avatar != "" {
		t.Fatalf("cleared avatar = %q, want empty", updated.Avatar)
	}
}

func TestAdminCanEditInvitationLimitsAndExpiry(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	adminPrincipal, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireNoError(t, err)
	expires := testEpoch.Add(24 * time.Hour)
	invitation, err := app.CreateInvitation(t.Context(), adminPrincipal, CreateInvitationInput{
		Code: "EDIT-ME", Label: "Before", MaxUses: 2, ExpiresAt: &expires,
	})
	requireNoError(t, err)
	first := registerTestUser(t, app, "First", "first", "first-password-123", invitation.Code)
	registerTestUser(t, app, "Second", "second", "second-password-123", invitation.Code)
	firstPrincipal, err := app.AuthenticateUserSession(t.Context(), first.Session.SessionToken)
	requireNoError(t, err)

	tooLow := 1
	_, err = app.UpdateInvitation(t.Context(), adminPrincipal, invitation.ID, UpdateInvitationInput{MaxUses: &tooLow})
	requireErrorCode(t, err, "VALIDATION_ERROR")

	label := "After"
	unlimited := 0
	updated, err := app.UpdateInvitation(t.Context(), adminPrincipal, invitation.ID, UpdateInvitationInput{
		Label: &label, MaxUses: &unlimited, ClearExpiresAt: true,
	})
	requireNoError(t, err)
	if updated.Label != label || updated.MaxUses != 0 || updated.ExpiresAt != nil || updated.UsedCount != 2 || updated.Status != "active" {
		t.Fatalf("updated invitation = %+v", updated)
	}
	_, err = app.UpdateInvitation(t.Context(), firstPrincipal, invitation.ID, UpdateInvitationInput{Label: &label})
	requireErrorIs(t, err, apperrors.ErrForbidden)
	_, err = app.RevokeInvitation(t.Context(), adminPrincipal, invitation.ID)
	requireNoError(t, err)
	_, err = app.UpdateInvitation(t.Context(), adminPrincipal, invitation.ID, UpdateInvitationInput{Label: &label})
	requireErrorCode(t, err, "INVITATION_REVOKED")
}

func TestUserSessionExpiresServerSide(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	app.clock = func() time.Time { return testEpoch.Add(userSessionDuration + time.Second) }
	_, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireErrorIs(t, err, apperrors.ErrUnauthorized)
}

func TestActiveUserSessionRenewsBeforeExpiry(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")

	app.clock = func() time.Time { return testEpoch.Add(userSessionDuration - 6*time.Hour) }
	if _, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken); err != nil {
		t.Fatalf("authenticate before renewal: %v", err)
	}

	app.clock = func() time.Time { return testEpoch.Add(userSessionDuration + time.Hour) }
	if _, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken); err != nil {
		t.Fatalf("authenticate after sliding renewal: %v", err)
	}
}

func TestWorkspaceDataAndCredentialsAreIsolatedByUser(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	adminPrincipal, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireNoError(t, err)
	member := registerTestUser(t, app, "Member", "member", "member-password-123", "")
	_, err = app.ApproveUser(t.Context(), adminPrincipal, member.User.ID)
	requireNoError(t, err)
	memberSession, err := app.Login(t.Context(), LoginInput{Username: "member", Password: "member-password-123"})
	requireNoError(t, err)
	memberPrincipal, err := app.AuthenticateUserSession(t.Context(), memberSession.SessionToken)
	requireNoError(t, err)

	adminAccount := createTestAccount(t, app, adminPrincipal, "imap", "Admin mail", "admin-mail@example.test", "")
	memberAccount := createTestAccount(t, app, memberPrincipal, "imap", "Member mail", "member-mail@example.test", "")

	adminAccounts, err := app.ListAccounts(t.Context(), adminPrincipal)
	requireNoError(t, err)
	memberAccounts, err := app.ListAccounts(t.Context(), memberPrincipal)
	requireNoError(t, err)
	if len(adminAccounts) != 1 || adminAccounts[0].ID != adminAccount.ID ||
		len(memberAccounts) != 1 || memberAccounts[0].ID != memberAccount.ID {
		t.Fatalf("accounts leaked: admin=%+v member=%+v", adminAccounts, memberAccounts)
	}
	_, err = app.CreateDraft(t.Context(), adminPrincipal, CreateDraftInput{
		AccountID: memberAccount.ID, Subject: "Cross-user draft", Body: "must fail",
	})
	requireErrorCode(t, err, "NOT_FOUND")

	secret, err := app.CreateApiToken(t.Context(), adminPrincipal, CreateApiTokenInput{
		Name: "Admin automation", Scopes: []string{"mail.read"},
	})
	requireNoError(t, err)
	apiPrincipal, err := app.AuthenticateApiToken(t.Context(), secret.Value)
	requireNoError(t, err)
	apiAccounts, err := app.ListAccounts(t.Context(), apiPrincipal)
	requireNoError(t, err)
	if len(apiAccounts) != 1 || apiAccounts[0].ID != adminAccount.ID {
		t.Fatalf("API token account scope = %+v", apiAccounts)
	}
	_, err = app.ListUsers(t.Context(), memberPrincipal)
	requireErrorCode(t, err, "FORBIDDEN")
}
