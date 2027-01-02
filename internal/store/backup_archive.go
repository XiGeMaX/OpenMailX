package store

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	sqlite3 "github.com/mutecomm/go-sqlcipher/v4"
	"golang.org/x/crypto/argon2"
)

const (
	backupArchiveFormatVersion = 2
	backupArchiveExtension     = ".omxb"
	backupArchiveChunkSize     = 1 << 20
	backupStreamChunkSize      = 1 << 20
	backupMaximumHeaderBytes   = 64 << 10
	backupMaximumPayloadBytes  = int64(32 << 30)
)

var backupArchiveMagic = [8]byte{'O', 'M', 'X', 'B', '2', '\r', '\n', 0}

var backupChunkAAD = []byte("openmailx:backup-chunk:v2")
var backupPassphraseVerifier = []byte("openmailx:backup-passphrase:v2")

// ArchiveScope describes the logical contents of one backup. Empty date
// bounds mean unbounded, while empty AccountIDs means every account only in
// DescriptionScope. Stored manifests always resolve AccountIDs to concrete
// account IDs so a later restore cannot overwrite accounts created after the
// backup.
type ArchiveScope struct {
	From               string   `json:"from,omitempty"`
	To                 string   `json:"to,omitempty"`
	AccountIDs         []string `json:"accountIds,omitempty"`
	AllAccounts        bool     `json:"allAccounts"`
	IncludeAttachments bool     `json:"includeAttachments"`
}

type ArchiveContents struct {
	Accounts    int `json:"accounts"`
	Messages    int `json:"messages"`
	Attachments int `json:"attachments"`
	Events      int `json:"events"`
	Contacts    int `json:"contacts"`
	Tasks       int `json:"tasks"`
}

type BackupArchiveFile struct {
	Filename    string
	Path        string
	Size        int64
	StoredSize  int64
	SavedBytes  int64
	Checksum    string
	CreatedAt   time.Time
	Verified    bool
	Encrypted   bool
	Protected   bool
	Incremental bool
	Full        bool
	Scope       ArchiveScope
	Contents    ArchiveContents
}

type ArchiveCreateOptions struct {
	Scope       ArchiveScope
	Incremental bool
	Passphrase  string
}

type backupKDF struct {
	Algorithm string `json:"algorithm"`
	Salt      []byte `json:"salt"`
	Time      uint32 `json:"time"`
	Memory    uint32 `json:"memoryKiB"`
	Threads   uint8  `json:"threads"`
	KeyLength uint32 `json:"keyLength"`
	Verifier  []byte `json:"verifier,omitempty"`
}

type backupObjectRef struct {
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Stored int64  `json:"storedSize"`
	Index  int    `json:"index"`
	Reused bool   `json:"reused,omitempty"`
}

type backupManifest struct {
	Format      int               `json:"format"`
	Filename    string            `json:"filename"`
	CreatedAt   time.Time         `json:"createdAt"`
	Scope       ArchiveScope      `json:"scope"`
	Contents    ArchiveContents   `json:"contents"`
	Full        bool              `json:"full"`
	Incremental bool              `json:"incremental"`
	Protected   bool              `json:"protected"`
	KDF         *backupKDF        `json:"kdf,omitempty"`
	Objects     []backupObjectRef `json:"objects"`
	DataSize    int64             `json:"dataSize"`
	StoredSize  int64             `json:"storedSize"`
	SavedBytes  int64             `json:"savedBytes"`
	Checksum    string            `json:"checksum"`
}

type portableBackupHeader struct {
	Format      int             `json:"format"`
	CreatedAt   time.Time       `json:"createdAt"`
	Scope       ArchiveScope    `json:"scope"`
	Contents    ArchiveContents `json:"contents"`
	Full        bool            `json:"full"`
	Protected   bool            `json:"protected"`
	KDF         *backupKDF      `json:"kdf,omitempty"`
	PayloadSize int64           `json:"payloadSize"`
	SHA256      string          `json:"sha256"`
}

func (s *Store) archiveRoot() string {
	return filepath.Join(s.backupDir, "archive-v2")
}

func (s *Store) archiveManifestDir() string {
	return filepath.Join(s.archiveRoot(), "manifests")
}

func (s *Store) archiveObjectDir() string {
	return filepath.Join(s.archiveRoot(), "objects")
}

func (s *Store) archiveTempDir() string {
	return filepath.Join(s.archiveRoot(), "tmp")
}

func validArchiveFilename(filename string) bool {
	if filename == "" || filepath.Base(filename) != filename || !strings.HasSuffix(filename, backupArchiveExtension) {
		return false
	}
	for _, char := range filename {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' {
			continue
		}
		return false
	}
	return true
}

func validObjectID(id string) bool {
	if id == "" || len(id) > 96 {
		return false
	}
	for _, char := range id {
		if (char >= 'a' && char <= 'f') || (char >= '0' && char <= '9') || char == '-' {
			continue
		}
		return false
	}
	return true
}

func backupScopeIsFull(scope ArchiveScope) bool {
	return scope.From == "" && scope.To == "" && scope.AllAccounts && scope.IncludeAttachments
}

func normalizeArchiveScope(ctx context.Context, database *sql.DB, scope ArchiveScope) (ArchiveScope, error) {
	scope.From = strings.TrimSpace(scope.From)
	scope.To = strings.TrimSpace(scope.To)
	if scope.From != "" {
		if _, err := backupDateBound(scope.From, false); err != nil {
			return ArchiveScope{}, fmt.Errorf("invalid backup start date: %w", err)
		}
	}
	if scope.To != "" {
		if _, err := backupDateBound(scope.To, true); err != nil {
			return ArchiveScope{}, fmt.Errorf("invalid backup end date: %w", err)
		}
	}
	if scope.From != "" && scope.To != "" {
		from, _ := backupDateBound(scope.From, false)
		to, _ := backupDateBound(scope.To, true)
		if !from.Before(to) {
			return ArchiveScope{}, errors.New("backup start date must not be after the end date")
		}
	}

	seen := make(map[string]bool)
	requested := make([]string, 0, len(scope.AccountIDs))
	for _, raw := range scope.AccountIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		requested = append(requested, id)
	}
	if len(requested) == 0 {
		rows, err := database.QueryContext(ctx, "SELECT id FROM accounts ORDER BY id")
		if err != nil {
			return ArchiveScope{}, fmt.Errorf("listing backup accounts: %w", err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return ArchiveScope{}, fmt.Errorf("scanning backup account: %w", err)
			}
			requested = append(requested, id)
		}
		closeErr := rows.Close()
		if err := rows.Err(); err != nil {
			return ArchiveScope{}, fmt.Errorf("listing backup accounts: %w", err)
		}
		if closeErr != nil {
			return ArchiveScope{}, closeErr
		}
		scope.AllAccounts = true
	} else {
		placeholders := strings.TrimRight(strings.Repeat("?,", len(requested)), ",")
		args := make([]any, len(requested))
		for index, id := range requested {
			args[index] = id
		}
		var count int
		if err := database.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM accounts WHERE id IN ("+placeholders+")", args...,
		).Scan(&count); err != nil {
			return ArchiveScope{}, fmt.Errorf("validating backup accounts: %w", err)
		}
		if count != len(requested) {
			return ArchiveScope{}, errors.New("one or more selected accounts no longer exist")
		}
	}
	sort.Strings(requested)
	scope.AccountIDs = requested
	return scope, nil
}

func (s *Store) NormalizeArchiveScope(ctx context.Context, scope ArchiveScope) (ArchiveScope, error) {
	return normalizeArchiveScope(ctx, s.db, scope)
}

func backupDateBound(value string, end bool) (time.Time, error) {
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		if end {
			return parsed.AddDate(0, 0, 1), nil
		}
		return parsed, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, errors.New("use YYYY-MM-DD or RFC3339")
	}
	if end {
		parsed = parsed.Add(time.Nanosecond)
	}
	return parsed.UTC(), nil
}

func (s *Store) CreateBackupArchive(ctx context.Context, options ArchiveCreateOptions) (BackupArchiveFile, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	return s.createBackupArchiveUnlocked(ctx, options)
}

func (s *Store) createBackupArchiveUnlocked(ctx context.Context, options ArchiveCreateOptions) (BackupArchiveFile, error) {
	scope, err := normalizeArchiveScope(ctx, s.db, options.Scope)
	if err != nil {
		return BackupArchiveFile{}, err
	}
	if err := os.MkdirAll(s.archiveManifestDir(), 0o700); err != nil {
		return BackupArchiveFile{}, fmt.Errorf("creating backup manifest directory: %w", err)
	}
	if err := os.MkdirAll(s.archiveObjectDir(), 0o700); err != nil {
		return BackupArchiveFile{}, fmt.Errorf("creating backup object directory: %w", err)
	}
	if err := os.MkdirAll(s.archiveTempDir(), 0o700); err != nil {
		return BackupArchiveFile{}, fmt.Errorf("creating backup temporary directory: %w", err)
	}

	snapshot, err := os.CreateTemp(s.archiveTempDir(), "snapshot-*.sqlite")
	if err != nil {
		return BackupArchiveFile{}, fmt.Errorf("reserving backup snapshot: %w", err)
	}
	snapshotPath := snapshot.Name()
	if err := snapshot.Close(); err != nil {
		_ = os.Remove(snapshotPath)
		return BackupArchiveFile{}, fmt.Errorf("reserving backup snapshot: %w", err)
	}
	_ = os.Remove(snapshotPath)
	defer os.Remove(snapshotPath)

	if err := s.snapshotPlaintextDatabase(ctx, snapshotPath); err != nil {
		return BackupArchiveFile{}, err
	}
	full := backupScopeIsFull(scope)
	if err := filterPlaintextSnapshot(ctx, snapshotPath, scope, full); err != nil {
		return BackupArchiveFile{}, fmt.Errorf("filtering backup snapshot: %w", err)
	}
	contents, err := inspectBackupSnapshot(ctx, snapshotPath, scope)
	if err != nil {
		return BackupArchiveFile{}, fmt.Errorf("inspecting backup snapshot: %w", err)
	}

	filename, err := s.reserveArchiveFilename(time.Now().UTC())
	if err != nil {
		return BackupArchiveFile{}, err
	}
	if options.Passphrase != "" && len(options.Passphrase) < 8 {
		return BackupArchiveFile{}, errors.New("backup passphrase must contain at least 8 characters")
	}
	kdf, err := newBackupKDF(options.Passphrase)
	if err != nil {
		return BackupArchiveFile{}, err
	}
	manifest := backupManifest{
		Format:      backupArchiveFormatVersion,
		Filename:    filename,
		CreatedAt:   time.Now().UTC(),
		Scope:       scope,
		Contents:    contents,
		Full:        full,
		Incremental: options.Incremental,
		Protected:   options.Passphrase != "",
		KDF:         kdf,
	}
	createdObjects := make([]string, 0)
	cleanupObjects := true
	defer func() {
		if cleanupObjects {
			for _, objectID := range createdObjects {
				_ = os.Remove(filepath.Join(s.archiveObjectDir(), objectID))
			}
		}
	}()

	file, err := os.Open(snapshotPath)
	if err != nil {
		return BackupArchiveFile{}, fmt.Errorf("opening backup snapshot: %w", err)
	}
	defer file.Close()
	overallHash := sha256.New()
	index := 0
	readBuffer := make([]byte, backupArchiveChunkSize)
	for {
		count, readErr := io.ReadFull(file, readBuffer)
		if readErr == io.EOF {
			break
		}
		if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			return BackupArchiveFile{}, fmt.Errorf("reading backup snapshot: %w", readErr)
		}
		if count == 0 {
			break
		}
		if ctx.Err() != nil {
			return BackupArchiveFile{}, ctx.Err()
		}
		plaintext := readBuffer[:count]
		_, _ = overallHash.Write(plaintext)
		chunkDigest := sha256.Sum256(plaintext)
		digestHex := hex.EncodeToString(chunkDigest[:])
		objectID := digestHex
		if !options.Incremental {
			suffix := make([]byte, 6)
			if _, err := rand.Read(suffix); err != nil {
				return BackupArchiveFile{}, fmt.Errorf("generating backup object ID: %w", err)
			}
			objectID = filename[:len(filename)-len(backupArchiveExtension)] + "-" + fmt.Sprintf("%06d-%s", index, hex.EncodeToString(suffix))
		}
		objectPath := filepath.Join(s.archiveObjectDir(), objectID)
		ref := backupObjectRef{ID: objectID, Size: int64(count), SHA256: digestHex, Index: index}
		if options.Incremental {
			if info, statErr := os.Stat(objectPath); statErr == nil && info.Mode().IsRegular() && info.Size() > 0 {
				ref.Stored = info.Size()
				ref.Reused = true
				manifest.SavedBytes += int64(count)
				manifest.Objects = append(manifest.Objects, ref)
				index++
				if readErr == io.ErrUnexpectedEOF {
					break
				}
				continue
			}
		}
		sealed, err := s.sealBackupObject(plaintext)
		if err != nil {
			return BackupArchiveFile{}, err
		}
		if err := writeExclusiveBackupObject(objectPath, sealed); err != nil {
			return BackupArchiveFile{}, err
		}
		createdObjects = append(createdObjects, objectID)
		ref.Stored = int64(len(sealed))
		manifest.StoredSize += ref.Stored
		manifest.Objects = append(manifest.Objects, ref)
		index++
		if readErr == io.ErrUnexpectedEOF {
			break
		}
	}
	info, err := file.Stat()
	if err != nil {
		return BackupArchiveFile{}, fmt.Errorf("reading backup snapshot size: %w", err)
	}
	manifest.DataSize = info.Size()
	manifest.Checksum = hex.EncodeToString(overallHash.Sum(nil))

	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return BackupArchiveFile{}, fmt.Errorf("encoding backup manifest: %w", err)
	}
	manifestPath := filepath.Join(s.archiveManifestDir(), filename)
	if err := writeAtomicBackupFile(manifestPath, encoded, 0o600); err != nil {
		return BackupArchiveFile{}, err
	}
	cleanupObjects = false
	return archiveFileFromManifest(manifest, manifestPath), nil
}

func (s *Store) reserveArchiveFilename(now time.Time) (string, error) {
	for range 16 {
		suffix := make([]byte, 6)
		if _, err := rand.Read(suffix); err != nil {
			return "", fmt.Errorf("generating backup filename: %w", err)
		}
		name := "openmailx-" + now.Format("20060102-150405.000") + "-" + hex.EncodeToString(suffix) + backupArchiveExtension
		if _, err := os.Stat(filepath.Join(s.archiveManifestDir(), name)); errors.Is(err, os.ErrNotExist) {
			return name, nil
		}
	}
	return "", errors.New("unable to reserve a unique backup filename")
}

func writeExclusiveBackupObject(path string, content []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("creating backup object: %w", err)
	}
	writeErr := func() error {
		if _, err := file.Write(content); err != nil {
			return err
		}
		return file.Sync()
	}()
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("writing backup object: %w", err)
	}
	return nil
}

func writeAtomicBackupFile(path string, content []byte, mode os.FileMode) error {
	directory := filepath.Dir(path)
	temp, err := os.CreateTemp(directory, ".backup-*")
	if err != nil {
		return fmt.Errorf("reserving backup metadata: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return fmt.Errorf("securing backup metadata: %w", err)
	}
	_, writeErr := temp.Write(content)
	closeErr := temp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("writing backup metadata: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("publishing backup metadata: %w", err)
	}
	return nil
}

func archiveFileFromManifest(manifest backupManifest, path string) BackupArchiveFile {
	return BackupArchiveFile{
		Filename:    manifest.Filename,
		Path:        path,
		Size:        manifest.DataSize,
		StoredSize:  manifest.StoredSize,
		SavedBytes:  manifest.SavedBytes,
		Checksum:    manifest.Checksum,
		CreatedAt:   manifest.CreatedAt,
		Verified:    false,
		Encrypted:   true,
		Protected:   manifest.Protected,
		Incremental: manifest.Incremental,
		Full:        manifest.Full,
		Scope:       manifest.Scope,
		Contents:    manifest.Contents,
	}
}

func (s *Store) sealBackupObject(plaintext []byte) ([]byte, error) {
	key, err := s.secretKey()
	if err != nil {
		return nil, fmt.Errorf("deriving backup encryption key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("creating backup cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("creating backup AEAD: %w", err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generating backup nonce: %w", err)
	}
	sealed := make([]byte, len(nonce), len(nonce)+len(plaintext)+aead.Overhead())
	copy(sealed, nonce)
	return aead.Seal(sealed, nonce, plaintext, backupChunkAAD), nil
}

func (s *Store) openBackupObject(sealed []byte) ([]byte, error) {
	key, err := s.secretKey()
	if err != nil {
		return nil, fmt.Errorf("deriving backup encryption key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("creating backup cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("creating backup AEAD: %w", err)
	}
	if len(sealed) < aead.NonceSize()+aead.Overhead() {
		return nil, errors.New("backup object is truncated")
	}
	nonce := sealed[:aead.NonceSize()]
	plaintext, err := aead.Open(nil, nonce, sealed[aead.NonceSize():], backupChunkAAD)
	if err != nil {
		return nil, errors.New("backup object could not be opened with this profile key")
	}
	return plaintext, nil
}

func newBackupKDF(passphrase string) (*backupKDF, error) {
	if passphrase == "" {
		return nil, nil
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generating backup key salt: %w", err)
	}
	config := &backupKDF{
		Algorithm: "argon2id",
		Salt:      salt,
		Time:      2,
		Memory:    64 * 1024,
		Threads:   2,
		KeyLength: 32,
	}
	key := deriveBackupPassphrase(passphrase, config)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(backupPassphraseVerifier)
	config.Verifier = mac.Sum(nil)
	return config, nil
}

func deriveBackupPassphrase(passphrase string, config *backupKDF) []byte {
	return argon2.IDKey([]byte(passphrase), config.Salt, config.Time, config.Memory, config.Threads, config.KeyLength)
}

func validateBackupKDF(config *backupKDF) error {
	if config == nil || config.Algorithm != "argon2id" || len(config.Salt) < 8 ||
		config.Time < 1 || config.Time > 10 || config.Memory < 8*1024 || config.Memory > 256*1024 ||
		config.Threads < 1 || config.Threads > 8 || config.KeyLength != 32 {
		return errors.New("unsupported backup encryption parameters")
	}
	return nil
}

func verifyBackupPassphrase(passphrase string, config *backupKDF, verifier []byte) error {
	if err := validateBackupKDF(config); err != nil {
		return err
	}
	if passphrase == "" {
		return errors.New("this backup requires its encryption passphrase")
	}
	key := deriveBackupPassphrase(passphrase, config)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(backupPassphraseVerifier)
	if !hmac.Equal(mac.Sum(nil), verifier) {
		return errors.New("the backup encryption passphrase is incorrect")
	}
	return nil
}

func backupDateCondition(column string) string {
	return "julianday(" + column + ") >= julianday(?) AND julianday(" + column + ") < julianday(?)"
}

func filterPlaintextSnapshot(ctx context.Context, path string, scope ArchiveScope, full bool) error {
	dsn, err := plaintextBackupDSN(path)
	if err != nil {
		return err
	}
	database, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return fmt.Errorf("opening backup snapshot: %w", err)
	}
	defer database.Close()
	if err := database.PingContext(ctx); err != nil {
		return fmt.Errorf("opening backup snapshot: %w", err)
	}
	if _, err := database.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		return err
	}

	if len(scope.AccountIDs) > 0 {
		placeholders := strings.TrimRight(strings.Repeat("?,", len(scope.AccountIDs)), ",")
		args := make([]any, len(scope.AccountIDs))
		for index, id := range scope.AccountIDs {
			args[index] = id
		}
		if _, err := database.ExecContext(ctx,
			"DELETE FROM accounts WHERE id NOT IN ("+placeholders+")", args...,
		); err != nil {
			return fmt.Errorf("removing unselected backup accounts: %w", err)
		}
	}

	if scope.From != "" || scope.To != "" {
		from := "0001-01-01T00:00:00Z"
		to := "9999-12-31T23:59:59Z"
		if scope.From != "" {
			bound, _ := backupDateBound(scope.From, false)
			from = bound.UTC().Format(time.RFC3339Nano)
		}
		if scope.To != "" {
			bound, _ := backupDateBound(scope.To, true)
			to = bound.UTC().Format(time.RFC3339Nano)
		}
		rangedTables := []struct {
			table  string
			column string
		}{
			{table: "messages", column: "received_at"},
			{table: "events", column: "starts_at"},
			{table: "calendar_subscription_events", column: "starts_at"},
			{table: "contacts", column: "content_at"},
			{table: "tasks", column: "content_at"},
			{table: "outbox", column: "created_at"},
		}
		for _, item := range rangedTables {
			query := "DELETE FROM " + quoteIdentifier(item.table) + " WHERE NOT (" + backupDateCondition(quoteIdentifier(item.column)) + ")"
			if _, err := database.ExecContext(ctx, query, from, to); err != nil {
				return fmt.Errorf("filtering %s by date: %w", item.table, err)
			}
		}
		if _, err := database.ExecContext(ctx, `DELETE FROM threads
			WHERE NOT (`+backupDateCondition("content_at")+`)
			AND NOT EXISTS (SELECT 1 FROM messages WHERE messages.thread_id = threads.id)`, from, to); err != nil {
			return fmt.Errorf("filtering threads by date: %w", err)
		}
	}

	if _, err := database.ExecContext(ctx, "UPDATE account_connections SET credential_cipher = X''"); err != nil {
		return fmt.Errorf("removing reusable account credentials from backup: %w", err)
	}
	// These envelopes are sealed with the source profile key. Keeping their
	// ciphertext would produce settings that cannot be opened after restoring
	// into another workspace, so portable backups deliberately omit them.
	for _, statement := range []string{
		"UPDATE backup_schedules SET enabled = 0, passphrase_cipher = X'', next_run_at = ''",
		"DELETE FROM ai_assistant_configs",
		"DELETE FROM translation_configs",
		"DELETE FROM translation_results",
		"DELETE FROM notification_channels",
		"DELETE FROM approvals",
	} {
		if _, err := database.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("removing profile-bound secrets from backup: %w", err)
		}
	}
	if !scope.IncludeAttachments {
		if _, err := database.ExecContext(ctx, "DELETE FROM mail_attachments"); err != nil {
			return fmt.Errorf("excluding mail attachments: %w", err)
		}
		if _, err := database.ExecContext(ctx, "DELETE FROM outbox_attachments"); err != nil {
			return fmt.Errorf("excluding outbox attachments: %w", err)
		}
		if _, err := database.ExecContext(ctx, "UPDATE messages SET attachments = '[]'"); err != nil {
			return fmt.Errorf("clearing message attachment metadata: %w", err)
		}
		if _, err := database.ExecContext(ctx, "UPDATE threads SET has_attachments = 0"); err != nil {
			return fmt.Errorf("clearing thread attachment flags: %w", err)
		}
	}

	if !full {
		if err := clearNonDomainTables(ctx, database); err != nil {
			return err
		}
	}
	if _, err := database.ExecContext(ctx, "PRAGMA optimize"); err != nil {
		return err
	}
	return nil
}

var backupDomainTables = map[string]bool{
	"accounts": true, "folders": true, "threads": true, "thread_trash_state": true, "messages": true,
	"mail_attachments": true, "account_connections": true, "pop3_messages": true, "mailbox_folders": true,
	"message_identities": true, "message_remote": true, "mail_deletions": true, "mail_deletion_identities": true,
	"mail_deletion_refs": true, "mail_operations": true, "calendars": true, "events": true,
	"calendar_subscriptions": true, "calendar_subscription_events": true, "address_books": true, "contacts": true,
	"task_lists": true, "tasks": true, "outbox": true, "outbox_attachments": true, "attachment_downloads": true,
}

func clearNonDomainTables(ctx context.Context, database *sql.DB) error {
	rows, err := database.QueryContext(ctx, `SELECT name FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT IN ('schema_version', 'backup_schedules')`)
	if err != nil {
		return fmt.Errorf("listing backup tables: %w", err)
	}
	tables := make([]string, 0)
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			rows.Close()
			return fmt.Errorf("scanning backup tables: %w", err)
		}
		if !backupDomainTables[table] {
			tables = append(tables, table)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, table := range tables {
		if _, err := database.ExecContext(ctx, "DELETE FROM "+quoteIdentifier(table)); err != nil {
			return fmt.Errorf("clearing non-domain backup table %s: %w", table, err)
		}
	}
	return nil
}

func inspectBackupSnapshot(ctx context.Context, path string, scope ArchiveScope) (ArchiveContents, error) {
	dsn, err := plaintextBackupDSN(path)
	if err != nil {
		return ArchiveContents{}, err
	}
	database, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return ArchiveContents{}, err
	}
	defer database.Close()
	contents := ArchiveContents{}
	queries := []struct {
		query  string
		target *int
	}{
		{query: "SELECT COUNT(*) FROM accounts", target: &contents.Accounts},
		{query: "SELECT COUNT(*) FROM messages", target: &contents.Messages},
		{query: "SELECT COUNT(*) FROM mail_attachments", target: &contents.Attachments},
		{query: "SELECT COUNT(*) FROM events", target: &contents.Events},
		{query: "SELECT COUNT(*) FROM contacts", target: &contents.Contacts},
		{query: "SELECT COUNT(*) FROM tasks", target: &contents.Tasks},
	}
	for _, item := range queries {
		if err := database.QueryRowContext(ctx, item.query).Scan(item.target); err != nil {
			return ArchiveContents{}, err
		}
	}
	var integrity string
	if err := database.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return ArchiveContents{}, err
	}
	if !strings.EqualFold(integrity, "ok") {
		return ArchiveContents{}, fmt.Errorf("backup snapshot failed integrity check: %s", integrity)
	}
	return contents, nil
}

func plaintextBackupDSN(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving backup path: %w", err)
	}
	location := &url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}
	if runtime.GOOS == "windows" {
		location.Path = "/" + strings.ReplaceAll(absolute, `\`, "/")
	}
	query := location.Query()
	query.Set("_foreign_keys", "1")
	query.Set("_busy_timeout", "5000")
	query.Set("_journal_mode", "DELETE")
	location.RawQuery = query.Encode()
	return location.String(), nil
}

func (s *Store) snapshotPlaintextDatabase(ctx context.Context, destination string) error {
	_ = os.Remove(destination)
	absolute, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	sourceConn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("reserving source connection: %w", err)
	}
	defer sourceConn.Close()

	if _, err := sourceConn.ExecContext(ctx, "ATTACH DATABASE ? AS backup_plaintext KEY ''", absolute); err != nil {
		_ = os.Remove(destination)
		return fmt.Errorf("attaching plaintext backup snapshot: %w", err)
	}
	if _, err := sourceConn.ExecContext(ctx, "SELECT sqlcipher_export('backup_plaintext')"); err != nil {
		_, _ = sourceConn.ExecContext(context.Background(), "DETACH DATABASE backup_plaintext")
		_ = os.Remove(destination)
		return fmt.Errorf("exporting plaintext backup snapshot: %w", err)
	}
	if _, err := sourceConn.ExecContext(ctx, "DETACH DATABASE backup_plaintext"); err != nil {
		_ = os.Remove(destination)
		return fmt.Errorf("closing plaintext backup snapshot: %w", err)
	}
	return nil
}

func (s *Store) ListBackupArchives() ([]BackupArchiveFile, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	entries, err := os.ReadDir(s.archiveManifestDir())
	if errors.Is(err, os.ErrNotExist) {
		return []BackupArchiveFile{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing backup manifests: %w", err)
	}
	result := make([]BackupArchiveFile, 0, len(entries))
	for _, entry := range entries {
		filename := entry.Name()
		if entry.IsDir() || !validArchiveFilename(filename) {
			continue
		}
		manifest, path, err := s.readBackupManifest(filename)
		if err != nil {
			continue
		}
		result = append(result, archiveFileFromManifest(manifest, path))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	return result, nil
}

func (s *Store) readBackupManifest(filename string) (backupManifest, string, error) {
	if !validArchiveFilename(filename) {
		return backupManifest{}, "", errors.New("invalid backup filename")
	}
	path := filepath.Join(s.archiveManifestDir(), filename)
	encoded, err := os.ReadFile(path)
	if err != nil {
		return backupManifest{}, "", fmt.Errorf("reading backup manifest: %w", err)
	}
	if len(encoded) > 16<<20 {
		return backupManifest{}, "", errors.New("backup manifest is too large")
	}
	var manifest backupManifest
	if err := json.Unmarshal(encoded, &manifest); err != nil {
		return backupManifest{}, "", fmt.Errorf("decoding backup manifest: %w", err)
	}
	if manifest.Format != backupArchiveFormatVersion || manifest.Filename != filename ||
		len(manifest.Objects) == 0 || manifest.Checksum == "" {
		return backupManifest{}, "", errors.New("unsupported or incomplete backup manifest")
	}
	var total int64
	for index, object := range manifest.Objects {
		if object.Index != index || object.Size <= 0 || len(object.SHA256) != 64 || !validObjectID(object.ID) {
			return backupManifest{}, "", errors.New("backup manifest contains an invalid object reference")
		}
		total += object.Size
	}
	if total != manifest.DataSize {
		return backupManifest{}, "", errors.New("backup manifest object sizes do not match the snapshot")
	}
	return manifest, path, nil
}

func (s *Store) materializeBackupArchive(ctx context.Context, filename, destination string) (backupManifest, error) {
	manifest, _, err := s.readBackupManifest(filename)
	if err != nil {
		return backupManifest{}, err
	}
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return backupManifest{}, fmt.Errorf("creating materialized backup: %w", err)
	}
	overallHash := sha256.New()
	writer := io.MultiWriter(file, overallHash)
	for _, object := range manifest.Objects {
		if ctx.Err() != nil {
			_ = file.Close()
			_ = os.Remove(destination)
			return backupManifest{}, ctx.Err()
		}
		sealed, err := os.ReadFile(filepath.Join(s.archiveObjectDir(), object.ID))
		if err != nil {
			_ = file.Close()
			_ = os.Remove(destination)
			return backupManifest{}, fmt.Errorf("reading backup object %d: %w", object.Index, err)
		}
		plaintext, err := s.openBackupObject(sealed)
		if err != nil {
			_ = file.Close()
			_ = os.Remove(destination)
			return backupManifest{}, err
		}
		digest := sha256.Sum256(plaintext)
		if int64(len(plaintext)) != object.Size || hex.EncodeToString(digest[:]) != object.SHA256 {
			_ = file.Close()
			_ = os.Remove(destination)
			return backupManifest{}, fmt.Errorf("backup object %d failed its checksum", object.Index)
		}
		if _, err := writer.Write(plaintext); err != nil {
			_ = file.Close()
			_ = os.Remove(destination)
			return backupManifest{}, fmt.Errorf("materializing backup snapshot: %w", err)
		}
	}
	closeErr := file.Close()
	if closeErr != nil {
		_ = os.Remove(destination)
		return backupManifest{}, closeErr
	}
	if hex.EncodeToString(overallHash.Sum(nil)) != manifest.Checksum {
		_ = os.Remove(destination)
		return backupManifest{}, errors.New("backup snapshot failed its overall checksum")
	}
	return manifest, nil
}

func (s *Store) VerifyBackupArchive(ctx context.Context, filename string) error {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	if err := os.MkdirAll(s.archiveTempDir(), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(s.archiveTempDir(), "verify-*.sqlite")
	if err != nil {
		return fmt.Errorf("reserving backup verification file: %w", err)
	}
	path := temp.Name()
	_ = temp.Close()
	defer os.Remove(path)
	manifest, err := s.materializeBackupArchive(ctx, filename, path)
	if err != nil {
		return err
	}
	if err := validatePlaintextBackup(ctx, path); err != nil {
		return err
	}
	if manifest.Protected {
		if err := validateBackupKDF(manifest.KDF); err != nil || len(manifest.KDF.Verifier) == 0 {
			return errors.New("backup encryption metadata is invalid")
		}
	}
	return nil
}

func (s *Store) DeleteBackupArchive(ctx context.Context, filename string) error {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	if !validArchiveFilename(filename) {
		return errors.New("invalid backup filename")
	}
	path := filepath.Join(s.archiveManifestDir(), filename)
	if err := os.Remove(path); err != nil {
		return err
	}
	return s.collectUnreferencedBackupObjects(ctx)
}

func (s *Store) collectUnreferencedBackupObjects(ctx context.Context) error {
	entries, err := os.ReadDir(s.archiveManifestDir())
	if err != nil {
		return fmt.Errorf("listing backup manifests: %w", err)
	}
	referenced := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() || !validArchiveFilename(entry.Name()) {
			continue
		}
		manifest, _, err := s.readBackupManifest(entry.Name())
		if err != nil {
			continue
		}
		for _, object := range manifest.Objects {
			referenced[object.ID] = true
		}
	}
	objects, err := os.ReadDir(s.archiveObjectDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("listing backup objects: %w", err)
	}
	for _, entry := range objects {
		if entry.IsDir() || referenced[entry.Name()] {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if err := os.Remove(filepath.Join(s.archiveObjectDir(), entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("removing unreferenced backup object: %w", err)
		}
	}
	return nil
}

func (s *Store) ArchiveManifestPath(filename string) (string, error) {
	if !validArchiveFilename(filename) {
		return "", errors.New("invalid backup filename")
	}
	path := filepath.Join(s.archiveManifestDir(), filename)
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	return path, nil
}

func validatePlaintextBackup(ctx context.Context, path string) error {
	dsn, err := plaintextBackupDSN(path)
	if err != nil {
		return err
	}
	database, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return err
	}
	defer database.Close()
	if err := database.PingContext(ctx); err != nil {
		return fmt.Errorf("opening restored snapshot: %w", err)
	}
	var integrity string
	if err := database.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return err
	}
	if !strings.EqualFold(integrity, "ok") {
		return fmt.Errorf("restored snapshot failed integrity check: %s", integrity)
	}
	return validateBackupSchema(ctx, database)
}

func validateBackupSchema(ctx context.Context, source *sql.DB) error {
	var version int
	if err := source.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_version").Scan(&version); err != nil {
		return fmt.Errorf("reading backup schema version: %w", err)
	}
	if version != currentSchemaVersion {
		return fmt.Errorf("backup schema version %d is not compatible with this version (%d)", version, currentSchemaVersion)
	}
	var unsafeObjects int
	if err := source.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master
		WHERE type IN ('trigger', 'view')`).Scan(&unsafeObjects); err != nil {
		return err
	}
	if unsafeObjects != 0 {
		return errors.New("backup contains unsupported database triggers or views")
	}
	sourceTables, err := tableColumnSignature(ctx, source)
	if err != nil {
		return err
	}
	if len(sourceTables) == 0 {
		return errors.New("backup does not contain application tables")
	}
	return nil
}

func tableColumnSignature(ctx context.Context, database *sql.DB) (map[string]string, error) {
	rows, err := database.QueryContext(ctx, `SELECT name FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_version' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		tables = append(tables, name)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	result := make(map[string]string, len(tables))
	for _, table := range tables {
		columns, err := database.QueryContext(ctx, "PRAGMA table_info("+quoteIdentifier(table)+")")
		if err != nil {
			return nil, err
		}
		var parts []string
		for columns.Next() {
			var cid, notNull, primaryKey int
			var name, columnType string
			var defaultValue sql.NullString
			if err := columns.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
				columns.Close()
				return nil, err
			}
			parts = append(parts, fmt.Sprintf("%d:%s:%s:%d:%d:%v", cid, name, strings.ToUpper(columnType), notNull, primaryKey, defaultValue))
		}
		if err := columns.Close(); err != nil {
			return nil, err
		}
		result[table] = strings.Join(parts, "|")
	}
	return result, nil
}

func quoteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

type RestoreArchiveResult struct {
	SafetyBackup BackupArchiveFile
	Scope        ArchiveScope
	Full         bool
}

func (s *Store) RestoreBackupArchive(ctx context.Context, filename, passphrase string) (RestoreArchiveResult, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	if !validArchiveFilename(filename) {
		return RestoreArchiveResult{}, errors.New("invalid backup filename")
	}
	manifest, _, err := s.readBackupManifest(filename)
	if err != nil {
		return RestoreArchiveResult{}, err
	}
	if manifest.Protected {
		if err := verifyBackupPassphrase(passphrase, manifest.KDF, manifest.KDF.Verifier); err != nil {
			return RestoreArchiveResult{}, err
		}
	}
	if err := os.MkdirAll(s.archiveTempDir(), 0o700); err != nil {
		return RestoreArchiveResult{}, err
	}
	temp, err := os.CreateTemp(s.archiveTempDir(), "restore-*.sqlite")
	if err != nil {
		return RestoreArchiveResult{}, fmt.Errorf("reserving restore snapshot: %w", err)
	}
	snapshotPath := temp.Name()
	_ = temp.Close()
	defer os.Remove(snapshotPath)
	if _, err := s.materializeBackupArchive(ctx, filename, snapshotPath); err != nil {
		return RestoreArchiveResult{}, err
	}
	safety, err := s.createBackupArchiveUnlocked(ctx, ArchiveCreateOptions{
		Scope:       ArchiveScope{AllAccounts: true, IncludeAttachments: true},
		Incremental: false,
	})
	if err != nil {
		return RestoreArchiveResult{}, fmt.Errorf("creating safety backup: %w", err)
	}
	if err := s.applyPlaintextSnapshot(ctx, snapshotPath, manifest.Scope, manifest.Full); err != nil {
		return RestoreArchiveResult{}, err
	}
	return RestoreArchiveResult{SafetyBackup: safety, Scope: manifest.Scope, Full: manifest.Full}, nil
}

func (s *Store) ExportBackupArchive(ctx context.Context, filename, passphrase string, writer io.Writer) error {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	if !validArchiveFilename(filename) {
		return errors.New("invalid backup filename")
	}
	manifest, _, err := s.readBackupManifest(filename)
	if err != nil {
		return err
	}
	if manifest.Protected {
		if err := verifyBackupPassphrase(passphrase, manifest.KDF, manifest.KDF.Verifier); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(s.archiveTempDir(), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(s.archiveTempDir(), "export-*.sqlite")
	if err != nil {
		return fmt.Errorf("reserving export snapshot: %w", err)
	}
	path := temp.Name()
	_ = temp.Close()
	defer os.Remove(path)
	if _, err := s.materializeBackupArchive(ctx, filename, path); err != nil {
		return err
	}
	header := portableBackupHeader{
		Format:      backupArchiveFormatVersion,
		CreatedAt:   manifest.CreatedAt,
		Scope:       manifest.Scope,
		Contents:    manifest.Contents,
		Full:        manifest.Full,
		Protected:   manifest.Protected,
		PayloadSize: manifest.DataSize,
		SHA256:      manifest.Checksum,
	}
	var key []byte
	if manifest.Protected {
		header.KDF, err = newBackupKDF(passphrase)
		if err != nil {
			return err
		}
		header.KDF.Verifier = nil
		key = deriveBackupPassphrase(passphrase, header.KDF)
	}
	encodedHeader, err := json.Marshal(header)
	if err != nil {
		return err
	}
	if len(encodedHeader) > backupMaximumHeaderBytes {
		return errors.New("portable backup header is too large")
	}
	if _, err := writer.Write(backupArchiveMagic[:]); err != nil {
		return err
	}
	var lengthBytes [4]byte
	binary.BigEndian.PutUint32(lengthBytes[:], uint32(len(encodedHeader)))
	if _, err := writer.Write(lengthBytes[:]); err != nil {
		return err
	}
	if _, err := writer.Write(encodedHeader); err != nil {
		return err
	}
	source, err := os.Open(path)
	if err != nil {
		return err
	}
	defer source.Close()
	if !header.Protected {
		_, err := io.Copy(writer, source)
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	headerDigest := sha256.Sum256(encodedHeader)
	buffer := make([]byte, backupStreamChunkSize)
	var counter uint64
	for {
		count, readErr := io.ReadFull(source, buffer)
		if readErr == io.EOF {
			break
		}
		if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			return readErr
		}
		nonce := portableFrameNonce(header.KDF.Salt, counter)
		aad := portableFrameAAD(headerDigest[:], counter)
		sealed := aead.Seal(nil, nonce, buffer[:count], aad)
		var frameLength [4]byte
		binary.BigEndian.PutUint32(frameLength[:], uint32(len(sealed)))
		if _, err := writer.Write(frameLength[:]); err != nil {
			return err
		}
		if _, err := writer.Write(sealed); err != nil {
			return err
		}
		counter++
		if readErr == io.ErrUnexpectedEOF {
			break
		}
	}
	return nil
}

func portableFrameAAD(headerDigest []byte, counter uint64) []byte {
	aad := make([]byte, 0, len(headerDigest)+12)
	aad = append(aad, headerDigest...)
	var encoded [8]byte
	binary.BigEndian.PutUint64(encoded[:], counter)
	return append(aad, encoded[:]...)
}

func (s *Store) RestoreUploadedBackup(ctx context.Context, input io.Reader, passphrase string) (RestoreArchiveResult, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	if err := os.MkdirAll(s.archiveTempDir(), 0o700); err != nil {
		return RestoreArchiveResult{}, err
	}
	temp, err := os.CreateTemp(s.archiveTempDir(), "upload-*.sqlite")
	if err != nil {
		return RestoreArchiveResult{}, fmt.Errorf("reserving uploaded backup: %w", err)
	}
	path := temp.Name()
	_ = temp.Close()
	defer os.Remove(path)
	header, err := readPortableBackup(input, path, passphrase)
	if err != nil {
		return RestoreArchiveResult{}, err
	}
	if err := validatePlaintextBackup(ctx, path); err != nil {
		return RestoreArchiveResult{}, fmt.Errorf("validating uploaded backup: %w", err)
	}
	safety, err := s.createBackupArchiveUnlocked(ctx, ArchiveCreateOptions{
		Scope:       ArchiveScope{AllAccounts: true, IncludeAttachments: true},
		Incremental: false,
	})
	if err != nil {
		return RestoreArchiveResult{}, fmt.Errorf("creating safety backup: %w", err)
	}
	if err := s.applyPlaintextSnapshot(ctx, path, header.Scope, header.Full); err != nil {
		return RestoreArchiveResult{}, err
	}
	return RestoreArchiveResult{SafetyBackup: safety, Scope: header.Scope, Full: header.Full}, nil
}

func readPortableBackup(input io.Reader, destination, passphrase string) (portableBackupHeader, error) {
	var magic [8]byte
	if _, err := io.ReadFull(input, magic[:]); err != nil {
		return portableBackupHeader{}, errors.New("the selected file is not an OpenMailX backup")
	}
	if !bytes.Equal(magic[:], backupArchiveMagic[:]) {
		return portableBackupHeader{}, errors.New("the selected file is not a supported OpenMailX backup")
	}
	var lengthBytes [4]byte
	if _, err := io.ReadFull(input, lengthBytes[:]); err != nil {
		return portableBackupHeader{}, errors.New("the backup header is truncated")
	}
	headerLength := binary.BigEndian.Uint32(lengthBytes[:])
	if headerLength == 0 || headerLength > backupMaximumHeaderBytes {
		return portableBackupHeader{}, errors.New("the backup header is invalid")
	}
	encodedHeader := make([]byte, headerLength)
	if _, err := io.ReadFull(input, encodedHeader); err != nil {
		return portableBackupHeader{}, errors.New("the backup header is truncated")
	}
	var header portableBackupHeader
	if err := json.Unmarshal(encodedHeader, &header); err != nil {
		return portableBackupHeader{}, errors.New("the backup header is invalid")
	}
	if header.Format != backupArchiveFormatVersion || header.PayloadSize < 0 || header.PayloadSize > backupMaximumPayloadBytes ||
		len(header.SHA256) != 64 {
		return portableBackupHeader{}, errors.New("the backup uses an unsupported format")
	}
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return portableBackupHeader{}, fmt.Errorf("creating restored snapshot: %w", err)
	}
	hash := sha256.New()
	output := io.MultiWriter(file, hash)
	var written int64
	if !header.Protected {
		written, err = io.CopyN(output, input, header.PayloadSize)
		if err != nil && !errors.Is(err, io.EOF) {
			_ = file.Close()
			return portableBackupHeader{}, fmt.Errorf("reading backup payload: %w", err)
		}
	} else {
		if err := validateBackupKDF(header.KDF); err != nil {
			_ = file.Close()
			return portableBackupHeader{}, err
		}
		if passphrase == "" {
			_ = file.Close()
			return portableBackupHeader{}, errors.New("this backup requires its encryption passphrase")
		}
		key := deriveBackupPassphrase(passphrase, header.KDF)
		block, err := aes.NewCipher(key)
		if err != nil {
			_ = file.Close()
			return portableBackupHeader{}, err
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			_ = file.Close()
			return portableBackupHeader{}, err
		}
		headerDigest := sha256.Sum256(encodedHeader)
		var counter uint64
		for written < header.PayloadSize {
			var frameLength [4]byte
			if _, err := io.ReadFull(input, frameLength[:]); err != nil {
				_ = file.Close()
				return portableBackupHeader{}, errors.New("the encrypted backup payload is truncated")
			}
			size := binary.BigEndian.Uint32(frameLength[:])
			if size == 0 || size > backupStreamChunkSize+uint32(aead.Overhead()) {
				_ = file.Close()
				return portableBackupHeader{}, errors.New("the encrypted backup payload is invalid")
			}
			frame := make([]byte, size)
			if _, err := io.ReadFull(input, frame); err != nil {
				_ = file.Close()
				return portableBackupHeader{}, errors.New("the encrypted backup payload is truncated")
			}
			plaintext, err := aead.Open(nil, portableFrameNonce(header.KDF.Salt, counter), frame, portableFrameAAD(headerDigest[:], counter))
			if err != nil {
				_ = file.Close()
				_ = os.Remove(destination)
				return portableBackupHeader{}, errors.New("the backup encryption passphrase is incorrect or the file is damaged")
			}
			if _, err := output.Write(plaintext); err != nil {
				_ = file.Close()
				return portableBackupHeader{}, err
			}
			written += int64(len(plaintext))
			counter++
			if written > header.PayloadSize {
				_ = file.Close()
				return portableBackupHeader{}, errors.New("the backup payload is larger than declared")
			}
		}
	}
	closeErr := file.Close()
	if closeErr != nil {
		return portableBackupHeader{}, closeErr
	}
	if written != header.PayloadSize {
		_ = os.Remove(destination)
		return portableBackupHeader{}, errors.New("the backup payload is incomplete")
	}
	if hex.EncodeToString(hash.Sum(nil)) != header.SHA256 {
		_ = os.Remove(destination)
		return portableBackupHeader{}, errors.New("the backup payload failed its checksum")
	}
	return header, nil
}

func portableFrameNonce(headerDigest []byte, counter uint64) []byte {
	nonce := make([]byte, 12)
	copy(nonce[:4], headerDigest[:4])
	binary.BigEndian.PutUint64(nonce[4:], counter)
	return nonce
}

func (s *Store) applyPlaintextSnapshot(ctx context.Context, snapshotPath string, scope ArchiveScope, full bool) error {
	if err := validatePlaintextBackup(ctx, snapshotPath); err != nil {
		return err
	}
	dsn, err := plaintextBackupDSN(snapshotPath)
	if err != nil {
		return err
	}
	sourceDB, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return err
	}
	sourceSignature, sourceErr := tableColumnSignature(ctx, sourceDB)
	_ = sourceDB.Close()
	if sourceErr != nil {
		return sourceErr
	}
	currentSignature, err := tableColumnSignature(ctx, s.db)
	if err != nil {
		return err
	}
	if !maps.Equal(sourceSignature, currentSignature) {
		return errors.New("backup database schema does not match this OpenMailX version")
	}
	if full {
		return s.replaceDatabaseFromPlaintext(ctx, snapshotPath)
	}
	return s.mergePlaintextSnapshot(ctx, snapshotPath, scope)
}

func (s *Store) replaceDatabaseFromPlaintext(ctx context.Context, snapshotPath string) error {
	credentials, err := s.backupAccountCredentials(ctx)
	if err != nil {
		return err
	}
	encryptedTemp, err := os.CreateTemp(s.archiveTempDir(), "restore-encrypted-*.sqlite")
	if err != nil {
		return fmt.Errorf("reserving encrypted restore snapshot: %w", err)
	}
	encryptedPath := encryptedTemp.Name()
	_ = encryptedTemp.Close()
	_ = os.Remove(encryptedPath)
	defer os.Remove(encryptedPath)
	dsn, err := plaintextBackupDSN(snapshotPath)
	if err != nil {
		return err
	}
	sourceDB, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return fmt.Errorf("opening restore source: %w", err)
	}
	sourceConn, err := sourceDB.Conn(ctx)
	if err != nil {
		_ = sourceDB.Close()
		return fmt.Errorf("reserving restore source: %w", err)
	}
	attachStatement := fmt.Sprintf("ATTACH DATABASE ? AS encrypted_restore KEY \"x'%s'\"", s.keyHex)
	if _, err := sourceConn.ExecContext(ctx, attachStatement, encryptedPath); err != nil {
		_ = sourceConn.Close()
		_ = sourceDB.Close()
		return fmt.Errorf("attaching encrypted restore snapshot: %w", err)
	}
	if _, err := sourceConn.ExecContext(ctx, "SELECT sqlcipher_export('encrypted_restore')"); err != nil {
		_, _ = sourceConn.ExecContext(context.Background(), "DETACH DATABASE encrypted_restore")
		_ = sourceConn.Close()
		_ = sourceDB.Close()
		return fmt.Errorf("encrypting restore snapshot: %w", err)
	}
	if _, err := sourceConn.ExecContext(ctx, "DETACH DATABASE encrypted_restore"); err != nil {
		_ = sourceConn.Close()
		_ = sourceDB.Close()
		return fmt.Errorf("closing encrypted restore snapshot: %w", err)
	}
	if err := sourceConn.Close(); err != nil {
		_ = sourceDB.Close()
		return err
	}
	if err := sourceDB.Close(); err != nil {
		return err
	}

	encryptedDSN, err := encryptedDSN(encryptedPath, s.keyHex)
	if err != nil {
		return err
	}
	restoreSource, err := sql.Open(s.driver, encryptedDSN)
	if err != nil {
		return fmt.Errorf("opening encrypted restore snapshot: %w", err)
	}
	defer restoreSource.Close()
	sourceConn, err = restoreSource.Conn(ctx)
	if err != nil {
		return fmt.Errorf("reserving encrypted restore source: %w", err)
	}
	defer sourceConn.Close()
	liveConn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("reserving live database: %w", err)
	}
	defer liveConn.Close()
	if _, err := liveConn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer liveConn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON")

	var restoreErr error
	err = liveConn.Raw(func(liveRaw any) error {
		return sourceConn.Raw(func(sourceRaw any) error {
			liveSQLite, ok := liveRaw.(*sqlite3.SQLiteConn)
			if !ok {
				return errors.New("restore destination is not SQLite")
			}
			sourceSQLite, ok := sourceRaw.(*sqlite3.SQLiteConn)
			if !ok {
				return errors.New("restore source is not SQLite")
			}
			copyHandle, err := liveSQLite.Backup("main", sourceSQLite, "main")
			if err != nil {
				return fmt.Errorf("starting restore: %w", err)
			}
			defer func() {
				if finishErr := copyHandle.Finish(); finishErr != nil && restoreErr == nil {
					restoreErr = finishErr
				}
			}()
			for {
				done, stepErr := copyHandle.Step(256)
				if stepErr != nil {
					return fmt.Errorf("restoring database pages: %w", stepErr)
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
		return err
	}
	if err := s.restoreAccountCredentials(ctx, credentials); err != nil {
		return err
	}
	return s.migrate(ctx)
}

func (s *Store) backupAccountCredentials(ctx context.Context) (map[string][]byte, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT account_id, credential_cipher FROM account_connections WHERE length(credential_cipher) > 0")
	if err != nil {
		return nil, fmt.Errorf("reading current account credentials: %w", err)
	}
	defer rows.Close()
	result := make(map[string][]byte)
	for rows.Next() {
		var accountID string
		var credential []byte
		if err := rows.Scan(&accountID, &credential); err != nil {
			return nil, err
		}
		result[accountID] = credential
	}
	return result, rows.Err()
}

func (s *Store) restoreAccountCredentials(ctx context.Context, credentials map[string][]byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for accountID, credential := range credentials {
		if _, err := tx.ExecContext(ctx, `UPDATE account_connections
			SET credential_cipher = ?, enabled = 1, sync_state = 'idle', last_sync_error = ''
			WHERE account_id = ?`, credential, accountID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE account_connections
		SET enabled = 0, sync_state = 'idle', last_sync_error = 'Re-authenticate this account after restoring it into another workspace.'
		WHERE length(credential_cipher) = 0`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) mergePlaintextSnapshot(ctx context.Context, snapshotPath string, scope ArchiveScope) error {
	attachPath, err := filepath.Abs(snapshotPath)
	if err != nil {
		return err
	}
	credentials, err := s.backupAccountCredentials(ctx)
	if err != nil {
		return err
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON")
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS restored KEY ''", attachPath); err != nil {
		return fmt.Errorf("attaching restore snapshot: %w", err)
	}
	defer conn.ExecContext(context.Background(), "DETACH DATABASE restored")

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	accountIDs, err := sourceAccountIDs(ctx, tx)
	if err != nil {
		return err
	}
	if len(accountIDs) == 0 {
		return tx.Commit()
	}
	dateLimited := scope.From != "" || scope.To != ""
	if dateLimited {
		if err := mergeDateLimitedSnapshot(ctx, tx, accountIDs, scope); err != nil {
			return err
		}
	} else {
		if err := replaceSelectedAccountsSnapshot(ctx, tx, accountIDs); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM main.account_connections WHERE length(credential_cipher) > 0"); err != nil {
		return err
	}
	if err := restoreCredentialCiphersTx(ctx, tx, credentials); err != nil {
		return err
	}
	if err := validateForeignKeysTx(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func sourceAccountIDs(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM restored.accounts ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		result = append(result, id)
	}
	return result, rows.Err()
}

func replaceSelectedAccountsSnapshot(ctx context.Context, tx *sql.Tx, accountIDs []string) error {
	placeholders, args := accountIDArguments(accountIDs)
	deleteStatements := []string{
		"DELETE FROM main.thread_trash_state WHERE thread_id IN (SELECT id FROM main.threads WHERE account_id IN (" + placeholders + "))",
		"DELETE FROM main.mail_attachments WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.message_identities WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.message_remote WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.outbox_attachments WHERE outbox_id IN (SELECT id FROM main.outbox WHERE account_id IN (" + placeholders + "))",
		"DELETE FROM main.calendar_subscription_events WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.calendar_subscriptions WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.events WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.calendars WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.contacts WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.address_books WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.tasks WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.task_lists WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.outbox WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.mail_deletion_refs WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.mail_deletion_identities WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.mail_deletions WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.mail_operations WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.attachment_downloads WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.pop3_messages WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.mailbox_folders WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.messages WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.threads WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.folders WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.account_connections WHERE account_id IN (" + placeholders + ")",
		"DELETE FROM main.accounts WHERE id IN (" + placeholders + ")",
	}
	for _, statement := range deleteStatements {
		if _, err := tx.ExecContext(ctx, statement, args...); err != nil {
			return fmt.Errorf("clearing selected account data: %w", err)
		}
	}
	tables := []string{
		"accounts", "folders", "threads", "account_connections", "pop3_messages", "mailbox_folders",
		"messages", "mail_attachments", "thread_trash_state", "message_identities", "message_remote",
		"calendars", "events", "calendar_subscriptions", "calendar_subscription_events",
		"address_books", "contacts", "task_lists", "tasks", "outbox", "outbox_attachments",
		"mail_deletions", "mail_deletion_identities", "mail_deletion_refs", "mail_operations",
		"attachment_downloads",
	}
	for _, table := range tables {
		if err := copyRestoredTable(ctx, tx, table, "INSERT INTO main."+quoteIdentifier(table)+" (%s) SELECT %s FROM restored."+quoteIdentifier(table), ""); err != nil {
			return err
		}
	}
	return nil
}

func accountIDArguments(accountIDs []string) (string, []any) {
	args := make([]any, len(accountIDs))
	for index, id := range accountIDs {
		args[index] = id
	}
	return strings.TrimRight(strings.Repeat("?,", len(accountIDs)), ","), args
}

func copyRestoredTable(ctx context.Context, tx *sql.Tx, table, statementFormat string, where string, args ...any) error {
	columns, err := backupTableColumns(ctx, tx, "main", table)
	if err != nil {
		return err
	}
	sourceColumns, err := backupTableColumns(ctx, tx, "restored", table)
	if err != nil {
		return err
	}
	if strings.Join(columns, "\x00") != strings.Join(sourceColumns, "\x00") {
		return fmt.Errorf("restored table %s has an incompatible schema", table)
	}
	quoted := make([]string, len(columns))
	for index, column := range columns {
		quoted[index] = quoteIdentifier(column)
	}
	joined := strings.Join(quoted, ", ")
	query := fmt.Sprintf(statementFormat, joined, joined)
	if where != "" {
		query += " WHERE " + where
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("restoring table %s: %w", table, err)
	}
	return nil
}

func backupTableColumns(ctx context.Context, tx *sql.Tx, schema, table string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA "+schema+".table_info("+quoteIdentifier(table)+")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, err
		}
		columns = append(columns, name)
	}
	return columns, rows.Err()
}

func mergeDateLimitedSnapshot(ctx context.Context, tx *sql.Tx, accountIDs []string, scope ArchiveScope) error {
	placeholders := strings.TrimRight(strings.Repeat("?,", len(accountIDs)), ",")
	accountArgs := make([]any, len(accountIDs))
	for index, id := range accountIDs {
		accountArgs[index] = id
	}
	from := "0001-01-01T00:00:00Z"
	to := "9999-12-31T23:59:59Z"
	if scope.From != "" {
		bound, _ := backupDateBound(scope.From, false)
		from = bound.UTC().Format(time.RFC3339Nano)
	}
	if scope.To != "" {
		bound, _ := backupDateBound(scope.To, true)
		to = bound.UTC().Format(time.RFC3339Nano)
	}
	staticTables := []string{
		"accounts", "folders", "threads", "account_connections", "pop3_messages", "mailbox_folders",
		"calendars", "calendar_subscriptions", "address_books", "task_lists", "attachment_downloads",
		"mail_deletions", "mail_deletion_identities", "mail_deletion_refs", "mail_operations",
	}
	for _, table := range staticTables {
		if err := copyRestoredTable(ctx, tx, table, "INSERT OR REPLACE INTO main."+quoteIdentifier(table)+" (%s) SELECT %s FROM restored."+quoteIdentifier(table), ""); err != nil {
			return err
		}
	}
	dateTables := []struct {
		table  string
		column string
	}{
		{table: "messages", column: "received_at"},
		{table: "events", column: "starts_at"},
		{table: "calendar_subscription_events", column: "starts_at"},
		{table: "contacts", column: "content_at"},
		{table: "tasks", column: "content_at"},
		{table: "outbox", column: "created_at"},
	}
	for _, item := range dateTables {
		where := "account_id IN (" + placeholders + ") AND " + backupDateCondition(quoteIdentifier(item.column))
		args := append(append([]any{}, accountArgs...), from, to)
		if item.table == "messages" {
			dependent := []string{"mail_attachments", "message_identities", "message_remote"}
			for _, table := range dependent {
				query := "DELETE FROM main." + quoteIdentifier(table) + " WHERE message_id IN (SELECT id FROM main.messages WHERE " + where + ")"
				if _, err := tx.ExecContext(ctx, query, args...); err != nil {
					return fmt.Errorf("clearing restored message dependencies: %w", err)
				}
			}
		}
		if item.table == "outbox" {
			query := "DELETE FROM main.outbox_attachments WHERE outbox_id IN (SELECT id FROM main.outbox WHERE " + where + ")"
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return fmt.Errorf("clearing restored outbox dependencies: %w", err)
			}
		}
		query := "DELETE FROM main." + quoteIdentifier(item.table) + " WHERE " + where
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("clearing date range in %s: %w", item.table, err)
		}
	}
	insertTables := []string{
		"messages", "mail_attachments", "thread_trash_state", "message_identities", "message_remote",
		"events", "calendar_subscription_events", "contacts", "tasks", "outbox", "outbox_attachments",
	}
	for _, table := range insertTables {
		if err := copyRestoredTable(ctx, tx, table, "INSERT OR REPLACE INTO main."+quoteIdentifier(table)+" (%s) SELECT %s FROM restored."+quoteIdentifier(table), ""); err != nil {
			return err
		}
	}
	return nil
}

func restoreCredentialCiphersTx(ctx context.Context, tx *sql.Tx, credentials map[string][]byte) error {
	for accountID, credential := range credentials {
		if _, err := tx.ExecContext(ctx, `UPDATE main.account_connections
			SET credential_cipher = ?, enabled = 1, sync_state = 'idle', last_sync_error = ''
			WHERE account_id = ? AND length(credential_cipher) = 0`, credential, accountID); err != nil {
			return err
		}
	}
	return nil
}

func validateForeignKeysTx(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA main.foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		var table string
		var rowID sql.NullInt64
		var parent string
		var foreignKey int
		if err := rows.Scan(&table, &rowID, &parent, &foreignKey); err != nil {
			return err
		}
		return fmt.Errorf("restored data violates a relationship between %s and %s", table, parent)
	}
	return rows.Err()
}
