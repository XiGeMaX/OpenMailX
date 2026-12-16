package service

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/model"
)

func TestCompleteMcpSendRequiresApprovalBoundToPayload(t *testing.T) {
	app := newTestService(t, true)
	account := testAccount(t, app)
	principal := createGrant(t, app, model.TierComplete)
	scheduled := testEpoch.Add(time.Hour)
	attachmentData := base64.StdEncoding.EncodeToString([]byte("approved attachment"))
	input := SendInput{
		AccountID:      account.ID,
		To:             []model.Participant{{Name: "Maya", Address: "maya@example.test"}},
		Cc:             []model.Participant{{Name: "Copy Desk", Address: "copy@example.test"}},
		Bcc:            []model.Participant{{Name: "Audit Vault", Address: "secret@example.test"}},
		Subject:        "Approved subject",
		Body:           "Approved body",
		SendAt:         &scheduled,
		Attachments:    []SendAttachmentInput{{Filename: "plan.txt", MimeType: "text/plain", Data: attachmentData}},
		IdempotencyKey: "approved-send",
	}
	_, err := app.Send(t.Context(), principal, input)
	requireErrorCode(t, err, "DESKTOP_APPROVAL_REQUIRED")

	approvals, err := app.ListApprovals(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(approvals) != 1 || approvals[0].Status != "pending" {
		t.Fatalf("unexpected approval queue: %+v", approvals)
	}
	for _, expected := range []string{
		"Maya <maya@example.test>",
		"CC: Copy Desk <copy@example.test>",
		"BCC: Audit Vault <secret@example.test>",
		"Scheduled for 2026-12-16T09:00:00Z",
		"Attachments (1): plan.txt",
		`Body preview: "Approved body"`,
	} {
		if !strings.Contains(approvals[0].Description, expected) {
			t.Fatalf("approval description %q does not contain %q", approvals[0].Description, expected)
		}
	}
	var payloadJSON string
	if err := app.store.DB().QueryRowContext(t.Context(), "SELECT payload_json FROM approvals WHERE id = ?", approvals[0].ID).Scan(&payloadJSON); err != nil {
		t.Fatalf("load approval payload: %v", err)
	}
	if strings.Contains(payloadJSON, attachmentData) || strings.Contains(payloadJSON, `"data"`) {
		t.Fatalf("approval payload retained attachment bytes: %s", payloadJSON)
	}
	var payload struct {
		Cc          []model.Participant      `json:"cc"`
		Bcc         []model.Participant      `json:"bcc"`
		ThreadID    string                   `json:"threadId"`
		SendAt      *time.Time               `json:"sendAt"`
		Attachments []sendApprovalAttachment `json:"attachments"`
	}
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		t.Fatalf("decode approval payload: %v", err)
	}
	if len(payload.Cc) != 1 || len(payload.Bcc) != 1 || payload.SendAt == nil || !payload.SendAt.Equal(scheduled) {
		t.Fatalf("approval payload is missing delivery metadata: %+v", payload)
	}
	if len(payload.Attachments) != 1 || payload.Attachments[0].Filename != "plan.txt" ||
		payload.Attachments[0].MimeType != "text/plain" || payload.Attachments[0].Size != int64(len("approved attachment")) ||
		payload.Attachments[0].SHA256 == "" {
		t.Fatalf("unexpected approval attachment metadata: %+v", payload.Attachments)
	}
	_, err = app.DecideApproval(t.Context(), app.UserPrincipal(), approvals[0].ID, true)
	requireNoError(t, err)

	changed := input
	changed.Body = "Unreviewed replacement body"
	_, err = app.Send(t.Context(), principal, changed)
	requireErrorCode(t, err, "DESKTOP_APPROVAL_REQUIRED")

	replacedContent := input
	replacedContent.Attachments = []SendAttachmentInput{{
		Filename: "plan.txt", MimeType: "text/plain",
		Data: base64.StdEncoding.EncodeToString([]byte("replacement attachment")),
	}}
	_, err = app.Send(t.Context(), principal, replacedContent)
	requireErrorCode(t, err, "DESKTOP_APPROVAL_REQUIRED")

	renamedAttachment := input
	renamedAttachment.Attachments = []SendAttachmentInput{{
		Filename: "other.txt", MimeType: "text/plain", Data: attachmentData,
	}}
	_, err = app.Send(t.Context(), principal, renamedAttachment)
	requireErrorCode(t, err, "DESKTOP_APPROVAL_REQUIRED")

	approvals, err = app.ListApprovals(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	pending := 0
	for _, approval := range approvals {
		if approval.Status == "pending" {
			pending++
		}
	}
	if pending != 3 {
		t.Fatalf("pending approvals after payload changes = %d, want original replacement attempts to require 3 distinct approvals", pending)
	}

	sent, err := app.Send(t.Context(), principal, input)
	requireNoError(t, err)
	if sent.Status != "queued" {
		t.Fatalf("approved scheduled send status = %q, want queued", sent.Status)
	}
	replayed, err := app.Send(t.Context(), principal, input)
	requireNoError(t, err)
	if replayed.ID != sent.ID {
		t.Fatalf("replayed send id = %q, want %q", replayed.ID, sent.ID)
	}
}

func TestMcpSendRejectsInvalidScheduleBeforeApproval(t *testing.T) {
	app := newTestService(t, true)
	account := testAccount(t, app)
	principal := createGrant(t, app, model.TierComplete)
	sendAt := testEpoch.Add(10 * time.Second)
	_, err := app.Send(t.Context(), principal, SendInput{
		AccountID:      account.ID,
		To:             []model.Participant{{Address: "maya@example.test"}},
		Subject:        "Too soon",
		Body:           "This schedule is invalid.",
		SendAt:         &sendAt,
		IdempotencyKey: "invalid-schedule",
	})
	requireErrorCode(t, err, "INVALID_SEND_TIME")
	approvals, err := app.ListApprovals(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(approvals) != 0 {
		t.Fatalf("invalid schedule created approvals: %+v", approvals)
	}
}
