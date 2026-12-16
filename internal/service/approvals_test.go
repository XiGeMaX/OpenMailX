package service

import (
	"testing"

	"github.com/openmailx/openmailx/internal/model"
)

func TestCompleteMcpSendRequiresApprovalBoundToPayload(t *testing.T) {
	app := newTestService(t, true)
	account := testAccount(t, app)
	principal := createGrant(t, app, model.TierComplete)
	input := SendInput{
		AccountID:      account.ID,
		To:             []model.Participant{{Name: "Maya", Address: "maya@example.test"}},
		Subject:        "Approved subject",
		Body:           "Approved body",
		IdempotencyKey: "approved-send",
	}
	_, err := app.Send(t.Context(), principal, input)
	requireErrorCode(t, err, "DESKTOP_APPROVAL_REQUIRED")

	approvals, err := app.ListApprovals(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(approvals) != 1 || approvals[0].Status != "pending" {
		t.Fatalf("unexpected approval queue: %+v", approvals)
	}
	_, err = app.DecideApproval(t.Context(), app.UserPrincipal(), approvals[0].ID, true)
	requireNoError(t, err)

	changed := input
	changed.Body = "Unreviewed replacement body"
	_, err = app.Send(t.Context(), principal, changed)
	requireErrorCode(t, err, "DESKTOP_APPROVAL_REQUIRED")

	sent, err := app.Send(t.Context(), principal, input)
	requireNoError(t, err)
	if sent.Status != "sent" {
		t.Fatalf("approved local send status = %q, want sent", sent.Status)
	}
	replayed, err := app.Send(t.Context(), principal, input)
	requireNoError(t, err)
	if replayed.ID != sent.ID {
		t.Fatalf("replayed send id = %q, want %q", replayed.ID, sent.ID)
	}
}
