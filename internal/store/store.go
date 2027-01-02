package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	sqlite3 "github.com/mutecomm/go-sqlcipher/v4"
)

type Store struct {
	db        *sql.DB
	path      string
	driver    string
	keyHex    string
	backupDir string
	mu        sync.Mutex
	backupMu  sync.Mutex
}

const encryptedDriverName = "openmailx-sqlcipher"
const currentSchemaVersion = 19

var ErrSchemaTooNew = errors.New("database schema is newer than this version of OpenMailX")

func init() {
	sql.Register(encryptedDriverName, &sqlite3.SQLiteDriver{})
}

func databaseFileURI(path, goos string) string {
	if goos == "windows" {
		path = strings.ReplaceAll(path, `\`, "/")
		if len(path) >= 2 && path[1] == ':' && path[0] != '/' {
			path = "/" + path
		}
	} else {
		path = filepath.ToSlash(path)
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func encryptedDSN(path, keyHex string) (string, error) {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving database path: %w", err)
	}
	location, err := url.Parse(databaseFileURI(absolutePath, runtime.GOOS))
	if err != nil {
		return "", fmt.Errorf("encoding database path: %w", err)
	}
	query := location.Query()
	query.Set("_pragma_key", "x'"+keyHex+"'")
	query.Set("_pragma_cipher_page_size", "4096")
	query.Set("_foreign_keys", "1")
	query.Set("_busy_timeout", "5000")
	query.Set("_journal_mode", "WAL")
	query.Set("_synchronous", "NORMAL")
	location.RawQuery = query.Encode()
	return location.String(), nil
}

func Open(ctx context.Context, path string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("database key must contain exactly 32 bytes")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating database directory: %w", err)
	}

	keyHex := hex.EncodeToString(key)

	dsn, err := encryptedDSN(path, keyHex)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(encryptedDriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("opening encrypted database: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(2 * time.Minute)
	db.SetConnMaxLifetime(10 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("unlocking encrypted database: %w", err)
	}

	store := &Store{
		db:        db,
		path:      path,
		driver:    encryptedDriverName,
		keyHex:    keyHex,
		backupDir: filepath.Join(filepath.Dir(path), "backups"),
	}
	if err := store.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) DB() *sql.DB {
	return s.db
}

var secretAAD = []byte("openmailx:account-credential:v1")

// SealSecret protects credentials with a purpose-specific key derived from the
// profile key. SQLCipher remains the outer layer; this prevents a copied secret
// blob from being useful on its own without the profile key.
func (s *Store) SealSecret(plaintext []byte) ([]byte, error) {
	key, err := s.secretKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("creating credential cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("creating credential AEAD: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generating credential nonce: %w", err)
	}
	sealed := make([]byte, 1, 1+len(nonce)+len(plaintext)+gcm.Overhead())
	sealed[0] = 1
	sealed = append(sealed, nonce...)
	sealed = gcm.Seal(sealed, nonce, plaintext, secretAAD)
	return sealed, nil
}

func (s *Store) OpenSecret(sealed []byte) ([]byte, error) {
	key, err := s.secretKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("creating credential cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("creating credential AEAD: %w", err)
	}
	if len(sealed) < 1+gcm.NonceSize()+gcm.Overhead() || sealed[0] != 1 {
		return nil, errors.New("credential envelope is invalid")
	}
	nonce := sealed[1 : 1+gcm.NonceSize()]
	plaintext, err := gcm.Open(nil, nonce, sealed[1+gcm.NonceSize():], secretAAD)
	if err != nil {
		return nil, errors.New("credential envelope could not be opened")
	}
	return plaintext, nil
}

func (s *Store) secretKey() ([]byte, error) {
	profileKey, err := hex.DecodeString(s.keyHex)
	if err != nil || len(profileKey) != 32 {
		return nil, errors.New("profile key is invalid")
	}
	derive := hmac.New(sha256.New, profileKey)
	_, _ = derive.Write([]byte("openmailx/account-credentials/v1"))
	return derive.Sum(nil), nil
}

func (s *Store) migrate(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tableExists, hasVersion, version, err := s.currentSchemaState(ctx)
	if err != nil {
		return err
	}
	if hasVersion && version > currentSchemaVersion {
		return fmt.Errorf(
			"%w: database schema version %d exceeds supported version %d",
			ErrSchemaTooNew,
			version,
			currentSchemaVersion,
		)
	}
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("creating database schema: %w", err)
	}
	if err := s.migrateOutboxScope(ctx); err != nil {
		return err
	}
	if err := s.migrateOutboxDelivery(ctx); err != nil {
		return err
	}
	if err := s.migrateRichMail(ctx); err != nil {
		return err
	}
	if err := s.migrateOwnership(ctx); err != nil {
		return err
	}
	if err := s.migratePINProtection(ctx); err != nil {
		return err
	}
	if err := s.migrateConnectionAuthentication(ctx); err != nil {
		return err
	}
	if err := s.migrateConnectionProxy(ctx); err != nil {
		return err
	}
	if err := s.migrateConnectionSyncPolicy(ctx); err != nil {
		return err
	}
	if err := s.migrateConnectionPOP3(ctx); err != nil {
		return err
	}
	if err := s.migrateUserIdentifiers(ctx); err != nil {
		return err
	}
	if err := s.migrateUserAvatar(ctx); err != nil {
		return err
	}
	if !tableExists || !hasVersion {
		_, err = s.db.ExecContext(ctx, "INSERT INTO schema_version(version) VALUES (?)", currentSchemaVersion)
	} else if version < currentSchemaVersion {
		_, err = s.db.ExecContext(
			ctx,
			"UPDATE schema_version SET version = ? WHERE version < ?",
			currentSchemaVersion,
			currentSchemaVersion,
		)
	}
	if err != nil {
		return fmt.Errorf("checking schema version: %w", err)
	}
	return nil
}

func (s *Store) currentSchemaState(ctx context.Context) (tableExists, hasVersion bool, version int, err error) {
	var count int
	if err := s.db.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_version'",
	).Scan(&count); err != nil {
		return false, false, 0, fmt.Errorf("locating schema version table: %w", err)
	}
	if count == 0 {
		return false, false, 0, nil
	}
	if err := s.db.QueryRowContext(
		ctx,
		"SELECT COUNT(*), COALESCE(MAX(version), 0) FROM schema_version",
	).Scan(&count, &version); err != nil {
		return false, false, 0, fmt.Errorf("reading schema version: %w", err)
	}
	return true, count > 0, version, nil
}

func (s *Store) migrateRichMail(ctx context.Context) error {
	for _, table := range []string{"messages", "outbox"} {
		columns, err := tableColumns(ctx, s.db, table)
		if err != nil {
			return err
		}
		if columns["body_html"] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN body_html TEXT NOT NULL DEFAULT ''"); err != nil {
			return fmt.Errorf("adding %s.body_html: %w", table, err)
		}
	}
	return nil
}

func (s *Store) migratePINProtection(ctx context.Context) error {
	sessionColumns, err := tableColumns(ctx, s.db, "user_sessions")
	if err != nil {
		return err
	}
	if !sessionColumns["pin_last_activity_at"] {
		if _, err := s.db.ExecContext(ctx, "ALTER TABLE user_sessions ADD COLUMN pin_last_activity_at TEXT"); err != nil {
			return fmt.Errorf("adding user_sessions.pin_last_activity_at: %w", err)
		}
	}
	pinColumns, err := tableColumns(ctx, s.db, "user_pin_settings")
	if err != nil {
		return err
	}
	if !pinColumns["auto_lock_enabled"] {
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE user_pin_settings
			ADD COLUMN auto_lock_enabled INTEGER NOT NULL DEFAULT 0 CHECK(auto_lock_enabled IN (0, 1))`); err != nil {
			return fmt.Errorf("adding user_pin_settings.auto_lock_enabled: %w", err)
		}
	}
	return nil
}

func (s *Store) migrateConnectionAuthentication(ctx context.Context) error {
	columns, err := tableColumns(ctx, s.db, "account_connections")
	if err != nil {
		return err
	}
	additions := []struct {
		name      string
		statement string
	}{
		{
			name:      "auth_type",
			statement: "ALTER TABLE account_connections ADD COLUMN auth_type TEXT NOT NULL DEFAULT 'password'",
		},
		{
			name:      "oauth_provider",
			statement: "ALTER TABLE account_connections ADD COLUMN oauth_provider TEXT NOT NULL DEFAULT ''",
		},
		{
			name:      "oauth_expires_at",
			statement: "ALTER TABLE account_connections ADD COLUMN oauth_expires_at TEXT",
		},
	}
	for _, addition := range additions {
		if columns[addition.name] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, addition.statement); err != nil {
			return fmt.Errorf("adding account_connections.%s: %w", addition.name, err)
		}
	}
	return nil
}

func (s *Store) migrateConnectionProxy(ctx context.Context) error {
	columns, err := tableColumns(ctx, s.db, "account_connections")
	if err != nil {
		return err
	}
	additions := []struct {
		name      string
		statement string
	}{
		{name: "proxy_type", statement: "ALTER TABLE account_connections ADD COLUMN proxy_type TEXT NOT NULL DEFAULT ''"},
		{name: "proxy_host", statement: "ALTER TABLE account_connections ADD COLUMN proxy_host TEXT NOT NULL DEFAULT ''"},
		{name: "proxy_port", statement: "ALTER TABLE account_connections ADD COLUMN proxy_port INTEGER NOT NULL DEFAULT 0"},
		{name: "proxy_username", statement: "ALTER TABLE account_connections ADD COLUMN proxy_username TEXT NOT NULL DEFAULT ''"},
	}
	for _, addition := range additions {
		if columns[addition.name] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, addition.statement); err != nil {
			return fmt.Errorf("adding account_connections.%s: %w", addition.name, err)
		}
	}
	return nil
}

func (s *Store) migrateConnectionSyncPolicy(ctx context.Context) error {
	columns, err := tableColumns(ctx, s.db, "account_connections")
	if err != nil {
		return err
	}
	additions := []struct {
		name      string
		statement string
	}{
		{
			name:      "sync_interval_minutes",
			statement: "ALTER TABLE account_connections ADD COLUMN sync_interval_minutes INTEGER NOT NULL DEFAULT 0",
		},
		{
			name:      "sync_message_limit",
			statement: "ALTER TABLE account_connections ADD COLUMN sync_message_limit INTEGER NOT NULL DEFAULT 1000",
		},
		{
			name:      "delete_behavior",
			statement: "ALTER TABLE account_connections ADD COLUMN delete_behavior TEXT NOT NULL DEFAULT 'ask'",
		},
	}
	for _, addition := range additions {
		if columns[addition.name] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, addition.statement); err != nil {
			return fmt.Errorf("adding account_connections.%s: %w", addition.name, err)
		}
	}
	return nil
}

func (s *Store) migrateConnectionPOP3(ctx context.Context) error {
	columns, err := tableColumns(ctx, s.db, "account_connections")
	if err != nil {
		return err
	}
	additions := []struct {
		name      string
		statement string
	}{
		{name: "pop3_host", statement: "ALTER TABLE account_connections ADD COLUMN pop3_host TEXT NOT NULL DEFAULT ''"},
		{name: "pop3_port", statement: "ALTER TABLE account_connections ADD COLUMN pop3_port INTEGER NOT NULL DEFAULT 0"},
		{name: "pop3_security", statement: "ALTER TABLE account_connections ADD COLUMN pop3_security TEXT NOT NULL DEFAULT ''"},
		{name: "pop3_username", statement: "ALTER TABLE account_connections ADD COLUMN pop3_username TEXT NOT NULL DEFAULT ''"},
	}
	for _, addition := range additions {
		if columns[addition.name] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, addition.statement); err != nil {
			return fmt.Errorf("adding account_connections.%s: %w", addition.name, err)
		}
	}
	return nil
}

func (s *Store) migrateUserIdentifiers(ctx context.Context) error {
	columns, err := tableColumns(ctx, s.db, "users")
	if err != nil {
		return err
	}
	if columns["username"] {
		return nil
	}
	if !columns["email"] {
		return errors.New("users table has neither email nor username column")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting username migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "ALTER TABLE users RENAME COLUMN email TO username"); err != nil {
		return fmt.Errorf("renaming users.email to users.username: %w", err)
	}
	rows, err := tx.QueryContext(ctx, "SELECT id, username FROM users ORDER BY id")
	if err != nil {
		return fmt.Errorf("reading legacy user identifiers: %w", err)
	}
	type legacyUser struct {
		id       string
		username string
	}
	var users []legacyUser
	for rows.Next() {
		var user legacyUser
		if err := rows.Scan(&user.id, &user.username); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scanning legacy user identifier: %w", err)
		}
		users = append(users, user)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("closing legacy user identifiers: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading legacy user identifiers: %w", err)
	}

	used := make(map[string]bool, len(users))
	for _, user := range users {
		base := legacyUsername(user.username)
		candidate := base
		for suffix := 2; used[strings.ToLower(candidate)]; suffix++ {
			tag := fmt.Sprintf("-%d", suffix)
			runes := []rune(base)
			if max := 32 - len([]rune(tag)); len(runes) > max {
				runes = runes[:max]
			}
			candidate = strings.TrimRight(string(runes), "._-") + tag
		}
		if _, err := tx.ExecContext(ctx, "UPDATE users SET username = ? WHERE id = ?", candidate, user.id); err != nil {
			return fmt.Errorf("updating legacy username %q: %w", user.username, err)
		}
		used[strings.ToLower(candidate)] = true
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing username migration: %w", err)
	}
	return nil
}

func legacyUsername(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if at := strings.IndexByte(value, '@'); at >= 0 {
		value = value[:at]
	}
	var builder strings.Builder
	separator := false
	for _, character := range value {
		if unicode.IsLetter(character) || unicode.IsNumber(character) || character == '.' || character == '_' || character == '-' {
			builder.WriteRune(character)
			separator = false
			continue
		}
		if builder.Len() > 0 && !separator {
			builder.WriteByte('-')
			separator = true
		}
	}
	candidate := strings.Trim(builder.String(), "._-")
	runes := []rune(candidate)
	if len(runes) < 2 {
		if candidate == "" {
			candidate = "user"
		} else {
			candidate = "user-" + candidate
		}
		runes = []rune(candidate)
	}
	if len(runes) > 32 {
		candidate = strings.TrimRight(string(runes[:32]), "._-")
	}
	return candidate
}

func (s *Store) migrateUserAvatar(ctx context.Context) error {
	columns, err := tableColumns(ctx, s.db, "users")
	if err != nil {
		return err
	}
	if columns["avatar"] {
		return nil
	}
	if _, err := s.db.ExecContext(ctx, "ALTER TABLE users ADD COLUMN avatar TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("adding users.avatar: %w", err)
	}
	return nil
}

func (s *Store) migrateOwnership(ctx context.Context) error {
	for _, table := range []string{"accounts", "mcp_grants", "api_tokens", "audit_events", "approvals"} {
		columns, err := tableColumns(ctx, s.db, table)
		if err != nil {
			return err
		}
		if columns["owner_user_id"] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN owner_user_id TEXT NOT NULL DEFAULT 'local-user'"); err != nil {
			return fmt.Errorf("adding %s.owner_user_id: %w", table, err)
		}
	}

	settingsColumns, err := tableColumns(ctx, s.db, "settings")
	if err != nil {
		return err
	}
	if !settingsColumns["owner_user_id"] {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("starting settings ownership migration: %w", err)
		}
		defer tx.Rollback()
		statements := []string{
			`ALTER TABLE settings RENAME TO settings_v3`,
			`CREATE TABLE settings (
				owner_user_id TEXT NOT NULL DEFAULT 'local-user',
				key TEXT NOT NULL,
				value TEXT NOT NULL,
				PRIMARY KEY(owner_user_id, key)
			)`,
			`INSERT INTO settings(owner_user_id, key, value)
			 SELECT 'local-user', key, value FROM settings_v3`,
			`DROP TABLE settings_v3`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrating settings ownership: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("committing settings ownership migration: %w", err)
		}
	}

	indexes := []string{
		"CREATE INDEX IF NOT EXISTS accounts_owner ON accounts(owner_user_id, name)",
		"CREATE INDEX IF NOT EXISTS mcp_grants_owner ON mcp_grants(owner_user_id, created_at DESC)",
		"CREATE INDEX IF NOT EXISTS api_tokens_owner ON api_tokens(owner_user_id, created_at DESC)",
		"CREATE INDEX IF NOT EXISTS audit_owner_created ON audit_events(owner_user_id, created_at DESC)",
		"CREATE INDEX IF NOT EXISTS approvals_owner_requested ON approvals(owner_user_id, status, requested_at DESC)",
	}
	for _, statement := range indexes {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("indexing user ownership: %w", err)
		}
	}
	return nil
}

func (s *Store) migrateOutboxScope(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, "PRAGMA table_info(outbox)")
	if err != nil {
		return fmt.Errorf("inspecting outbox schema: %w", err)
	}
	defer rows.Close()
	hasCallerScope := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return fmt.Errorf("reading outbox schema: %w", err)
		}
		if name == "caller_scope" {
			hasCallerScope = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading outbox schema: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("closing outbox schema query: %w", err)
	}
	if hasCallerScope {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting outbox migration: %w", err)
	}
	defer tx.Rollback()
	migration := []string{
		`ALTER TABLE outbox RENAME TO outbox_v1`,
		`CREATE TABLE outbox (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			thread_id TEXT NOT NULL DEFAULT '',
			to_json TEXT NOT NULL,
			cc_json TEXT NOT NULL DEFAULT '[]',
			bcc_json TEXT NOT NULL DEFAULT '[]',
			subject TEXT NOT NULL,
			body TEXT NOT NULL,
			status TEXT NOT NULL,
			caller_scope TEXT NOT NULL,
			idempotency_key TEXT NOT NULL,
			request_hash TEXT NOT NULL,
			send_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			error TEXT NOT NULL DEFAULT '',
			UNIQUE(caller_scope, idempotency_key)
		)`,
		`INSERT INTO outbox(id, account_id, thread_id, to_json, cc_json, bcc_json, subject, body, status, caller_scope, idempotency_key, request_hash, send_at, created_at, error)
		 SELECT id, account_id, thread_id, to_json, cc_json, bcc_json, subject, body, status, 'legacy', idempotency_key, request_hash, send_at, created_at, error FROM outbox_v1`,
		`DROP TABLE outbox_v1`,
	}
	for _, statement := range migration {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrating outbox idempotency scope: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing outbox migration: %w", err)
	}
	return nil
}

func (s *Store) migrateOutboxDelivery(ctx context.Context) error {
	columns, err := tableColumns(ctx, s.db, "outbox")
	if err != nil {
		return err
	}
	additions := []struct {
		name      string
		statement string
	}{
		{name: "attempts", statement: "ALTER TABLE outbox ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0"},
		{name: "next_attempt_at", statement: "ALTER TABLE outbox ADD COLUMN next_attempt_at TEXT"},
		{name: "updated_at", statement: "ALTER TABLE outbox ADD COLUMN updated_at TEXT NOT NULL DEFAULT ''"},
	}
	for _, addition := range additions {
		if columns[addition.name] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, addition.statement); err != nil {
			return fmt.Errorf("adding outbox.%s: %w", addition.name, err)
		}
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE outbox SET updated_at = created_at WHERE updated_at = ''"); err != nil {
		return fmt.Errorf("backfilling outbox update time: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS outbox_delivery_due ON outbox(status, send_at, next_attempt_at)"); err != nil {
		return fmt.Errorf("indexing outbox delivery queue: %w", err)
	}
	return nil
}

func tableColumns(ctx context.Context, db *sql.DB, table string) (map[string]bool, error) {
	allowed := map[string]bool{
		"accounts": true, "mcp_grants": true, "api_tokens": true, "audit_events": true,
		"approvals": true, "settings": true, "outbox": true, "user_sessions": true,
		"user_pin_settings": true, "account_connections": true, "users": true, "messages": true,
		"fnos_identities": true, "user_recovery_codes": true,
	}
	if !allowed[table] {
		return nil, errors.New("unsupported schema inspection target")
	}
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return nil, fmt.Errorf("inspecting %s schema: %w", table, err)
	}
	defer rows.Close()
	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, fmt.Errorf("reading %s schema: %w", table, err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading %s schema: %w", table, err)
	}
	return columns, nil
}

func (s *Store) CheckIntegrity(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, "PRAGMA cipher_integrity_check")
	if err != nil {
		return fmt.Errorf("opening encrypted integrity check: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return fmt.Errorf("reading encrypted integrity result: %w", err)
		}
		if result != "" && !strings.EqualFold(result, "ok") {
			return fmt.Errorf("database integrity check failed: %s", result)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("checking encrypted pages: %w", err)
	}
	return nil
}

type BackupFile struct {
	Filename  string
	Path      string
	Size      int64
	Checksum  string
	CreatedAt time.Time
	Verified  bool
}

// CreateBackup uses SQLite's online backup API, so the copy is consistent
// even while the workspace is being used. The destination inherits SQLCipher
// page encryption from the registered connection key.
func (s *Store) CreateBackup(ctx context.Context) (BackupFile, error) {
	if err := os.MkdirAll(s.backupDir, 0o700); err != nil {
		return BackupFile{}, fmt.Errorf("creating backup directory: %w", err)
	}
	filename, destination, err := s.reserveBackupDestination(time.Now().UTC())
	if err != nil {
		return BackupFile{}, err
	}
	completed := false
	defer func() {
		if !completed {
			_ = os.Remove(destination)
		}
	}()

	sourceDB, err := s.db.Conn(ctx)
	if err != nil {
		return BackupFile{}, fmt.Errorf("reserving source connection: %w", err)
	}
	defer sourceDB.Close()
	destinationDSN, err := encryptedDSN(destination, s.keyHex)
	if err != nil {
		_ = os.Remove(destination)
		return BackupFile{}, fmt.Errorf("encoding backup destination: %w", err)
	}
	destinationDBHandle, err := sql.Open(s.driver, destinationDSN)
	if err != nil {
		return BackupFile{}, fmt.Errorf("opening backup destination: %w", err)
	}
	destinationDB := destinationDBHandle
	defer destinationDB.Close()
	destinationConn, err := destinationDB.Conn(ctx)
	if err != nil {
		return BackupFile{}, fmt.Errorf("reserving backup connection: %w", err)
	}
	defer destinationConn.Close()

	var backupErr error
	err = destinationConn.Raw(func(destinationRaw any) error {
		return sourceDB.Raw(func(sourceRaw any) error {
			destinationSQLite, ok := destinationRaw.(*sqlite3.SQLiteConn)
			if !ok {
				return errors.New("backup destination is not SQLite")
			}
			sourceSQLite, ok := sourceRaw.(*sqlite3.SQLiteConn)
			if !ok {
				return errors.New("backup source is not SQLite")
			}
			backup, err := destinationSQLite.Backup("main", sourceSQLite, "main")
			if err != nil {
				return fmt.Errorf("starting online backup: %w", err)
			}
			defer func() {
				if finishErr := backup.Finish(); finishErr != nil && backupErr == nil {
					backupErr = finishErr
				}
			}()
			for {
				done, stepErr := backup.Step(256)
				if stepErr != nil {
					return fmt.Errorf("copying encrypted pages: %w", stepErr)
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				default:
				}
				if done {
					return nil
				}
			}
		})
	})
	if err == nil {
		err = backupErr
	}
	if err != nil {
		_ = os.Remove(destination)
		return BackupFile{}, err
	}
	_ = os.Chmod(destination, 0o600)
	info, err := os.Stat(destination)
	if err != nil {
		return BackupFile{}, fmt.Errorf("reading backup metadata: %w", err)
	}
	checksum, err := fileChecksum(destination)
	if err != nil {
		return BackupFile{}, err
	}
	result := BackupFile{Filename: filename, Path: destination, Size: info.Size(), Checksum: checksum, CreatedAt: info.ModTime().UTC(), Verified: true}
	completed = true
	return result, nil
}

func (s *Store) reserveBackupDestination(now time.Time) (string, string, error) {
	for range 16 {
		suffix := make([]byte, 6)
		if _, err := rand.Read(suffix); err != nil {
			return "", "", fmt.Errorf("generating backup filename: %w", err)
		}
		filename := "openmailx-" + now.Format("20060102-150405.000") + "-" + hex.EncodeToString(suffix) + ".db"
		destination := filepath.Join(s.backupDir, filename)
		file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", "", fmt.Errorf("reserving backup destination: %w", err)
		}
		if err := file.Close(); err != nil {
			_ = os.Remove(destination)
			return "", "", fmt.Errorf("reserving backup destination: %w", err)
		}
		return filename, destination, nil
	}
	return "", "", errors.New("unable to reserve a unique backup filename")
}

func (s *Store) ListBackups() ([]BackupFile, error) {
	entries, err := os.ReadDir(s.backupDir)
	if errors.Is(err, os.ErrNotExist) {
		return []BackupFile{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing backups: %w", err)
	}
	backups := make([]BackupFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".db") {
			continue
		}
		path := filepath.Join(s.backupDir, entry.Name())
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		checksum, _ := fileChecksum(path)
		backups = append(backups, BackupFile{
			Filename: entry.Name(), Path: path, Size: info.Size(), Checksum: checksum,
			CreatedAt: info.ModTime().UTC(), Verified: false,
		})
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i].CreatedAt.After(backups[j].CreatedAt) })
	return backups, nil
}

func (s *Store) VerifyBackup(ctx context.Context, filename string) error {
	if filename == "" || filepath.Base(filename) != filename || !strings.HasSuffix(filename, ".db") {
		return errors.New("invalid backup filename")
	}
	path := filepath.Join(s.backupDir, filename)
	// Opening a missing SQLite file would create an empty database that still
	// passes the integrity check, so the backup must exist before it is read.
	info, statErr := os.Stat(path)
	if statErr != nil {
		return fmt.Errorf("reading backup: %w", statErr)
	}
	if info.IsDir() {
		return errors.New("backup path is a directory")
	}
	dsn, err := encryptedDSN(path, s.keyHex)
	if err != nil {
		return fmt.Errorf("encoding backup path: %w", err)
	}
	backupDB, err := sql.Open(s.driver, dsn)
	if err != nil {
		return fmt.Errorf("opening backup: %w", err)
	}
	defer backupDB.Close()
	if err := backupDB.PingContext(ctx); err != nil {
		return fmt.Errorf("unlocking backup: %w", err)
	}
	rows, err := backupDB.QueryContext(ctx, "PRAGMA cipher_integrity_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var message string
		if err := rows.Scan(&message); err != nil {
			return err
		}
		if message != "" && !strings.EqualFold(message, "ok") {
			return fmt.Errorf("backup integrity check failed: %s", message)
		}
	}
	return rows.Err()
}

// DeleteBackup removes a local snapshot from the backup directory.
func (s *Store) DeleteBackup(filename string) error {
	if filename == "" || filepath.Base(filename) != filename || !strings.HasSuffix(filename, ".db") {
		return errors.New("invalid backup filename")
	}
	path := filepath.Join(s.backupDir, filename)
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("backup path is not a file")
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("removing backup: %w", err)
	}
	return nil
}

func (s *Store) BackupPath(filename string) (string, error) {
	if filename == "" || filepath.Base(filename) != filename || !strings.HasSuffix(filename, ".db") {
		return "", errors.New("invalid backup filename")
	}
	path := filepath.Join(s.backupDir, filename)
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("backup path is not a file")
	}
	return path, nil
}

// RestoreBackup replaces the live database with the contents of a local
// snapshot. A safety snapshot of the current state is written first, so the
// restore can be undone. The database stays open: SQLite's online backup API
// rewrites the encrypted pages in place and every later query reads the
// restored data.
func (s *Store) RestoreBackup(ctx context.Context, filename string) (BackupFile, error) {
	if filename == "" || filepath.Base(filename) != filename || !strings.HasSuffix(filename, ".db") {
		return BackupFile{}, errors.New("invalid backup filename")
	}
	path := filepath.Join(s.backupDir, filename)
	if err := s.VerifyBackup(ctx, filename); err != nil {
		return BackupFile{}, fmt.Errorf("verifying backup: %w", err)
	}
	safety, err := s.CreateBackup(ctx)
	if err != nil {
		return BackupFile{}, fmt.Errorf("creating safety snapshot: %w", err)
	}
	backupDSN, err := encryptedDSN(path, s.keyHex)
	if err != nil {
		return BackupFile{}, fmt.Errorf("encoding backup path: %w", err)
	}
	sourceDB, err := sql.Open(s.driver, backupDSN)
	if err != nil {
		return BackupFile{}, fmt.Errorf("opening backup: %w", err)
	}
	defer sourceDB.Close()
	sourceConn, err := sourceDB.Conn(ctx)
	if err != nil {
		return BackupFile{}, fmt.Errorf("reserving backup connection: %w", err)
	}
	defer sourceConn.Close()
	liveConn, err := s.db.Conn(ctx)
	if err != nil {
		return BackupFile{}, fmt.Errorf("reserving destination connection: %w", err)
	}
	defer liveConn.Close()

	var restoreErr error
	err = liveConn.Raw(func(liveRaw any) error {
		return sourceConn.Raw(func(sourceRaw any) error {
			liveSQLite, ok := liveRaw.(*sqlite3.SQLiteConn)
			if !ok {
				return errors.New("destination database is not SQLite")
			}
			sourceSQLite, ok := sourceRaw.(*sqlite3.SQLiteConn)
			if !ok {
				return errors.New("backup source is not SQLite")
			}
			backup, err := liveSQLite.Backup("main", sourceSQLite, "main")
			if err != nil {
				return fmt.Errorf("starting restore: %w", err)
			}
			defer func() {
				if finishErr := backup.Finish(); finishErr != nil && restoreErr == nil {
					restoreErr = finishErr
				}
			}()
			for {
				done, stepErr := backup.Step(256)
				if stepErr != nil {
					return fmt.Errorf("restoring encrypted pages: %w", stepErr)
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				default:
				}
				if done {
					return nil
				}
			}
		})
	})
	if err == nil {
		err = restoreErr
	}
	if err != nil {
		return BackupFile{}, err
	}
	if err := s.migrate(ctx); err != nil {
		return BackupFile{}, fmt.Errorf("migrating restored database: %w", err)
	}
	return safety, nil
}

func fileChecksum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("opening backup for checksum: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("hashing backup: %w", err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
