package service

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

func TestMcpContentBoundaryAcrossReadSurfaces(t *testing.T) {
	app := newTestService(t, true)
	account := testAccount(t, app)
	old := formatTime(testEpoch.Add(-31 * 24 * time.Hour))
	if _, err := app.store.DB().Exec(`UPDATE threads SET content_at = ? WHERE id = 'thr_demo_1'`, old); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.DB().Exec(`UPDATE messages SET content_at = ? WHERE thread_id = 'thr_demo_1'`, old); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.DB().Exec(`UPDATE events SET content_at = ? WHERE rowid = (SELECT MIN(rowid) FROM events)`, old); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.DB().Exec(`UPDATE contacts SET content_at = ? WHERE rowid = (SELECT MIN(rowid) FROM contacts)`, old); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.DB().Exec(`UPDATE tasks SET content_at = ? WHERE rowid = (SELECT MIN(rowid) FROM tasks)`, old); err != nil {
		t.Fatal(err)
	}

	for _, tier := range []string{model.TierBasic, model.TierAdvanced} {
		t.Run(tier, func(t *testing.T) {
			principal := createGrant(t, app, tier)
			page, err := app.ListThreads(t.Context(), principal, ThreadListInput{Limit: 100})
			requireNoError(t, err)
			for _, thread := range page.Items {
				if thread.ID == "thr_demo_1" {
					t.Fatal("old thread leaked into the conversation list")
				}
			}

			search, err := app.Search(t.Context(), principal, "ready for review", "", 100)
			requireNoError(t, err)
			if len(search.Items) != 0 {
				t.Fatalf("old message leaked into search: %+v", search.Items)
			}

			_, err = app.GetThread(t.Context(), principal, "thr_demo_1")
			requireErrorCode(t, err, "NOT_FOUND")

			folders, err := app.ListFolders(t.Context(), principal, account.ID)
			requireNoError(t, err)
			inboxTotal := 0
			for _, folder := range folders {
				if folder.Role == "inbox" {
					inboxTotal += folder.TotalCount
				}
			}
			if inboxTotal != 4 {
				t.Fatalf("inbox count = %d, want 4 recent messages", inboxTotal)
			}

			events, err := app.ListEvents(t.Context(), principal, "")
			requireNoError(t, err)
			if len(events) != 4 {
				t.Fatalf("got %d visible events, want 4", len(events))
			}
			contacts, err := app.ListContacts(t.Context(), principal)
			requireNoError(t, err)
			if len(contacts) != 4 {
				t.Fatalf("got %d visible contacts, want 4", len(contacts))
			}
			tasks, err := app.ListTasks(t.Context(), principal)
			requireNoError(t, err)
			if len(tasks) != 4 {
				t.Fatalf("got %d visible tasks, want 4", len(tasks))
			}
		})
	}

	t.Run("complete sees old records", func(t *testing.T) {
		principal := createGrant(t, app, model.TierComplete)
		_, err := app.GetThread(t.Context(), principal, "thr_demo_1")
		requireNoError(t, err)
		events, err := app.ListEvents(t.Context(), principal, "")
		requireNoError(t, err)
		if len(events) != 5 {
			t.Fatalf("got %d events for COMPLETE, want 5", len(events))
		}
	})
}

func TestSendIdempotencyIsScopedToCallerAndPayload(t *testing.T) {
	app := newTestService(t, true)
	account := testAccount(t, app)
	user := app.UserPrincipal()
	firstSecret, err := app.CreateApiToken(t.Context(), user, CreateApiTokenInput{
		Name: "first", Scopes: []string{"mail.send", "mail.read"},
	})
	requireNoError(t, err)
	secondSecret, err := app.CreateApiToken(t.Context(), user, CreateApiTokenInput{
		Name: "second", Scopes: []string{"mail.send", "mail.read"},
	})
	requireNoError(t, err)
	first, err := app.AuthenticateApiToken(t.Context(), firstSecret.Value)
	requireNoError(t, err)
	second, err := app.AuthenticateApiToken(t.Context(), secondSecret.Value)
	requireNoError(t, err)

	input := SendInput{
		AccountID: account.ID, To: []model.Participant{{Name: "Maya", Address: "maya@example.test"}},
		Subject: "Scoped intent", Body: "First caller", IdempotencyKey: "same-key",
	}
	firstItem, err := app.Send(t.Context(), first, input)
	requireNoError(t, err)
	replayed, err := app.Send(t.Context(), first, input)
	requireNoError(t, err)
	if replayed.ID != firstItem.ID {
		t.Fatalf("same caller and payload did not replay: got %q want %q", replayed.ID, firstItem.ID)
	}

	changed := input
	changed.Body = "Changed body"
	_, err = app.Send(t.Context(), first, changed)
	requireErrorCode(t, err, "IDEMPOTENCY_KEY_REUSED")

	secondInput := input
	secondInput.Subject = "Another caller"
	secondItem, err := app.Send(t.Context(), second, secondInput)
	requireNoError(t, err)
	if secondItem.ID == firstItem.ID || secondItem.Subject != "Another caller" {
		t.Fatalf("second caller received the first caller's result: %+v", secondItem)
	}

	var errsMu sync.Mutex
	var sendErrors []error
	var delivered []model.OutboxItem
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, sendErr := app.Send(contextWithoutCancel(), second, secondInput)
			errsMu.Lock()
			defer errsMu.Unlock()
			if sendErr != nil {
				sendErrors = append(sendErrors, sendErr)
				return
			}
			delivered = append(delivered, result)
		}()
	}
	wg.Wait()
	if len(sendErrors) != 0 {
		t.Fatalf("concurrent replay errors: %v", sendErrors)
	}
	for _, result := range delivered {
		if result.ID != secondItem.ID {
			t.Fatalf("concurrent replay returned another item: %q", result.ID)
		}
	}
}

func TestSendRejectsMissingIdempotencyKey(t *testing.T) {
	app := newTestService(t, true)
	account := testAccount(t, app)
	_, err := app.Send(t.Context(), app.UserPrincipal(), SendInput{
		AccountID: account.ID, To: []model.Participant{{Address: "person@example.test"}}, Subject: "No key", Body: "Body",
	})
	var appErr *apperrors.Error
	if !errors.As(err, &appErr) || appErr.Code != "VALIDATION_ERROR" {
		t.Fatalf("got %v, want validation error", err)
	}
}

func TestSendRejectsInvalidRecipientsBeforeClaiming(t *testing.T) {
	app := newTestService(t, true)
	account := testAccount(t, app)
	_, err := app.Send(t.Context(), app.UserPrincipal(), SendInput{
		AccountID:      account.ID,
		To:             []model.Participant{{Address: "not-an-email-address"}},
		Subject:        "Invalid recipient",
		Body:           "Body",
		IdempotencyKey: "invalid-recipient",
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")

	var count int
	if err := app.store.DB().QueryRowContext(t.Context(),
		"SELECT COUNT(*) FROM outbox WHERE idempotency_key = 'invalid-recipient'",
	).Scan(&count); err != nil {
		t.Fatalf("count rejected outbox intents: %v", err)
	}
	if count != 0 {
		t.Fatalf("invalid recipient created %d outbox intents", count)
	}
}

func TestSendNormalizesRecipientAddress(t *testing.T) {
	app := newTestService(t, true)
	account := testAccount(t, app)
	item, err := app.Send(t.Context(), app.UserPrincipal(), SendInput{
		AccountID:      account.ID,
		To:             []model.Participant{{Address: "Maya Example <maya@example.test>"}},
		Subject:        "Normalized recipient",
		Body:           "Body",
		IdempotencyKey: "normalized-recipient",
	})
	requireNoError(t, err)
	if len(item.To) != 1 || item.To[0].Name != "Maya Example" || item.To[0].Address != "maya@example.test" {
		t.Fatalf("normalized recipient = %+v", item.To)
	}
}
