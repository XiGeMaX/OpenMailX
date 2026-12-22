package service

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/store"
)

var testEpoch = time.Date(2026, time.December, 16, 8, 0, 0, 0, time.UTC)

func newTestService(t *testing.T, seed bool) *Service {
	t.Helper()
	key := bytes.Repeat([]byte{0x5a}, 32)
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), key)
	if err != nil {
		t.Fatalf("open encrypted test store: %v", err)
	}
	app := New(database)
	app.clock = func() time.Time { return testEpoch }
	if seed {
		if err := app.SeedDemo(t.Context()); err != nil {
			_ = database.Close()
			t.Fatalf("seed test workspace: %v", err)
		}
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close test service: %v", err)
		}
	})
	return app
}

func createGrant(t *testing.T, app *Service, tier string) model.Principal {
	t.Helper()
	input := CreateMcpGrantInput{Name: tier, Client: "test-client", Tier: tier}
	if tier == model.TierComplete {
		input.WarningAck = true
		input.BackupChoice = "skipped"
	}
	secret, err := app.CreateMcpGrant(t.Context(), app.UserPrincipal(), input)
	if err != nil {
		t.Fatalf("create %s grant: %v", tier, err)
	}
	principal, err := app.AuthenticateMcp(t.Context(), secret.Token)
	if err != nil {
		t.Fatalf("authenticate %s grant: %v", tier, err)
	}
	return principal
}

func requireErrorCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", code)
	}
	appErr, ok := apperrors.As(err)
	if !ok || appErr.Code != code {
		t.Fatalf("expected %s error, got %v", code, err)
	}
}

func testAccount(t *testing.T, app *Service) model.Account {
	t.Helper()
	accounts, err := app.ListAccounts(t.Context(), app.UserPrincipal())
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	for _, account := range accounts {
		if account.Name == "Aster Studio" {
			return account
		}
	}
	t.Fatal("seeded Aster Studio account not found")
	return model.Account{}
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func requireErrorIs(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("expected error %v, got %v", target, err)
	}
}

func contextWithoutCancel() context.Context {
	return context.Background()
}

func TestDemoAttachmentsAreDownloadablePDFs(t *testing.T) {
	app := newTestService(t, true)
	detail, err := app.GetThread(t.Context(), app.UserPrincipal(), "thr_demo_1")
	requireNoError(t, err)
	if len(detail.Messages) != 1 || len(detail.Messages[0].Attachments) != 1 {
		t.Fatalf("demo thread attachments = %+v", detail.Messages)
	}
	metadata := detail.Messages[0].Attachments[0]
	attachment, err := app.DownloadAttachment(t.Context(), app.UserPrincipal(), metadata.ID)
	requireNoError(t, err)
	if attachment.Filename != metadata.Filename || int64(len(attachment.Content)) != metadata.Size {
		t.Fatalf("downloaded attachment = %q (%d bytes), metadata = %+v", attachment.Filename, len(attachment.Content), metadata)
	}
	if !bytes.HasPrefix(attachment.Content, []byte("%PDF-1.4")) || !bytes.Contains(attachment.Content, []byte("%%EOF")) {
		t.Fatalf("demo attachment is not a complete PDF: %q", attachment.Content)
	}
}

func TestSeedDemoRepairsAdminWorkspaceAfterContentIsDeleted(t *testing.T) {
	app := newTestService(t, false)
	requireNoError(t, app.SeedDemo(t.Context()))
	registration, err := app.Register(t.Context(), RegisterInput{
		Name: "Demo Admin", Username: "demo.admin", Password: "secret1",
	})
	requireNoError(t, err)
	if registration.Session == nil {
		t.Fatal("first administrator registration did not create a session")
	}
	principal, err := app.AuthenticateUserSession(t.Context(), registration.Session.SessionToken)
	requireNoError(t, err)
	demoAccounts, err := app.ListAccounts(t.Context(), principal)
	requireNoError(t, err)
	if len(demoAccounts) != 2 {
		t.Fatalf("initial demo accounts = %d, want 2", len(demoAccounts))
	}
	for _, account := range demoAccounts {
		if _, err := app.store.DB().ExecContext(t.Context(), "DELETE FROM threads WHERE account_id = ?", account.ID); err != nil {
			t.Fatalf("delete demo mail for %s: %v", account.Name, err)
		}
	}

	legacyWork, err := app.CreateAccount(t.Context(), app.UserPrincipal(), model.Account{
		Provider: "local", Name: "Aster Studio", Email: "hello@aster.studio",
	})
	requireNoError(t, err)
	legacyFolders, err := app.ListFolders(t.Context(), app.UserPrincipal(), legacyWork.ID)
	requireNoError(t, err)
	if _, err := app.store.DB().ExecContext(t.Context(), `INSERT INTO threads(
		id, account_id, folder_id, subject, participants, preview, is_read, is_flagged,
		has_attachments, message_count, unread_count, content_at, updated_at
	) VALUES ('thr_demo_1', ?, ?, 'Legacy duplicate', '[]', '', 0, 0, 0, 1, 0, ?, ?)`,
		legacyWork.ID, legacyFolders[0].ID, formatTime(testEpoch), formatTime(testEpoch)); err != nil {
		t.Fatalf("create legacy duplicate demo thread: %v", err)
	}

	if _, err := app.store.DB().ExecContext(t.Context(), "DELETE FROM events"); err != nil {
		t.Fatalf("delete demo events: %v", err)
	}
	if _, err := app.store.DB().ExecContext(t.Context(), "DELETE FROM contacts"); err != nil {
		t.Fatalf("delete demo contacts: %v", err)
	}
	if _, err := app.store.DB().ExecContext(t.Context(), "DELETE FROM tasks"); err != nil {
		t.Fatalf("delete demo tasks: %v", err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		requireNoError(t, app.SeedDemo(t.Context()))
		accounts, listErr := app.ListAccounts(t.Context(), principal)
		requireNoError(t, listErr)
		if len(accounts) != 2 {
			t.Fatalf("demo accounts after repair %d = %d, want 2", attempt+1, len(accounts))
		}
		threads, listErr := app.ListThreads(t.Context(), principal, ThreadListInput{Limit: 100})
		requireNoError(t, listErr)
		if got := len(threads.Items); got != 11 {
			t.Fatalf("demo threads after repair %d = %d, want 11", attempt+1, got)
		}
		events, listErr := app.ListEvents(t.Context(), principal, "")
		requireNoError(t, listErr)
		if got := len(events); got != 5 {
			t.Fatalf("demo events after repair %d = %d, want 5", attempt+1, got)
		}
		contacts, listErr := app.ListContacts(t.Context(), principal)
		requireNoError(t, listErr)
		if got := len(contacts); got != 5 {
			t.Fatalf("demo contacts after repair %d = %d, want 5", attempt+1, got)
		}
		tasks, listErr := app.ListTasks(t.Context(), principal)
		requireNoError(t, listErr)
		if got := len(tasks); got != 5 {
			t.Fatalf("demo tasks after repair %d = %d, want 5", attempt+1, got)
		}
	}
}

func TestBackgroundWorkerStopsCleanlyOnClose(t *testing.T) {
	app := newTestService(t, false)
	app.StartBackground()
	app.StartBackground()

	done := make(chan error, 1)
	go func() { done <- app.Close() }()
	select {
	case err := <-done:
		requireNoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("service close did not stop the background worker")
	}

	app.StartBackground()
}

func TestServiceCloseHonorsContext(t *testing.T) {
	app := newTestService(t, false)
	app.StartBackground()
	app.workerWait.Add(1)
	release := make(chan struct{})
	go func() {
		defer app.workerWait.Done()
		<-release
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	err := app.CloseContext(ctx)
	pollerCanceled := errors.Is(app.oauthPollerContext.Err(), context.Canceled)
	close(release)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("CloseContext() error = %v, want context deadline exceeded", err)
	}
	if !pollerCanceled {
		t.Fatal("CloseContext() did not signal the OAuth pollers before waiting for background workers")
	}
	requireNoError(t, app.CloseContext(t.Context()))
}

func TestInterruptedSMTPSendingRequiresManualConfirmation(t *testing.T) {
	app := newTestService(t, false)
	account, err := app.CreateAccount(t.Context(), app.UserPrincipal(), model.Account{
		Provider: "local",
		Name:     "Recovery",
		Email:    "recovery@example.test",
	})
	requireNoError(t, err)
	now := formatTime(testEpoch)
	const outboxID = "send_interrupted"
	_, err = app.store.DB().ExecContext(t.Context(), `INSERT INTO outbox(
		id, account_id, thread_id, to_json, cc_json, bcc_json, subject, body, status,
		caller_scope, idempotency_key, request_hash, send_at, created_at, error, attempts, updated_at
	) VALUES (?, ?, '', ?, '[]', '[]', 'Interrupted', 'Check Sent first', 'sending',
		'user:local-user', 'interrupted-send', 'hash', ?, ?, '', 1, ?)`,
		outboxID, account.ID, `[{"name":"","address":"recipient@example.test"}]`, now, now, now)
	requireNoError(t, err)

	app.recoverInterruptedMailWork(t.Context())
	item, _, err := app.loadOutboxItem(t.Context(), outboxID)
	requireNoError(t, err)
	if item.Status != "unknown" || item.Attempts != 1 {
		t.Fatalf("recovered outbox = %+v, want unknown without losing attempts", item)
	}
	_, err = app.RetryOutbox(t.Context(), app.UserPrincipal(), outboxID)
	requireErrorCode(t, err, "DELIVERY_STATE_UNKNOWN")
	item, _, err = app.loadOutboxItem(t.Context(), outboxID)
	requireNoError(t, err)
	if item.Status != "unknown" {
		t.Fatalf("unknown delivery was automatically re-queued: %+v", item)
	}
}
