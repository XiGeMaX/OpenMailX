package service

import (
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
)

func createFeatureAccount(t *testing.T, app *Service) model.Account {
	t.Helper()
	account, err := app.CreateAccount(t.Context(), app.UserPrincipal(), model.Account{
		Provider: "local",
		Name:     "Mail features",
		Email:    "features@example.test",
	})
	requireNoError(t, err)
	return account
}

func accountFolder(t *testing.T, app *Service, accountID, role string) localMailFolder {
	t.Helper()
	var folder localMailFolder
	err := app.store.DB().QueryRowContext(t.Context(), `SELECT id, name, role
		FROM folders WHERE account_id = ? AND role = ?`, accountID, role).Scan(
		&folder.ID, &folder.Name, &folder.Role,
	)
	requireNoError(t, err)
	return folder
}

func importFeatureMessage(
	t *testing.T,
	app *Service,
	accountID string,
	folder localMailFolder,
	uid uint32,
	messageID, sender, subject, body string,
) {
	t.Helper()
	parsed := mailclient.ParsedMessage{
		MessageID: messageID,
		Subject:   subject,
		From:      mailclient.Address{Name: "Sender", Address: sender},
		To:        []mailclient.Address{{Address: "features@example.test"}},
		Date:      testEpoch.Add(-time.Duration(uid) * time.Minute),
		Body:      body,
	}
	requireNoError(t, app.importRemoteMessage(
		t.Context(),
		accountID,
		folder,
		7,
		mailclient.RemoteMessage{UID: uid, InternalDate: parsed.Date},
		parsed,
		false,
	))
}

func TestSpamFilterClassifiesIncomingMailWithAllowListOverride(t *testing.T) {
	app := newTestService(t, false)
	account := createFeatureAccount(t, app)
	inbox := accountFolder(t, app, account.ID, "inbox")
	junk := accountFolder(t, app, account.ID, "junk")

	_, err := app.UpdateSpamFilter(t.Context(), app.UserPrincipal(), SpamFilterSettings{
		Enabled:         true,
		BlockedSenders:  []string{"@bulk.example", "known@bad.example"},
		BlockedKeywords: []string{"limited offer"},
		AllowedSenders:  []string{"ceo@bulk.example"},
	})
	requireNoError(t, err)

	importFeatureMessage(t, app, account.ID, inbox, 1, "spam-domain@example.test", "promo@bulk.example", "Quarterly update", "Nothing unusual")
	importFeatureMessage(t, app, account.ID, inbox, 2, "allowed@example.test", "ceo@bulk.example", "LIMITED OFFER", "This sender must bypass every rule")
	importFeatureMessage(t, app, account.ID, inbox, 3, "spam-keyword@example.test", "friend@example.test", "Limited offer for you", "Please review")
	importFeatureMessage(t, app, account.ID, inbox, 4, "normal@example.test", "friend@example.test", "Weekend plans", "Dinner on Saturday")

	junkThreads, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{AccountID: account.ID, Role: "junk", Limit: 100})
	requireNoError(t, err)
	inboxThreads, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{AccountID: account.ID, Role: "inbox", Limit: 100})
	requireNoError(t, err)
	if len(junkThreads.Items) != 2 || len(inboxThreads.Items) != 2 {
		t.Fatalf("filtered folder counts: junk=%d inbox=%d, want 2 and 2", len(junkThreads.Items), len(inboxThreads.Items))
	}
	detail, err := app.GetThread(t.Context(), app.UserPrincipal(), junkThreads.Items[0].ID)
	requireNoError(t, err)
	if detail.Messages[0].FolderID != junk.ID {
		t.Fatalf("filtered message folder = %q, want junk folder %q", detail.Messages[0].FolderID, junk.ID)
	}

	_, err = app.UpdateSpamFilter(t.Context(), app.UserPrincipal(), SpamFilterSettings{
		Enabled:        false,
		BlockedSenders: []string{"@bulk.example"},
	})
	requireNoError(t, err)
	importFeatureMessage(t, app, account.ID, inbox, 5, "disabled@example.test", "promo@bulk.example", "Filter disabled", "This message belongs in the inbox")
	inboxThreads, err = app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{AccountID: account.ID, Role: "inbox", Limit: 100})
	requireNoError(t, err)
	if len(inboxThreads.Items) != 3 {
		t.Fatalf("disabled filter left inbox with %d threads, want 3", len(inboxThreads.Items))
	}
}

func TestTrashRestoreDeleteAndSuppressReimport(t *testing.T) {
	app := newTestService(t, false)
	account := createFeatureAccount(t, app)
	inbox := accountFolder(t, app, account.ID, "inbox")
	trash := accountFolder(t, app, account.ID, "trash")
	importFeatureMessage(t, app, account.ID, inbox, 10, "trash-restore@example.test", "sender@example.test", "Keep me", "A recoverable message")
	page, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{AccountID: account.ID, Role: "inbox"})
	requireNoError(t, err)
	if len(page.Items) != 1 {
		t.Fatalf("inbox threads = %d, want 1", len(page.Items))
	}
	threadID := page.Items[0].ID
	localOnly := false
	_, err = app.UpdateThread(t.Context(), app.UserPrincipal(), threadID, UpdateThreadInput{
		FolderID: &trash.ID, SyncToServer: &localOnly,
	})
	requireNoError(t, err)
	restored, err := app.RestoreThread(t.Context(), app.UserPrincipal(), threadID)
	requireNoError(t, err)
	if restored.Thread.FolderID != inbox.ID {
		t.Fatalf("restored folder = %q, want original inbox %q", restored.Thread.FolderID, inbox.ID)
	}
	_, err = app.UpdateThread(t.Context(), app.UserPrincipal(), threadID, UpdateThreadInput{
		FolderID: &trash.ID, SyncToServer: &localOnly,
	})
	requireNoError(t, err)
	result, err := app.DeleteThread(t.Context(), app.UserPrincipal(), threadID)
	requireNoError(t, err)
	if result.Deleted != 1 || result.ServerPending != 0 {
		t.Fatalf("local permanent delete result = %+v", result)
	}
	_, err = app.GetThread(t.Context(), app.UserPrincipal(), threadID)
	requireErrorCode(t, err, "NOT_FOUND")

	importFeatureMessage(t, app, account.ID, inbox, 11, "trash-restore@example.test", "sender@example.test", "Keep me", "A recoverable message")
	page, err = app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{AccountID: account.ID, Limit: 100})
	requireNoError(t, err)
	if len(page.Items) != 0 {
		t.Fatalf("deleted message was reimported: %+v", page.Items)
	}
}

func TestEmptyTrashOnlyDeletesTrashedThreads(t *testing.T) {
	app := newTestService(t, false)
	account := createFeatureAccount(t, app)
	inbox := accountFolder(t, app, account.ID, "inbox")
	trash := accountFolder(t, app, account.ID, "trash")
	for uid := uint32(20); uid < 23; uid++ {
		importFeatureMessage(t, app, account.ID, inbox, uid,
			"empty-trash-"+string(rune('a'+uid-20))+"@example.test",
			"sender@example.test", "Trash test", "Body")
	}
	page, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{AccountID: account.ID, Role: "inbox"})
	requireNoError(t, err)
	if len(page.Items) != 3 {
		t.Fatalf("inbox threads = %d, want 3", len(page.Items))
	}
	localOnly := false
	for _, thread := range page.Items[:2] {
		_, err = app.UpdateThread(t.Context(), app.UserPrincipal(), thread.ID, UpdateThreadInput{
			FolderID: &trash.ID, SyncToServer: &localOnly,
		})
		requireNoError(t, err)
	}
	result, err := app.EmptyTrash(t.Context(), app.UserPrincipal(), account.ID)
	requireNoError(t, err)
	if result.Deleted != 2 || result.ServerPending != 0 {
		t.Fatalf("empty trash result = %+v", result)
	}
	remaining, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{AccountID: account.ID, Limit: 100})
	requireNoError(t, err)
	if len(remaining.Items) != 1 || remaining.Items[0].ID != page.Items[2].ID {
		t.Fatalf("remaining threads = %+v, want only the inbox thread", remaining.Items)
	}
	_, err = app.DeleteThread(t.Context(), app.UserPrincipal(), remaining.Items[0].ID)
	requireErrorCode(t, err, "CONFLICT")
}

func TestPermanentDeleteRemovesConnectedServerCopy(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()
	account, _, err := app.CreateIMAPAccount(t.Context(), user, fixture.input(testMailPassword, false))
	requireNoError(t, err)
	app.syncAccountByID(t.Context(), account.ID, true)
	page, err := app.ListThreads(t.Context(), user, ThreadListInput{AccountID: account.ID, Role: "inbox"})
	requireNoError(t, err)
	if len(page.Items) != 1 {
		t.Fatalf("synced inbox threads = %d, want 1", len(page.Items))
	}
	trash := accountFolder(t, app, account.ID, "trash")
	localOnly := false
	_, err = app.UpdateThread(t.Context(), user, page.Items[0].ID, UpdateThreadInput{
		FolderID: &trash.ID, SyncToServer: &localOnly,
	})
	requireNoError(t, err)
	result, err := app.DeleteThread(t.Context(), user, page.Items[0].ID)
	requireNoError(t, err)
	if result.Deleted != 1 || result.ServerPending != 1 {
		t.Fatalf("remote permanent delete result = %+v", result)
	}
	app.processMailDeletions(t.Context())
	inbound, err := fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"INBOX", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(inbound.Messages) != 0 {
		t.Fatalf("server inbox still contains permanently deleted messages: %+v", inbound.Messages)
	}
	app.syncAccountByID(t.Context(), account.ID, true)
	page, err = app.ListThreads(t.Context(), user, ThreadListInput{AccountID: account.ID, Limit: 100})
	requireNoError(t, err)
	if len(page.Items) != 0 {
		t.Fatalf("server sync recreated permanently deleted thread: %+v", page.Items)
	}
}

func TestSpamFilterRejectsInvalidSenderRule(t *testing.T) {
	app := newTestService(t, false)
	_, err := app.UpdateSpamFilter(t.Context(), app.UserPrincipal(), SpamFilterSettings{
		Enabled:        true,
		BlockedSenders: []string{"not an address"},
	})
	appErr, ok := apperrors.As(err)
	if !ok || appErr.Code != "VALIDATION_ERROR" {
		t.Fatalf("invalid sender rule returned %v, want validation error", err)
	}
}
