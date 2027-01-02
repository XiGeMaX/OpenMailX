package store

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openArchiveTestStore(t *testing.T) *Store {
	t.Helper()
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x6b}, 32))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	return database
}

func insertArchiveAccount(t *testing.T, database *Store, accountID, folderID, threadID, messageID, subject, receivedAt string, attachment []byte) {
	t.Helper()
	ctx := context.Background()
	if _, err := database.DB().ExecContext(ctx, `INSERT INTO accounts(id, provider, name, email, status, accent, capabilities, created_at, updated_at)
		VALUES (?, 'imap', ?, ?, 'connected', '#2563d9', '[]', ?, ?)`,
		accountID, accountID, accountID+"@example.test", receivedAt, receivedAt); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, `INSERT INTO folders(id, account_id, name, role, unread_count, total_count)
		VALUES (?, ?, 'Inbox', 'inbox', 1, 1)`, folderID, accountID); err != nil {
		t.Fatalf("insert folder: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, `INSERT INTO threads(id, account_id, folder_id, subject, participants, preview, content_at, updated_at)
		VALUES (?, ?, ?, ?, '[]', '', ?, ?)`, threadID, accountID, folderID, subject, receivedAt, receivedAt); err != nil {
		t.Fatalf("insert thread: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, `INSERT INTO messages(id, thread_id, account_id, folder_id, from_json, to_json, subject, body, received_at, content_at)
		VALUES (?, ?, ?, ?, '{}', '[]', ?, ?, ?, ?)`,
		messageID, threadID, accountID, folderID, subject, subject, receivedAt, receivedAt); err != nil {
		t.Fatalf("insert message: %v", err)
	}
	if len(attachment) > 0 {
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO mail_attachments(id, message_id, account_id, filename, mime_type, size, sha256, content, created_at)
			VALUES (?, ?, ?, 'note.txt', 'text/plain', ?, 'digest', ?, ?)`,
			"att_"+messageID, messageID, accountID, len(attachment), attachment, receivedAt); err != nil {
			t.Fatalf("insert attachment: %v", err)
		}
	}
}

func TestArchiveBackupFiltersAccountsDatesAndAttachments(t *testing.T) {
	database := openArchiveTestStore(t)
	insertArchiveAccount(t, database, "acct_a", "folder_a", "thread_a", "message_a", "January A", "2026-01-10T10:00:00Z", []byte("attachment-a"))
	insertArchiveAccount(t, database, "acct_b", "folder_b", "thread_b", "message_b", "January B", "2026-01-11T10:00:00Z", []byte("attachment-b"))
	ctx := context.Background()
	if _, err := database.DB().ExecContext(ctx, `INSERT INTO messages(id, thread_id, account_id, folder_id, from_json, to_json, subject, body, received_at, content_at)
		VALUES ('message_a_outside', 'thread_a', 'acct_a', 'folder_a', '{}', '[]', 'February A', 'outside', '2026-02-02T10:00:00Z', '2026-02-02T10:00:00Z')`); err != nil {
		t.Fatalf("insert out-of-range message: %v", err)
	}

	backup, err := database.CreateBackupArchive(ctx, ArchiveCreateOptions{
		Scope: ArchiveScope{
			From:               "2026-01-01",
			To:                 "2026-01-31",
			AccountIDs:         []string{"acct_a"},
			IncludeAttachments: false,
		},
		Incremental: true,
		Passphrase:  "correct horse battery staple",
	})
	if err != nil {
		t.Fatalf("create filtered archive: %v", err)
	}
	if backup.Full || backup.Scope.AllAccounts || backup.Scope.IncludeAttachments {
		t.Fatalf("filtered backup metadata = %+v", backup)
	}
	if backup.Contents.Accounts != 1 || backup.Contents.Messages != 1 || backup.Contents.Attachments != 0 {
		t.Fatalf("filtered contents = %+v", backup.Contents)
	}
	if err := database.VerifyBackupArchive(ctx, backup.Filename); err != nil {
		t.Fatalf("verify filtered archive: %v", err)
	}
	var portable bytes.Buffer
	if err := database.ExportBackupArchive(ctx, backup.Filename, "correct horse battery staple", &portable); err != nil {
		t.Fatalf("export filtered archive: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, "UPDATE messages SET subject = 'Changed' WHERE id = 'message_a'"); err != nil {
		t.Fatalf("change selected message: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, "UPDATE messages SET subject = 'Keep February' WHERE id = 'message_a_outside'"); err != nil {
		t.Fatalf("change out-of-range message: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, "UPDATE messages SET subject = 'Keep B' WHERE id = 'message_b'"); err != nil {
		t.Fatalf("change unselected message: %v", err)
	}
	if _, err := database.RestoreUploadedBackup(ctx, bytes.NewReader(portable.Bytes()), "correct horse battery staple"); err != nil {
		t.Fatalf("restore filtered portable archive: %v", err)
	}
	subjects := map[string]string{}
	rows, err := database.DB().QueryContext(ctx, "SELECT id, subject FROM messages")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id, subject string
		if err := rows.Scan(&id, &subject); err != nil {
			t.Fatal(err)
		}
		subjects[id] = subject
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if subjects["message_a"] != "January A" ||
		subjects["message_a_outside"] != "Keep February" ||
		subjects["message_b"] != "Keep B" {
		t.Fatalf("subjects after scoped restore = %+v", subjects)
	}
	var attachmentCount int
	if err := database.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM mail_attachments WHERE message_id = 'message_a'").Scan(&attachmentCount); err != nil {
		t.Fatal(err)
	}
	if attachmentCount != 0 {
		t.Fatalf("attachment count after attachment-free restore = %d", attachmentCount)
	}
}

func TestArchiveIncrementalReusesContentAddressedChunks(t *testing.T) {
	database := openArchiveTestStore(t)
	insertArchiveAccount(t, database, "acct_inc", "folder_inc", "thread_inc", "message_inc", "Incremental", "2026-01-10T10:00:00Z", bytes.Repeat([]byte("x"), 4096))
	ctx := context.Background()
	options := ArchiveCreateOptions{
		Scope:       ArchiveScope{AccountIDs: []string{"acct_inc"}, IncludeAttachments: true},
		Incremental: true,
	}
	first, err := database.CreateBackupArchive(ctx, options)
	if err != nil {
		t.Fatalf("create first incremental archive: %v", err)
	}
	second, err := database.CreateBackupArchive(ctx, options)
	if err != nil {
		t.Fatalf("create second incremental archive: %v", err)
	}
	if first.SavedBytes != 0 || second.SavedBytes == 0 {
		t.Fatalf("incremental saved bytes first=%d second=%d", first.SavedBytes, second.SavedBytes)
	}
	if err := database.VerifyBackupArchive(ctx, second.Filename); err != nil {
		t.Fatalf("verify second incremental archive: %v", err)
	}
}

func TestPortableArchiveEncryptionAndUploadRestore(t *testing.T) {
	database := openArchiveTestStore(t)
	insertArchiveAccount(t, database, "acct_restore", "folder_restore", "thread_restore", "message_restore", "Original", "2026-01-10T10:00:00Z", []byte("secret attachment"))
	ctx := context.Background()
	const passphrase = "portable-backup-key"
	backup, err := database.CreateBackupArchive(ctx, ArchiveCreateOptions{
		Scope: ArchiveScope{
			AccountIDs:         []string{"acct_restore"},
			IncludeAttachments: true,
		},
		Incremental: true,
		Passphrase:  passphrase,
	})
	if err != nil {
		t.Fatalf("create protected archive: %v", err)
	}
	var portable bytes.Buffer
	if err := database.ExportBackupArchive(ctx, backup.Filename, passphrase, &portable); err != nil {
		t.Fatalf("export portable archive: %v", err)
	}
	if bytes.Contains(portable.Bytes(), []byte("Original")) {
		t.Fatal("protected portable backup contains plaintext mail")
	}
	if _, err := database.RestoreUploadedBackup(ctx, bytes.NewReader(portable.Bytes()), "wrong passphrase"); err == nil {
		t.Fatal("wrong passphrase restored uploaded backup")
	}
	if _, err := database.DB().ExecContext(ctx, "UPDATE messages SET subject = 'Changed' WHERE id = 'message_restore'"); err != nil {
		t.Fatalf("change message: %v", err)
	}
	if _, err := database.RestoreUploadedBackup(ctx, bytes.NewReader(portable.Bytes()), passphrase); err != nil {
		t.Fatalf("restore uploaded backup: %v", err)
	}
	var subject string
	if err := database.DB().QueryRowContext(ctx, "SELECT subject FROM messages WHERE id = 'message_restore'").Scan(&subject); err != nil {
		t.Fatalf("read restored message: %v", err)
	}
	if subject != "Original" {
		t.Fatalf("restored subject = %q, want Original", subject)
	}
}

func TestArchiveBackupRejectsInvalidScope(t *testing.T) {
	database := openArchiveTestStore(t)
	ctx := context.Background()
	for _, options := range []ArchiveCreateOptions{
		{Scope: ArchiveScope{From: "yesterday"}},
		{Scope: ArchiveScope{From: "2026-02-01", To: "2026-01-01"}},
		{Scope: ArchiveScope{AccountIDs: []string{"missing"}, IncludeAttachments: true}},
		{Scope: ArchiveScope{IncludeAttachments: true}, Passphrase: "short"},
	} {
		if _, err := database.CreateBackupArchive(ctx, options); err == nil {
			t.Fatalf("CreateBackupArchive(%+v) succeeded, want error", options)
		}
	}
}

func TestBackupDateBoundUsesInclusiveCalendarDates(t *testing.T) {
	from, err := backupDateBound("2026-01-01", false)
	if err != nil {
		t.Fatal(err)
	}
	to, err := backupDateBound("2026-01-31", true)
	if err != nil {
		t.Fatal(err)
	}
	if !from.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) ||
		!to.Equal(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date bounds = %s .. %s", from, to)
	}
}
