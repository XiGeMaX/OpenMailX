package service

import (
	"fmt"
	"strings"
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

func TestUpdateAccountAccent(t *testing.T) {
	app := newTestService(t, false)
	account := createFeatureAccount(t, app)
	updated, err := app.UpdateAccount(
		t.Context(),
		app.UserPrincipal(),
		account.ID,
		UpdateAccountInput{Accent: "#12ABEF"},
	)
	requireNoError(t, err)
	if updated.Accent != "#12abef" || updated.Name != account.Name || updated.Email != account.Email {
		t.Fatalf("updated account = %+v, want only a normalized accent", updated)
	}

	_, err = app.UpdateAccount(
		t.Context(),
		app.UserPrincipal(),
		account.ID,
		UpdateAccountInput{Accent: "blue"},
	)
	requireErrorCode(t, err, "VALIDATION_ERROR")
}

func TestDeleteLocalWorkspaceRemovesWorkspaceData(t *testing.T) {
	app := newTestService(t, false)
	account := createFeatureAccount(t, app)
	requireNoError(t, app.DeleteLocalWorkspace(t.Context(), app.UserPrincipal(), account.ID))

	accounts, err := app.ListAccounts(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(accounts) != 0 {
		t.Fatalf("accounts after workspace deletion = %+v, want none", accounts)
	}
	for _, table := range []string{"folders", "calendars", "address_books", "task_lists"} {
		var count int
		requireNoError(t, app.store.DB().QueryRowContext(
			t.Context(),
			"SELECT COUNT(*) FROM "+table+" WHERE account_id = ?",
			account.ID,
		).Scan(&count))
		if count != 0 {
			t.Fatalf("%s rows after workspace deletion = %d, want 0", table, count)
		}
	}
}

func TestDeleteLocalWorkspaceRejectsRemoteAccount(t *testing.T) {
	app := newTestService(t, false)
	account, err := app.CreateAccount(t.Context(), app.UserPrincipal(), model.Account{
		Provider: "imap",
		Name:     "Remote mailbox",
		Email:    "remote@example.test",
	})
	requireNoError(t, err)
	err = app.DeleteLocalWorkspace(t.Context(), app.UserPrincipal(), account.ID)
	requireErrorCode(t, err, "ACCOUNT_NOT_DELETABLE")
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

func TestLargeRemoteImportBatchAndThreadPagination(t *testing.T) {
	app := newTestService(t, false)
	account := createFeatureAccount(t, app)
	inbox := accountFolder(t, app, account.ID, "inbox")
	const total = 150
	prepared := make([]preparedRemoteMessage, 0, total)
	for index := 1; index <= total; index++ {
		date := testEpoch.Add(-time.Duration((index-1)/10) * time.Minute)
		parsed := mailclient.ParsedMessage{
			MessageID: fmt.Sprintf("bulk-%d@example.test", index),
			Subject:   fmt.Sprintf("Bulk message %d", index),
			From:      mailclient.Address{Name: "Bulk sender", Address: "bulk@example.test"},
			To:        []mailclient.Address{{Address: "features@example.test"}},
			Date:      date,
			Body:      "Batch import body",
		}
		prepared = append(prepared, preparedRemoteMessage{
			remote: mailclient.RemoteMessage{UID: uint32(index), InternalDate: date},
			parsed: parsed, destinationFolderID: inbox.ID,
		})
	}
	for start := 0; start < len(prepared); start += messageImportBatchSize {
		end := min(start+messageImportBatchSize, len(prepared))
		tx, err := app.store.DB().BeginTx(t.Context(), nil)
		requireNoError(t, err)
		_, err = app.importRemoteMessageBatchTx(t.Context(), tx, account.ID, inbox, 7, prepared[start:end])
		if err == nil {
			err = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
		requireNoError(t, err)
	}

	seen := make(map[string]bool)
	cursor := ""
	for {
		page, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{
			AccountID: account.ID, Role: "inbox", Limit: 80, Cursor: cursor,
		})
		requireNoError(t, err)
		for _, thread := range page.Items {
			if seen[thread.ID] {
				t.Fatalf("thread %q appeared more than once across cursor pages", thread.ID)
			}
			seen[thread.ID] = true
		}
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
	}
	if len(seen) != total {
		t.Fatalf("paged thread count = %d, want %d", len(seen), total)
	}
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

func TestMarkAllThreadsReadRespectsScopeFiltersAndAllPages(t *testing.T) {
	app := newTestService(t, false)
	account := createFeatureAccount(t, app)
	otherAccount := createFeatureAccount(t, app)
	inbox := accountFolder(t, app, account.ID, "inbox")
	junk := accountFolder(t, app, account.ID, "junk")
	otherInbox := accountFolder(t, app, otherAccount.ID, "inbox")

	for index := 0; index < 55; index++ {
		uid := uint32(100 + index)
		subject := fmt.Sprintf("Update %02d", index)
		if index < 4 {
			subject = fmt.Sprintf("Invoice %02d", index)
		}
		importFeatureMessage(
			t,
			app,
			account.ID,
			inbox,
			uid,
			fmt.Sprintf("bulk-%02d@example.test", index),
			fmt.Sprintf("sender-%02d@example.test", index%3),
			subject,
			"Bulk read-state test",
		)
	}
	for index := 0; index < 2; index++ {
		importFeatureMessage(t, app, account.ID, junk, uint32(200+index),
			fmt.Sprintf("junk-%d@example.test", index), "junk@example.test", "Junk mail", "Junk body")
		importFeatureMessage(t, app, otherAccount.ID, otherInbox, uint32(300+index),
			fmt.Sprintf("other-%d@example.test", index), "other@example.test", "Other account mail", "Other body")
	}

	result, err := app.MarkAllThreadsRead(t.Context(), app.UserPrincipal(), MarkAllThreadsReadInput{
		AccountID: account.ID,
		Role:      "inbox",
		Query:     "invoice",
	})
	requireNoError(t, err)
	if result.Updated != 4 {
		t.Fatalf("query-scoped mark-all-read updated %d threads, want 4", result.Updated)
	}
	inboxPage, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{
		AccountID: account.ID,
		Role:      "inbox",
		Limit:     100,
	})
	requireNoError(t, err)
	if len(inboxPage.Items) != 55 {
		t.Fatalf("inbox threads = %d, want 55", len(inboxPage.Items))
	}
	for _, thread := range inboxPage.Items {
		if strings.HasPrefix(thread.Subject, "Invoice ") && !thread.IsRead {
			t.Fatalf("invoice thread remained unread: %+v", thread)
		}
		if strings.HasPrefix(thread.Subject, "Update ") && thread.IsRead {
			t.Fatalf("non-matching thread was marked read: %+v", thread)
		}
	}

	result, err = app.MarkAllThreadsRead(t.Context(), app.UserPrincipal(), MarkAllThreadsReadInput{
		AccountID: account.ID,
		Role:      "inbox",
		View:      "unread",
	})
	requireNoError(t, err)
	if result.Updated != 51 {
		t.Fatalf("unread-view mark-all-read updated %d threads, want 51 beyond the first page", result.Updated)
	}
	unreadPage, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{
		AccountID: account.ID,
		Role:      "inbox",
		View:      "unread",
		Limit:     100,
	})
	requireNoError(t, err)
	if len(unreadPage.Items) != 0 {
		t.Fatalf("inbox still has %d unread threads", len(unreadPage.Items))
	}

	otherUser := model.Principal{
		Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleAdmin, Now: app.clock,
	}
	result, err = app.MarkAllThreadsRead(t.Context(), otherUser, MarkAllThreadsReadInput{
		AccountID: account.ID,
		Role:      "inbox",
	})
	requireNoError(t, err)
	if result.Updated != 0 {
		t.Fatalf("another user updated %d threads in the original user's account", result.Updated)
	}

	result, err = app.MarkAllThreadsRead(t.Context(), app.UserPrincipal(), MarkAllThreadsReadInput{
		FolderID: junk.ID,
	})
	requireNoError(t, err)
	if result.Updated != 2 {
		t.Fatalf("folder-scoped mark-all-read updated %d threads, want 2", result.Updated)
	}
	junkPage, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{FolderID: junk.ID, Limit: 100})
	requireNoError(t, err)
	for _, thread := range junkPage.Items {
		if !thread.IsRead {
			t.Fatalf("junk thread remained unread: %+v", thread)
		}
	}
	otherPage, err := app.ListThreads(t.Context(), app.UserPrincipal(), ThreadListInput{
		AccountID: otherAccount.ID,
		Role:      "inbox",
		Limit:     100,
	})
	requireNoError(t, err)
	if len(otherPage.Items) != 2 {
		t.Fatalf("other inbox threads = %d, want 2", len(otherPage.Items))
	}
	for _, thread := range otherPage.Items {
		if thread.IsRead {
			t.Fatalf("mark-all-read crossed into another account: %+v", thread)
		}
	}
}

func TestMarkAllThreadsReadQueuesRemoteSeenWriteback(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()
	account, _, err := app.CreateIMAPAccount(t.Context(), user, fixture.input(testMailPassword, false))
	requireNoError(t, err)
	app.syncAccountByID(t.Context(), account.ID, true)

	result, err := app.MarkAllThreadsRead(t.Context(), user, MarkAllThreadsReadInput{
		AccountID: account.ID,
		Role:      "inbox",
	})
	requireNoError(t, err)
	if result.Updated != 1 {
		t.Fatalf("remote mark-all-read updated %d threads, want 1", result.Updated)
	}
	app.processMailOperations(t.Context())
	inbound, err := fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"INBOX", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(inbound.Messages) != 1 || !containsFlag(inbound.Messages[0].Flags, `\Seen`) {
		t.Fatalf("remote messages were not marked seen: %+v", inbound.Messages)
	}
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
