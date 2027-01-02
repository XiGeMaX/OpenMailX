package service

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/store"
)

var testEpoch = time.Date(2026, time.December, 16, 8, 0, 0, 0, time.UTC)

// testStores remembers the encrypted store behind each test service so shared
// fixtures can insert accounts without going through a mail server.
var testStores sync.Map // map[*Service]*store.Store

func testStore(t *testing.T, app *Service) *store.Store {
	t.Helper()
	value, ok := testStores.Load(app)
	if !ok {
		t.Fatal("test service has no recorded store")
	}
	database, ok := value.(*store.Store)
	if !ok {
		t.Fatal("test service store has an unexpected type")
	}
	return database
}

func newTestService(t *testing.T, seed bool) *Service {
	t.Helper()
	key := bytes.Repeat([]byte{0x5a}, 32)
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), key)
	if err != nil {
		t.Fatalf("open encrypted test store: %v", err)
	}
	app := New(database)
	testStores.Store(app, database)
	app.clock = func() time.Time { return testEpoch }
	app.calendarHTTP = http.DefaultClient
	app.notificationHTTP = http.DefaultClient
	app.aiHTTP = http.DefaultClient
	if seed {
		seedTestWorkspace(t, app)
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
	close(release)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("CloseContext() error = %v, want context deadline exceeded", err)
	}
	requireNoError(t, app.CloseContext(t.Context()))
}

func TestInterruptedSMTPSendingRequiresManualConfirmation(t *testing.T) {
	app := newTestService(t, false)
	account := createTestAccount(t, app, app.UserPrincipal(), "imap", "Recovery", "recovery@example.test", "")
	now := formatTime(testEpoch)
	const outboxID = "send_interrupted"
	_, err := app.store.DB().ExecContext(t.Context(), `INSERT INTO outbox(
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
