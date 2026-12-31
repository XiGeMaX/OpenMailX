package service

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/model"
)

func TestDraftRichTextAttachmentsUpdateAndSend(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()
	account, _, err := app.CreateIMAPAccount(t.Context(), user, fixture.input(testMailPassword, false))
	requireNoError(t, err)
	to := []model.Participant{{Name: "Maya", Address: "maya@example.test"}}
	firstContent := []byte("first draft attachment")
	firstData := base64.StdEncoding.EncodeToString(firstContent)

	draft, err := app.CreateDraft(t.Context(), user, CreateDraftInput{
		AccountID: account.ID, To: to, Subject: "Rich draft", Body: "Fallback text",
		BodyHTML: `<p onclick="steal()">Hello <strong>Maya</strong></p>` +
			`<p><a href="javascript:alert(2)">bad</a> <a href="https://example.test/docs">docs</a></p>` +
			`<script>alert(1)</script>`,
		Attachments: []SendAttachmentInput{{Filename: "first.txt", MimeType: "text/plain", Data: firstData}},
	})
	requireNoError(t, err)
	if !draft.IsDraft || draft.Body != "Fallback text" {
		t.Fatalf("created draft = %+v", draft)
	}
	for _, forbidden := range []string{"script", "alert(", "onclick", "javascript:"} {
		if strings.Contains(draft.BodyHTML, forbidden) {
			t.Fatalf("draft HTML kept %q: %s", forbidden, draft.BodyHTML)
		}
	}
	for _, required := range []string{`<strong>Maya</strong>`, `href="https://example.test/docs"`, `rel="noopener noreferrer"`} {
		if !strings.Contains(draft.BodyHTML, required) {
			t.Fatalf("draft HTML missing %q: %s", required, draft.BodyHTML)
		}
	}
	if len(draft.Attachments) != 1 || draft.Attachments[0].Filename != "first.txt" {
		t.Fatalf("draft attachments = %+v", draft.Attachments)
	}
	firstAttachment, err := app.DownloadAttachment(t.Context(), user, draft.Attachments[0].ID)
	requireNoError(t, err)
	if string(firstAttachment.Content) != string(firstContent) {
		t.Fatalf("downloaded draft attachment = %q", firstAttachment.Content)
	}

	secondContent := []byte("second draft attachment")
	secondData := base64.StdEncoding.EncodeToString(secondContent)
	updated, err := app.CreateDraft(t.Context(), user, CreateDraftInput{
		AccountID: account.ID, DraftID: draft.ID, To: to, Subject: "Rich draft v2",
		BodyHTML:    `<p>Updated <em>body</em></p>`,
		Attachments: []SendAttachmentInput{{Filename: "second.txt", MimeType: "text/plain", Data: secondData}},
	})
	requireNoError(t, err)
	if updated.ID != draft.ID || updated.ThreadID != draft.ThreadID {
		t.Fatalf("draft update was not in place: %+v vs %+v", updated, draft)
	}
	if updated.Subject != "Rich draft v2" || updated.BodyHTML != `<p>Updated <em>body</em></p>` || updated.Body != "Updated body" {
		t.Fatalf("updated draft content = %+v", updated)
	}
	if len(updated.Attachments) != 1 || updated.Attachments[0].Filename != "second.txt" {
		t.Fatalf("updated draft attachments = %+v", updated.Attachments)
	}
	_, err = app.DownloadAttachment(t.Context(), user, draft.Attachments[0].ID)
	requireErrorCode(t, err, "NOT_FOUND")
	secondAttachment, err := app.DownloadAttachment(t.Context(), user, updated.Attachments[0].ID)
	requireNoError(t, err)
	if string(secondAttachment.Content) != string(secondContent) {
		t.Fatalf("downloaded replaced attachment = %q", secondAttachment.Content)
	}
	drafts, err := app.ListThreads(t.Context(), user, ThreadListInput{Role: "drafts", Limit: 100})
	requireNoError(t, err)
	if len(drafts.Items) != 1 || drafts.Items[0].ID != draft.ThreadID || drafts.Items[0].Subject != "Rich draft v2" {
		t.Fatalf("drafts after update = %+v", drafts.Items)
	}

	sendInput := SendInput{
		AccountID: account.ID, DraftID: draft.ID, To: to, Subject: "Rich draft v2",
		BodyHTML:       `<p>Final <u>answer</u></p><script>bad()</script>`,
		IdempotencyKey: "send-rich-draft",
		Attachments:    []SendAttachmentInput{{Filename: "second.txt", MimeType: "text/plain", Data: secondData}},
	}
	item, err := app.Send(t.Context(), user, sendInput)
	requireNoError(t, err)
	if item.Status != "queued" || item.BodyHTML != `<p>Final <u>answer</u></p>` || item.Body != "Final answer" {
		t.Fatalf("queued outbox item = %+v", item)
	}
	_, err = app.GetThread(t.Context(), user, draft.ThreadID)
	requireErrorCode(t, err, "NOT_FOUND")
	drafts, err = app.ListThreads(t.Context(), user, ThreadListInput{Role: "drafts", Limit: 100})
	requireNoError(t, err)
	if len(drafts.Items) != 0 {
		t.Fatalf("draft survived send: %+v", drafts.Items)
	}

	app.processOutbox(t.Context())
	item, _, err = app.loadOutboxItem(t.Context(), item.ID)
	requireNoError(t, err)
	if item.Status != "sent" || item.BodyHTML != `<p>Final <u>answer</u></p>` || item.Body != "Final answer" {
		t.Fatalf("sent outbox item = %+v", item)
	}

	sent, err := app.ListThreads(t.Context(), user, ThreadListInput{Role: "sent", Limit: 100})
	requireNoError(t, err)
	var sentThreadID string
	for _, thread := range sent.Items {
		if thread.Subject == "Rich draft v2" {
			sentThreadID = thread.ID
			break
		}
	}
	if sentThreadID == "" {
		t.Fatalf("sent rich message missing from sent folder: %+v", sent.Items)
	}
	detail, err := app.GetThread(t.Context(), user, sentThreadID)
	requireNoError(t, err)
	if len(detail.Messages) != 1 || detail.Messages[0].BodyHTML != `<p>Final <u>answer</u></p>` || len(detail.Messages[0].Attachments) != 1 {
		t.Fatalf("stored sent message = %+v", detail.Messages)
	}
	sentAttachment, err := app.DownloadAttachment(t.Context(), user, detail.Messages[0].Attachments[0].ID)
	requireNoError(t, err)
	if string(sentAttachment.Content) != string(secondContent) {
		t.Fatalf("downloaded sent attachment = %q", sentAttachment.Content)
	}

	replay, err := app.Send(t.Context(), user, sendInput)
	requireNoError(t, err)
	if replay.ID != item.ID || replay.BodyHTML != item.BodyHTML {
		t.Fatalf("idempotent replay lost rich content: %+v", replay)
	}
}

func TestScheduledOutboxCanBeCanceledBeforeDelivery(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()
	account, _, err := app.CreateIMAPAccount(t.Context(), user, fixture.input(testMailPassword, false))
	requireNoError(t, err)
	to := []model.Participant{{Address: "maya@example.test"}}
	sendAt := testEpoch.Add(time.Hour)

	scheduled, err := app.Send(t.Context(), user, SendInput{
		AccountID: account.ID, To: to, Subject: "Later", Body: "Scheduled body",
		SendAt: &sendAt, IdempotencyKey: "scheduled-cancel",
	})
	requireNoError(t, err)
	if scheduled.Status != "queued" || !scheduled.SendAt.Equal(sendAt) {
		t.Fatalf("scheduled outbox item = %+v", scheduled)
	}
	outbox, err := app.ListOutbox(t.Context(), user)
	requireNoError(t, err)
	found := false
	for _, entry := range outbox {
		if entry.ID == scheduled.ID && entry.SendAt.Equal(sendAt) {
			found = true
		}
	}
	if !found {
		t.Fatalf("scheduled item missing from outbox: %+v", outbox)
	}

	canceled, err := app.CancelOutbox(t.Context(), user, scheduled.ID)
	requireNoError(t, err)
	if canceled.Status != "canceled" {
		t.Fatalf("canceled status = %q", canceled.Status)
	}
	_, err = app.CancelOutbox(t.Context(), user, scheduled.ID)
	requireErrorCode(t, err, "OUTBOX_NOT_CANCELABLE")

	delivered, err := app.Send(t.Context(), user, SendInput{
		AccountID: account.ID, To: to, Subject: "Now", Body: "Immediate body", IdempotencyKey: "immediate-send",
	})
	requireNoError(t, err)
	if delivered.Status != "queued" {
		t.Fatalf("immediate outbox status = %q", delivered.Status)
	}
	app.processOutbox(t.Context())
	delivered, _, err = app.loadOutboxItem(t.Context(), delivered.ID)
	requireNoError(t, err)
	if delivered.Status != "sent" {
		t.Fatalf("immediate send status = %q, error = %q", delivered.Status, delivered.Error)
	}
	_, err = app.CancelOutbox(t.Context(), user, delivered.ID)
	requireErrorCode(t, err, "OUTBOX_NOT_CANCELABLE")

	app.processOutbox(t.Context())
	reloaded, _, err := app.loadOutboxItem(t.Context(), scheduled.ID)
	requireNoError(t, err)
	if reloaded.Status != "canceled" {
		t.Fatalf("canceled item was processed: %+v", reloaded)
	}
}
