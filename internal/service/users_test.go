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

func TestFirstRegistrationCreatesAdminAndClaimsLegacyWorkspace(t *testing.T) {
	app := newTestService(t, false)
	legacyAccount, err := app.CreateAccount(t.Context(), app.UserPrincipal(), model.Account{
		Provider: "local", Name: "Existing workspace", Email: "legacy@example.test",
	})
	requireNoError(t, err)

	result := registerTestUser(t, app, "Owner", "owner", "correct-horse-battery", "")
	if result.User.Role != model.RoleAdmin || result.User.Status != "active" || result.Session == nil {
		t.Fatalf("first registration = %+v, want active admin session", result)
	}
	principal, err := app.AuthenticateUserSession(t.Context(), result.Session.SessionToken)
	requireNoError(t, err)
	if !principal.IsAdmin() || principal.OwnerID != result.User.ID {
		t.Fatalf("session principal = %+v", principal)
	}
	accounts, err := app.ListAccounts(t.Context(), principal)
	requireNoError(t, err)
	if len(accounts) != 1 || accounts[0].ID != legacyAccount.ID {
		t.Fatalf("claimed accounts = %+v, want legacy account", accounts)
	}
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

func TestUserSessionExpiresServerSide(t *testing.T) {
	app := newTestService(t, false)
	admin := registerTestUser(t, app, "Admin", "admin", "admin-password-123", "")
	app.clock = func() time.Time { return testEpoch.Add(userSessionDuration + time.Second) }
	_, err := app.AuthenticateUserSession(t.Context(), admin.Session.SessionToken)
	requireErrorIs(t, err, apperrors.ErrUnauthorized)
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

	adminAccount, err := app.CreateAccount(t.Context(), adminPrincipal, model.Account{
		Provider: "local", Name: "Admin mail", Email: "admin-mail@example.test",
	})
	requireNoError(t, err)
	memberAccount, err := app.CreateAccount(t.Context(), memberPrincipal, model.Account{
		Provider: "local", Name: "Member mail", Email: "member-mail@example.test",
	})
	requireNoError(t, err)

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
