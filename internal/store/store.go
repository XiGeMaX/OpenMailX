package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	sqlite3 "github.com/mutecomm/go-sqlcipher/v4"
)

type Store struct {
	db        *sql.DB
	path      string
	driver    string
	keyHex    string
	backupDir string
	mu        sync.Mutex
}

const encryptedDriverName = "openmailx-sqlcipher"

func init() {
	sql.Register(encryptedDriverName, &sqlite3.SQLiteDriver{})
}

func encryptedDSN(path, keyHex string) string {
	location := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	query := location.Query()
	query.Set("_pragma_key", "x'"+keyHex+"'")
	query.Set("_pragma_cipher_page_size", "4096")
	query.Set("_foreign_keys", "1")
	query.Set("_busy_timeout", "5000")
	query.Set("_journal_mode", "WAL")
	query.Set("_synchronous", "NORMAL")
	location.RawQuery = query.Encode()
	return location.String()
}

func Open(ctx context.Context, path string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("database key must contain exactly 32 bytes")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating database directory: %w", err)
	}

	keyHex := hex.EncodeToString(key)

	db, err := sql.Open(encryptedDriverName, encryptedDSN(path, keyHex))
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

func (s *Store) migrate(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("creating database schema: %w", err)
	}
	if err := s.migrateOutboxScope(ctx); err != nil {
		return err
	}
	var version int
	err := s.db.QueryRowContext(ctx, "SELECT version FROM schema_version LIMIT 1").Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = s.db.ExecContext(ctx, "INSERT INTO schema_version(version) VALUES (2)")
	} else if err == nil && version < 2 {
		_, err = s.db.ExecContext(ctx, "UPDATE schema_version SET version = 2 WHERE version < 2")
	}
	if err != nil {
		return fmt.Errorf("checking schema version: %w", err)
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
	filename := "openmailx-" + time.Now().UTC().Format("20060102-150405.000") + ".db"
	destination := filepath.Join(s.backupDir, filename)

	sourceDB, err := s.db.Conn(ctx)
	if err != nil {
		return BackupFile{}, fmt.Errorf("reserving source connection: %w", err)
	}
	defer sourceDB.Close()
	destinationDBHandle, err := sql.Open(s.driver, encryptedDSN(destination, s.keyHex))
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
	return BackupFile{Filename: filename, Path: destination, Size: info.Size(), Checksum: checksum, CreatedAt: info.ModTime().UTC(), Verified: true}, nil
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
		checksum, checksumErr := fileChecksum(path)
		backups = append(backups, BackupFile{
			Filename: entry.Name(), Path: path, Size: info.Size(), Checksum: checksum,
			CreatedAt: info.ModTime().UTC(), Verified: checksumErr == nil,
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
	backupDB, err := sql.Open(s.driver, encryptedDSN(path, s.keyHex))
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
