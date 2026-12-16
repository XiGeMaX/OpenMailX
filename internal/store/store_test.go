package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncryptedDatabaseAndBackup(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "openmailx.db")
	key := bytes.Repeat([]byte{0x31}, 32)
	database, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	const secret = "TOP_SECRET_MAIL_VALUE"
	if _, err := database.DB().ExecContext(ctx, `INSERT INTO accounts(id, provider, name, email, status, accent, capabilities, created_at, updated_at)
		VALUES ('acct_encrypted', 'local', 'Encrypted account', ?, 'connected', '#2563d9', '[]', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, secret+"@example.test"); err != nil {
		t.Fatalf("insert encrypted row: %v", err)
	}

	backup, err := database.CreateBackup(ctx)
	if err != nil {
		t.Fatalf("create encrypted backup: %v", err)
	}
	if err := database.VerifyBackup(ctx, backup.Filename); err != nil {
		t.Fatalf("verify encrypted backup: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read encrypted database bytes: %v", err)
	}
	if bytes.Contains(raw, []byte(secret)) {
		t.Fatal("plaintext account value was found in the database file")
	}

	wrongKey := bytes.Repeat([]byte{0x32}, 32)
	if wrong, err := Open(ctx, path, wrongKey); err == nil {
		_ = wrong.Close()
		t.Fatal("database opened with the wrong encryption key")
	}

	reopened, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("reopen encrypted store with the original key: %v", err)
	}
	defer reopened.Close()
	var email string
	if err := reopened.DB().QueryRowContext(ctx, "SELECT email FROM accounts WHERE id = 'acct_encrypted'").Scan(&email); err != nil {
		t.Fatalf("read decrypted account: %v", err)
	}
	if email != secret+"@example.test" {
		t.Fatalf("decrypted email = %q", email)
	}
}

func TestOpenMigratesLegacyGlobalIdempotencyKey(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "openmailx.db")
	key := bytes.Repeat([]byte{0x42}, 32)
	database, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	statements := []string{
		`INSERT INTO accounts(id, provider, name, email, status, accent, capabilities, created_at, updated_at)
			VALUES ('acct_legacy', 'local', 'Legacy', 'legacy@example.test', 'connected', '#2563d9', '[]', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`DROP TABLE outbox`,
		`CREATE TABLE outbox (
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, thread_id TEXT NOT NULL DEFAULT '',
			to_json TEXT NOT NULL, cc_json TEXT NOT NULL DEFAULT '[]', bcc_json TEXT NOT NULL DEFAULT '[]',
			subject TEXT NOT NULL, body TEXT NOT NULL, status TEXT NOT NULL,
			idempotency_key TEXT NOT NULL UNIQUE, request_hash TEXT NOT NULL,
			send_at TEXT NOT NULL, created_at TEXT NOT NULL, error TEXT NOT NULL DEFAULT ''
		)`,
		`INSERT INTO outbox(id, account_id, to_json, subject, body, status, idempotency_key, request_hash, send_at, created_at)
			VALUES ('send_legacy', 'acct_legacy', '[]', 'Legacy send', 'Body', 'sent', 'legacy-key', 'hash',
			'2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
	}
	for _, statement := range statements {
		if _, err := database.DB().ExecContext(ctx, statement); err != nil {
			_ = database.Close()
			t.Fatalf("prepare legacy schema: %v", err)
		}
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close legacy store: %v", err)
	}

	migrated, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("migrate legacy store: %v", err)
	}
	defer migrated.Close()
	var id, scope, keyValue string
	if err := migrated.DB().QueryRowContext(ctx, "SELECT id, caller_scope, idempotency_key FROM outbox WHERE id = 'send_legacy'").Scan(&id, &scope, &keyValue); err != nil {
		t.Fatalf("read migrated outbox row: %v", err)
	}
	if id != "send_legacy" || scope != "legacy" || keyValue != "legacy-key" {
		t.Fatalf("migrated row = (%q, %q, %q)", id, scope, keyValue)
	}
	var version int
	if err := migrated.DB().QueryRowContext(ctx, "SELECT version FROM schema_version LIMIT 1").Scan(&version); err != nil {
		t.Fatalf("read schema version: %v", err)
	}
	if version != 3 {
		t.Fatalf("schema version = %d, want 3", version)
	}

	columnRows, err := migrated.DB().QueryContext(ctx, "PRAGMA index_list(outbox)")
	if err != nil {
		t.Fatalf("inspect outbox indexes: %v", err)
	}
	defer columnRows.Close()
	foundScopedUnique := false
	for columnRows.Next() {
		var sequence, unique, partial int
		var name, origin string
		if err := columnRows.Scan(&sequence, &name, &unique, &origin, &partial); err != nil {
			t.Fatalf("scan outbox index: %v", err)
		}
		if !strings.HasPrefix(name, "sqlite_autoindex_outbox") || unique == 0 {
			continue
		}
		infoRows, err := migrated.DB().QueryContext(ctx, `PRAGMA index_info("`+strings.ReplaceAll(name, `"`, `""`)+`")`)
		if err != nil {
			t.Fatalf("inspect outbox unique index: %v", err)
		}
		var columns []string
		for infoRows.Next() {
			var seq, cid int
			var column string
			if err := infoRows.Scan(&seq, &cid, &column); err != nil {
				_ = infoRows.Close()
				t.Fatalf("scan outbox index column: %v", err)
			}
			columns = append(columns, column)
		}
		if err := infoRows.Close(); err != nil {
			t.Fatalf("close outbox index query: %v", err)
		}
		if len(columns) == 2 && columns[0] == "caller_scope" && columns[1] == "idempotency_key" {
			foundScopedUnique = true
		}
	}
	if !foundScopedUnique {
		t.Fatal("migrated outbox does not have a unique caller_scope/idempotency_key index")
	}
}

func TestSealedSecretsRequireProfileKeyAndNonce(t *testing.T) {
	ctx := t.Context()
	key := bytes.Repeat([]byte{0x64}, 32)
	database, err := Open(ctx, filepath.Join(t.TempDir(), "openmailx.db"), key)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer database.Close()
	plaintext := []byte(`{"imapPassword":"app-password","smtpPassword":"app-password"}`)
	first, err := database.SealSecret(plaintext)
	if err != nil {
		t.Fatalf("seal secret: %v", err)
	}
	second, err := database.SealSecret(plaintext)
	if err != nil {
		t.Fatalf("seal secret again: %v", err)
	}
	if bytes.Equal(first, second) {
		t.Fatal("sealing the same secret reused a nonce")
	}
	if bytes.Contains(first, []byte("app-password")) {
		t.Fatal("sealed credential contains plaintext")
	}
	opened, err := database.OpenSecret(first)
	if err != nil {
		t.Fatalf("open sealed secret: %v", err)
	}
	if !bytes.Equal(opened, plaintext) {
		t.Fatalf("opened secret = %q", opened)
	}
	tampered := append([]byte(nil), first...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := database.OpenSecret(tampered); err == nil {
		t.Fatal("tampered credential envelope was accepted")
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	other, err := Open(ctx, filepath.Join(t.TempDir(), "other.db"), bytes.Repeat([]byte{0x65}, 32))
	if err != nil {
		t.Fatalf("open other profile: %v", err)
	}
	defer other.Close()
	if _, err := other.OpenSecret(first); err == nil {
		t.Fatal("credential envelope opened with another profile key")
	}
}
