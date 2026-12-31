package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestDatabaseFileURI(t *testing.T) {
	tests := []struct {
		name string
		goos string
		path string
		want string
	}{
		{
			name: "unix absolute",
			goos: "linux",
			path: "/home/alice/Mail/openmailx.db",
			want: "file:///home/alice/Mail/openmailx.db",
		},
		{
			name: "windows drive",
			goos: "windows",
			path: `C:\Users\Alice Smith\AppData\Roaming\openmailx\openmailx.db`,
			want: "file:///C:/Users/Alice%20Smith/AppData/Roaming/openmailx/openmailx.db",
		},
		{
			name: "windows UNC",
			goos: "windows",
			path: `\\mail.example.test\profiles\openmailx.db`,
			want: "file:////mail.example.test/profiles/openmailx.db",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := databaseFileURI(test.path, test.goos)
			if got != test.want {
				t.Fatalf("databaseFileURI(%q, %q) = %q, want %q", test.path, test.goos, got, test.want)
			}
			parsed, err := url.Parse(got)
			if err != nil {
				t.Fatalf("parse database URI: %v", err)
			}
			if parsed.Scheme != "file" || parsed.Host != "" {
				t.Fatalf("database URI has unexpected authority: %q", got)
			}
		})
	}
}

func TestEncryptedDSNResolvesRelativePath(t *testing.T) {
	relativePath := filepath.Join("relative", "openmailx.db")
	dsn, err := encryptedDSN(relativePath, "abcd")
	if err != nil {
		t.Fatalf("encryptedDSN: %v", err)
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	absolutePath, err := filepath.Abs(relativePath)
	if err != nil {
		t.Fatalf("resolve absolute path: %v", err)
	}
	wantPath := filepath.ToSlash(absolutePath)
	if runtime.GOOS == "windows" && !strings.HasPrefix(wantPath, "/") {
		wantPath = "/" + wantPath
	}
	if parsed.Host != "" || parsed.Path != wantPath {
		t.Fatalf("relative DSN was not resolved to an absolute file URI: %q", dsn)
	}
	if parsed.Query().Get("_pragma_key") != "x'abcd'" {
		t.Fatalf("DSN query = %q", parsed.RawQuery)
	}
}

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
	listed, err := database.ListBackups()
	if err != nil {
		t.Fatalf("list encrypted backups: %v", err)
	}
	if len(listed) != 1 || listed[0].Verified {
		t.Fatalf("unverified backup list entry = %+v", listed)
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

func TestOpenCreatesSharedFnOSIdentityTable(t *testing.T) {
	ctx := t.Context()
	database, err := Open(
		ctx,
		filepath.Join(t.TempDir(), "openmailx.db"),
		bytes.Repeat([]byte{0x35}, 32),
	)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer database.Close()

	columns, err := tableColumns(ctx, database.DB(), "fnos_identities")
	if err != nil {
		t.Fatalf("inspect fnos_identities columns: %v", err)
	}
	for _, name := range []string{"fnos_user_id", "user_id", "session_id", "updated_at"} {
		if !columns[name] {
			t.Fatalf("fnos_identities is missing %s", name)
		}
	}
	var version int
	if err := database.DB().QueryRowContext(ctx, "SELECT version FROM schema_version LIMIT 1").Scan(&version); err != nil {
		t.Fatalf("read schema version: %v", err)
	}
	if version != currentSchemaVersion {
		t.Fatalf("schema version = %d, want %d", version, currentSchemaVersion)
	}
}

func TestOpenMigratesFnOSIdentityTableFromSchemaV10(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "openmailx.db")
	key := bytes.Repeat([]byte{0x37}, 32)
	database, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, "DROP TABLE fnos_identities"); err != nil {
		_ = database.Close()
		t.Fatalf("prepare schema v10 fixture: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, "UPDATE schema_version SET version = 10"); err != nil {
		_ = database.Close()
		t.Fatalf("mark schema as v10: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close v10 fixture: %v", err)
	}

	migrated, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("migrate schema v10: %v", err)
	}
	defer migrated.Close()
	var tableCount int
	if err := migrated.DB().QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'fnos_identities'",
	).Scan(&tableCount); err != nil {
		t.Fatalf("inspect migrated fnos_identities table: %v", err)
	}
	if tableCount != 1 {
		t.Fatalf("fnos_identities table count after migration = %d, want 1", tableCount)
	}
	var version int
	if err := migrated.DB().QueryRowContext(ctx, "SELECT version FROM schema_version LIMIT 1").Scan(&version); err != nil {
		t.Fatalf("read migrated schema version: %v", err)
	}
	if version != currentSchemaVersion {
		t.Fatalf("schema version = %d, want %d", version, currentSchemaVersion)
	}
}

func TestOpenRejectsNewerSchemaBeforeApplyingMigrations(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "openmailx.db")
	key := bytes.Repeat([]byte{0x36}, 32)
	database, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, "DROP TABLE fnos_identities"); err != nil {
		_ = database.Close()
		t.Fatalf("prepare newer schema fixture: %v", err)
	}
	newerVersion := currentSchemaVersion + 1
	if _, err := database.DB().ExecContext(
		ctx,
		"UPDATE schema_version SET version = ?",
		newerVersion,
	); err != nil {
		_ = database.Close()
		t.Fatalf("mark schema as newer: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close newer fixture: %v", err)
	}

	reopened, err := Open(ctx, path, key)
	if err == nil {
		_ = reopened.Close()
		t.Fatal("a database from a newer schema was opened")
	}
	if !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("Open() error = %v, want ErrSchemaTooNew", err)
	}

	dsn, err := encryptedDSN(path, hex.EncodeToString(key))
	if err != nil {
		t.Fatalf("build inspection DSN: %v", err)
	}
	raw, err := sql.Open(encryptedDriverName, dsn)
	if err != nil {
		t.Fatalf("open inspection connection: %v", err)
	}
	defer raw.Close()
	if err := raw.PingContext(ctx); err != nil {
		t.Fatalf("connect to newer fixture: %v", err)
	}
	var tableCount int
	if err := raw.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'fnos_identities'",
	).Scan(&tableCount); err != nil {
		t.Fatalf("inspect newer fixture: %v", err)
	}
	if tableCount != 0 {
		t.Fatal("schema migration modified a database from a newer version")
	}
	var version int
	if err := raw.QueryRowContext(ctx, "SELECT version FROM schema_version LIMIT 1").Scan(&version); err != nil {
		t.Fatalf("read newer schema version: %v", err)
	}
	if version != newerVersion {
		t.Fatalf("schema version = %d, want unchanged %d", version, newerVersion)
	}
}

func TestConcurrentBackupsUseDistinctValidFiles(t *testing.T) {
	ctx := t.Context()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x34}, 32))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer database.Close()

	const count = 6
	results := make(chan BackupFile, count)
	errorResults := make(chan error, count)
	var wait sync.WaitGroup
	wait.Add(count)
	for range count {
		go func() {
			defer wait.Done()
			backup, err := database.CreateBackup(ctx)
			if err != nil {
				errorResults <- err
				return
			}
			results <- backup
		}()
	}
	wait.Wait()
	close(results)
	close(errorResults)
	for err := range errorResults {
		t.Fatalf("create concurrent backup: %v", err)
	}

	names := make(map[string]bool)
	for backup := range results {
		if names[backup.Filename] {
			t.Fatalf("duplicate backup filename %q", backup.Filename)
		}
		names[backup.Filename] = true
		if err := database.VerifyBackup(ctx, backup.Filename); err != nil {
			t.Fatalf("verify backup %q: %v", backup.Filename, err)
		}
	}
	if len(names) != count {
		t.Fatalf("created %d backups, want %d", len(names), count)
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
	if version != currentSchemaVersion {
		t.Fatalf("schema version = %d, want %d", version, currentSchemaVersion)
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

func TestOpenMigratesSingleUserWorkspaceOwnershipAndPINProtection(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "openmailx.db")
	key := bytes.Repeat([]byte{0x52}, 32)
	database, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	statements := []string{
		`INSERT INTO accounts(id, provider, name, email, status, accent, capabilities, created_at, updated_at)
			VALUES ('acct_before_users', 'local', 'Legacy', 'legacy@example.test', 'connected', '#2563d9', '[]',
			'2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`INSERT INTO settings(owner_user_id, key, value) VALUES ('local-user', 'mail.page_size', '80')`,
		`CREATE TABLE accounts_legacy (
			id TEXT PRIMARY KEY, provider TEXT NOT NULL, name TEXT NOT NULL, email TEXT NOT NULL,
			status TEXT NOT NULL, accent TEXT NOT NULL DEFAULT '#2864dc',
			capabilities TEXT NOT NULL DEFAULT '[]', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
		)`,
		`INSERT INTO accounts_legacy(id, provider, name, email, status, accent, capabilities, created_at, updated_at)
			SELECT id, provider, name, email, status, accent, capabilities, created_at, updated_at FROM accounts`,
		`DROP TABLE accounts`,
		`ALTER TABLE accounts_legacy RENAME TO accounts`,
		`CREATE TABLE mcp_grants_legacy (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, client TEXT NOT NULL, tier TEXT NOT NULL,
			account_ids TEXT NOT NULL DEFAULT '[]', token_hash TEXT NOT NULL UNIQUE, token_prefix TEXT NOT NULL,
			status TEXT NOT NULL, warning_ack_at TEXT, backup_choice TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL, last_used_at TEXT
		)`,
		`DROP TABLE mcp_grants`,
		`ALTER TABLE mcp_grants_legacy RENAME TO mcp_grants`,
		`CREATE TABLE api_tokens_legacy (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, prefix TEXT NOT NULL, scopes TEXT NOT NULL DEFAULT '[]',
			account_ids TEXT NOT NULL DEFAULT '[]', token_hash TEXT NOT NULL UNIQUE, status TEXT NOT NULL,
			created_at TEXT NOT NULL, last_used_at TEXT
		)`,
		`DROP TABLE api_tokens`,
		`ALTER TABLE api_tokens_legacy RENAME TO api_tokens`,
		`CREATE TABLE audit_events_legacy (
			id TEXT PRIMARY KEY, actor TEXT NOT NULL, action TEXT NOT NULL, target_type TEXT NOT NULL,
			target_id TEXT NOT NULL, outcome TEXT NOT NULL, request_id TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`DROP TABLE audit_events`,
		`ALTER TABLE audit_events_legacy RENAME TO audit_events`,
		`CREATE TABLE approvals_legacy (
			id TEXT PRIMARY KEY, kind TEXT NOT NULL, request_key TEXT NOT NULL UNIQUE, title TEXT NOT NULL,
			description TEXT NOT NULL, requester TEXT NOT NULL, payload_json TEXT NOT NULL, status TEXT NOT NULL,
			requested_at TEXT NOT NULL, expires_at TEXT NOT NULL, decided_at TEXT
		)`,
		`DROP TABLE approvals`,
		`ALTER TABLE approvals_legacy RENAME TO approvals`,
		`CREATE TABLE settings_legacy (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`INSERT INTO settings_legacy(key, value) SELECT key, value FROM settings WHERE owner_user_id = 'local-user'`,
		`DROP TABLE settings`,
		`ALTER TABLE settings_legacy RENAME TO settings`,
		`DROP TABLE user_pin_settings`,
		`CREATE TABLE user_pin_settings (
			user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			pin_hash TEXT NOT NULL,
			timeout_seconds INTEGER NOT NULL DEFAULT 300 CHECK(timeout_seconds IN (60, 300, 900, 1800)),
			failed_attempts INTEGER NOT NULL DEFAULT 0,
			locked_until TEXT,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE user_sessions_legacy (
			id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			token_hash TEXT NOT NULL UNIQUE, created_at TEXT NOT NULL, expires_at TEXT NOT NULL,
			last_used_at TEXT, revoked_at TEXT
		)`,
		`DROP TABLE user_sessions`,
		`ALTER TABLE user_sessions_legacy RENAME TO user_sessions`,
		`UPDATE schema_version SET version = 4`,
	}
	for _, statement := range statements {
		if _, err := database.DB().ExecContext(ctx, statement); err != nil {
			_ = database.Close()
			t.Fatalf("prepare single-user schema: %v", err)
		}
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close single-user store: %v", err)
	}

	migrated, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("migrate single-user store: %v", err)
	}
	defer migrated.Close()
	var owner, settingOwner, value string
	if err := migrated.DB().QueryRowContext(ctx, "SELECT owner_user_id FROM accounts WHERE id = 'acct_before_users'").Scan(&owner); err != nil {
		t.Fatalf("read migrated account owner: %v", err)
	}
	if err := migrated.DB().QueryRowContext(ctx, "SELECT owner_user_id, value FROM settings WHERE key = 'mail.page_size'").Scan(&settingOwner, &value); err != nil {
		t.Fatalf("read migrated setting: %v", err)
	}
	if owner != "local-user" || settingOwner != "local-user" || value != "80" {
		t.Fatalf("migrated ownership = account %q, setting %q/%q", owner, settingOwner, value)
	}
	for _, table := range []string{"accounts", "mcp_grants", "api_tokens", "audit_events", "approvals", "settings"} {
		columns, err := tableColumns(ctx, migrated.DB(), table)
		if err != nil {
			t.Fatalf("inspect migrated %s columns: %v", table, err)
		}
		if !columns["owner_user_id"] {
			t.Fatalf("%s is missing owner_user_id after migration", table)
		}
	}
	sessionColumns, err := tableColumns(ctx, migrated.DB(), "user_sessions")
	if err != nil {
		t.Fatalf("inspect migrated user_sessions columns: %v", err)
	}
	if !sessionColumns["pin_last_activity_at"] {
		t.Fatal("user_sessions is missing pin_last_activity_at after migration")
	}
	var pinTableCount int
	if err := migrated.DB().QueryRowContext(ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'user_pin_settings'").Scan(&pinTableCount); err != nil {
		t.Fatalf("inspect PIN settings table: %v", err)
	}
	if pinTableCount != 1 {
		t.Fatal("user_pin_settings table was not created")
	}
	pinColumns, err := tableColumns(ctx, migrated.DB(), "user_pin_settings")
	if err != nil {
		t.Fatalf("inspect migrated user_pin_settings columns: %v", err)
	}
	if !pinColumns["auto_lock_enabled"] {
		t.Fatal("user_pin_settings is missing auto_lock_enabled after migration")
	}
	var version int
	if err := migrated.DB().QueryRowContext(ctx, "SELECT version FROM schema_version LIMIT 1").Scan(&version); err != nil {
		t.Fatalf("read migrated schema version: %v", err)
	}
	if version != currentSchemaVersion {
		t.Fatalf("schema version = %d, want %d", version, currentSchemaVersion)
	}
}

func TestOpenMigratesLegacyUserEmailsToUsernames(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "openmailx.db")
	key := bytes.Repeat([]byte{0x63}, 32)
	database, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, "ALTER TABLE users RENAME COLUMN username TO email"); err != nil {
		t.Fatalf("prepare legacy users schema: %v", err)
	}
	rows := []string{
		`INSERT INTO users(id, email, name, password_hash, role, status, created_at) VALUES
			('usr_1', 'Alice@example.test', 'Alice', 'hash', 'admin', 'active', '2026-01-01T00:00:00Z')`,
		`INSERT INTO users(id, email, name, password_hash, role, status, created_at) VALUES
			('usr_2', 'alice@other.test', 'Alice Two', 'hash', 'user', 'active', '2026-01-01T00:00:00Z')`,
		`INSERT INTO users(id, email, name, password_hash, role, status, created_at) VALUES
			('usr_3', 'a@example.test', 'Short', 'hash', 'user', 'active', '2026-01-01T00:00:00Z')`,
	}
	for _, statement := range rows {
		if _, err := database.DB().ExecContext(ctx, statement); err != nil {
			_ = database.Close()
			t.Fatalf("insert legacy user: %v", err)
		}
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close legacy store: %v", err)
	}

	migrated, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("migrate legacy usernames: %v", err)
	}
	defer migrated.Close()
	columns, err := tableColumns(ctx, migrated.DB(), "users")
	if err != nil {
		t.Fatalf("inspect users columns: %v", err)
	}
	if !columns["username"] || columns["email"] {
		t.Fatalf("migrated users columns = %#v", columns)
	}
	result, err := migrated.DB().QueryContext(ctx, "SELECT username FROM users ORDER BY id")
	if err != nil {
		t.Fatalf("read migrated usernames: %v", err)
	}
	defer result.Close()
	var usernames []string
	for result.Next() {
		var username string
		if err := result.Scan(&username); err != nil {
			t.Fatalf("scan migrated username: %v", err)
		}
		usernames = append(usernames, username)
	}
	if err := result.Err(); err != nil {
		t.Fatalf("read migrated usernames: %v", err)
	}
	expected := []string{"alice", "alice-2", "user-a"}
	if strings.Join(usernames, ",") != strings.Join(expected, ",") {
		t.Fatalf("migrated usernames = %v, want %v", usernames, expected)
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

func TestRestoreBackupReplacesLiveDatabaseAndKeepsSafetySnapshot(t *testing.T) {
	ctx := t.Context()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x37}, 32))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer database.Close()

	insert := func(id string) {
		t.Helper()
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO accounts(id, provider, name, email, status, accent, capabilities, created_at, updated_at)
			VALUES (?, 'imap', ?, ?, 'connected', '#2563d9', '[]', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
			id, id, id+"@example.test"); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	countAccounts := func() int {
		t.Helper()
		var count int
		if err := database.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM accounts").Scan(&count); err != nil {
			t.Fatalf("count accounts: %v", err)
		}
		return count
	}

	insert("acct_before")
	snapshot, err := database.CreateBackup(ctx)
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}
	if _, err := database.DB().ExecContext(ctx, "DELETE FROM accounts"); err != nil {
		t.Fatalf("delete accounts: %v", err)
	}
	insert("acct_after")
	if countAccounts() != 1 {
		t.Fatalf("accounts after delete = %d, want 1", countAccounts())
	}

	safety, err := database.RestoreBackup(ctx, snapshot.Filename)
	if err != nil {
		t.Fatalf("restore backup: %v", err)
	}
	if safety.Filename == snapshot.Filename || safety.Filename == "" {
		t.Fatalf("safety snapshot = %+v, want a new file", safety)
	}
	var restoredID string
	if err := database.DB().QueryRowContext(ctx, "SELECT id FROM accounts").Scan(&restoredID); err != nil {
		t.Fatalf("read restored account: %v", err)
	}
	if restoredID != "acct_before" || countAccounts() != 1 {
		t.Fatalf("restored account = %q (%d rows), want acct_before", restoredID, countAccounts())
	}

	// The safety snapshot holds the state that was replaced, so restoring it
	// undoes the restore.
	if _, err := database.RestoreBackup(ctx, safety.Filename); err != nil {
		t.Fatalf("restore safety snapshot: %v", err)
	}
	if err := database.DB().QueryRowContext(ctx, "SELECT id FROM accounts").Scan(&restoredID); err != nil {
		t.Fatalf("read undone account: %v", err)
	}
	if restoredID != "acct_after" {
		t.Fatalf("account after undoing restore = %q, want acct_after", restoredID)
	}
}

func TestRestoreBackupRejectsInvalidNames(t *testing.T) {
	ctx := t.Context()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x38}, 32))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer database.Close()
	for _, name := range []string{"", "../openmailx.db", "notes.txt", "missing.db"} {
		if _, err := database.RestoreBackup(ctx, name); err == nil {
			t.Fatalf("RestoreBackup(%q) succeeded, want an error", name)
		}
	}
}
