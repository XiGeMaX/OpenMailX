package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/security"
)

type remoteMessageRef struct {
	MessageID         string
	InternetMessageID string
	FolderID          string
	RemoteName        string
	UIDValidity       uint32
	UID               uint32
	FlagsJSON         string
}

func (s *Service) queueThreadWriteback(ctx context.Context, accountID, threadID string, input UpdateThreadInput) error {
	if input.SyncToServer != nil && !*input.SyncToServer {
		return nil
	}
	var remoteAccount int
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM account_connections
		WHERE account_id = ? AND pop3_host = ''`, accountID).Scan(&remoteAccount); err != nil {
		return err
	}
	if remoteAccount == 0 {
		return nil
	}
	if input.IsRead != nil {
		if err := s.enqueueMailOperation(ctx, accountID, threadID, "read", map[string]bool{"value": *input.IsRead}); err != nil {
			return err
		}
	}
	if input.IsFlagged != nil {
		if err := s.enqueueMailOperation(ctx, accountID, threadID, "flag", map[string]bool{"value": *input.IsFlagged}); err != nil {
			return err
		}
	}
	if input.FolderID != nil {
		if err := s.enqueueMailOperation(ctx, accountID, threadID, "move", map[string]string{"folderId": *input.FolderID}); err != nil {
			return err
		}
	}
	s.signalWorker()
	return nil
}

func (s *Service) enqueueMailOperation(ctx context.Context, accountID, threadID, kind string, payload any) error {
	operationID, err := security.NewID("op")
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encoding mail operation: %w", err)
	}
	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE mail_operations SET status = 'superseded', updated_at = ?
		WHERE thread_id = ? AND kind = ? AND status IN ('pending', 'retry')`,
		formatTime(now), threadID, kind); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO mail_operations(
		id, account_id, thread_id, kind, payload_json, status, attempts, next_attempt_at, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, 'pending', 0, ?, ?, ?)`,
		operationID, accountID, threadID, kind, string(encoded), formatTime(now), formatTime(now), formatTime(now)); err != nil {
		return fmt.Errorf("queueing mail operation: %w", err)
	}
	return tx.Commit()
}

func (s *Service) processMailOperations(ctx context.Context) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, account_id, thread_id, kind, payload_json, attempts
		FROM mail_operations WHERE status IN ('pending', 'retry') AND next_attempt_at <= ?
		ORDER BY created_at LIMIT 20`, formatTime(s.clock()))
	if err != nil {
		return
	}
	var operations []mailOperation
	for rows.Next() {
		var operation mailOperation
		if scanErr := rows.Scan(&operation.ID, &operation.AccountID, &operation.ThreadID, &operation.Kind, &operation.Payload, &operation.Attempts); scanErr == nil {
			operations = append(operations, operation)
		}
	}
	_ = rows.Close()
	for _, operation := range operations {
		if ctx.Err() != nil {
			return
		}
		s.processMailOperation(ctx, operation)
	}
}

type mailOperation struct {
	ID        string
	AccountID string
	ThreadID  string
	Kind      string
	Payload   string
	Attempts  int
}

func (s *Service) processMailOperation(ctx context.Context, operation mailOperation) {
	now := s.clock()
	connection, config, credentials, err := s.connectionRuntime(ctx, operation.AccountID)
	if errors.Is(err, sql.ErrNoRows) {
		s.finishMailOperation(ctx, operation, nil, true)
		return
	}
	if err != nil {
		s.finishMailOperation(ctx, operation, err, false)
		return
	}
	if !connection.Enabled {
		s.deferMailOperation(ctx, operation, errors.New("account disconnected"))
		return
	}
	if _, err := s.store.DB().ExecContext(ctx, `UPDATE mail_operations SET status = 'running', updated_at = ?
		WHERE id = ? AND status IN ('pending', 'retry')`, formatTime(now), operation.ID); err != nil {
		return
	}
	switch operation.Kind {
	case "read":
		err = s.writeBackFlag(ctx, operation, config, credentials, operation.ThreadID, `\Seen`, decodeOperationBool(operation.Payload, "value"))
	case "flag":
		err = s.writeBackFlag(ctx, operation, config, credentials, operation.ThreadID, `\Flagged`, decodeOperationBool(operation.Payload, "value"))
	case "move":
		err = s.writeBackMove(ctx, operation, config, credentials)
	default:
		err = errors.New("unsupported writeback operation")
	}
	s.finishMailOperation(ctx, operation, err, err == nil)
	if err == nil && operation.Kind == "move" {
		_ = s.enqueueSync(ctx, operation.AccountID)
	}
}

func (s *Service) writeBackFlag(
	ctx context.Context,
	operation mailOperation,
	config mailclient.Config,
	credentials mailclient.Credentials,
	threadID, flag string,
	enabled bool,
) error {
	refs, err := s.threadRemoteMessages(ctx, threadID)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if err := s.mailBackend.SetFlag(ctx, config.IMAP, credentials, ref.RemoteName, ref.UIDValidity, ref.UID, flag, enabled); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) writeBackMove(ctx context.Context, operation mailOperation, config mailclient.Config, credentials mailclient.Credentials) error {
	var payload struct {
		FolderID string `json:"folderId"`
	}
	if err := json.Unmarshal([]byte(operation.Payload), &payload); err != nil || payload.FolderID == "" {
		return errors.New("move operation has no destination")
	}
	var destination string
	err := s.store.DB().QueryRowContext(ctx, `SELECT mf.remote_name FROM mailbox_folders mf
		JOIN folders f ON f.id = mf.folder_id WHERE mf.folder_id = ? AND f.account_id = ?`,
		payload.FolderID, operation.AccountID).Scan(&destination)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("destination folder is not connected to the mail server")
	}
	if err != nil {
		return err
	}
	refs, err := s.threadRemoteMessages(ctx, operation.ThreadID)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if ref.FolderID == payload.FolderID || ref.RemoteName == destination {
			continue
		}
		moved, err := s.mailBackend.Move(
			ctx,
			config.IMAP,
			credentials,
			ref.RemoteName,
			ref.UIDValidity,
			ref.UID,
			destination,
			ref.InternetMessageID,
		)
		if err != nil {
			return err
		}
		if _, err := s.store.DB().ExecContext(ctx, `DELETE FROM message_remote
			WHERE message_id = ? AND folder_id = ? AND uid_validity = ? AND uid = ?`,
			ref.MessageID, ref.FolderID, ref.UIDValidity, ref.UID); err != nil {
			return err
		}
		if moved.UID == 0 || moved.UIDValidity == 0 {
			continue
		}
		if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO message_remote(
			message_id, account_id, folder_id, uid_validity, uid, flags_json, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(folder_id, uid_validity, uid) DO UPDATE SET
			message_id = excluded.message_id,
			account_id = excluded.account_id,
			flags_json = excluded.flags_json,
			updated_at = excluded.updated_at`,
			ref.MessageID, operation.AccountID, payload.FolderID, moved.UIDValidity, moved.UID,
			ref.FlagsJSON, formatTime(s.clock())); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) threadRemoteMessages(ctx context.Context, threadID string) ([]remoteMessageRef, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT mr.message_id,
		COALESCE(mi.internet_message_id, ''), mr.folder_id, mf.remote_name,
		mr.uid_validity, mr.uid, mr.flags_json
		FROM message_remote mr
		JOIN mailbox_folders mf ON mf.folder_id = mr.folder_id
		JOIN messages m ON m.id = mr.message_id
		LEFT JOIN message_identities mi ON mi.message_id = mr.message_id
		WHERE m.thread_id = ? ORDER BY mr.updated_at`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []remoteMessageRef
	for rows.Next() {
		var ref remoteMessageRef
		if err := rows.Scan(
			&ref.MessageID,
			&ref.InternetMessageID,
			&ref.FolderID,
			&ref.RemoteName,
			&ref.UIDValidity,
			&ref.UID,
			&ref.FlagsJSON,
		); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func (s *Service) finishMailOperation(ctx context.Context, operation mailOperation, processErr error, success bool) {
	now := s.clock()
	if success {
		_, _ = s.store.DB().ExecContext(ctx, `UPDATE mail_operations SET status = 'done', last_error = '', updated_at = ? WHERE id = ?`,
			formatTime(now), operation.ID)
		s.publishForAccount(ctx, operation.AccountID, "mail.operation.updated", map[string]any{"threadId": operation.ThreadID, "status": "done"})
		return
	}
	attempts := operation.Attempts + 1
	status := "retry"
	if attempts >= 5 || errors.Is(processErr, mailclient.ErrMoveUnsupported) {
		status = "failed"
	}
	next := now.Add(operationRetryDelay(attempts))
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE mail_operations SET status = ?, attempts = ?, next_attempt_at = ?,
		last_error = ?, updated_at = ? WHERE id = ?`,
		status, attempts, formatTime(next), safeOperationError(processErr), formatTime(now), operation.ID)
	maxAttempts := 5
	if attempts >= maxAttempts {
		s.publishForAccount(ctx, operation.AccountID, "mail.operation.updated", map[string]any{"threadId": operation.ThreadID, "status": status})
	}
}

func (s *Service) deferMailOperation(ctx context.Context, operation mailOperation, _ error) {
	next := s.clock().Add(operationRetryDelay(operation.Attempts))
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE mail_operations SET status = 'pending', next_attempt_at = ?, updated_at = ? WHERE id = ?`,
		formatTime(next), formatTime(s.clock()), operation.ID)
}

func operationRetryDelay(attempts int) time.Duration {
	minutes := 2
	for range min(attempts, 5) {
		minutes *= 2
	}
	if minutes > 60 {
		minutes = 60
	}
	return time.Duration(minutes) * time.Minute
}

func safeOperationError(err error) string {
	if errors.Is(err, mailclient.ErrMoveUnsupported) {
		return "The mail server does not support moving messages."
	}
	if err == nil {
		return ""
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "authentication") || strings.Contains(lower, "login") {
		return "Mail server authentication failed."
	}
	if strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline") {
		return "The mail server did not respond in time."
	}
	return "The change could not be written back to the mail server."
}

func decodeOperationBool(payload, key string) bool {
	var values map[string]bool
	_ = json.Unmarshal([]byte(payload), &values)
	return values[key]
}
