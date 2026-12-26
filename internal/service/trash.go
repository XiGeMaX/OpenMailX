package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

type MailDeleteResult struct {
	Deleted       int `json:"deleted"`
	ServerPending int `json:"serverPending"`
}

type deletionRemoteRef struct {
	FolderID    string `json:"folderId"`
	RemoteName  string `json:"remoteName"`
	UIDValidity uint32 `json:"uidValidity"`
	UID         uint32 `json:"uid"`
}

type pendingMailDeletion struct {
	ID         string
	AccountID  string
	RemoteRefs string
	Attempts   int
}

func (s *Service) RestoreThread(ctx context.Context, principal model.Principal, threadID string) (ThreadDetail, error) {
	if err := s.require(principal, "mail.write"); err != nil {
		return ThreadDetail{}, err
	}
	detail, err := s.GetThread(ctx, principal, threadID)
	if err != nil {
		return ThreadDetail{}, err
	}
	role, err := s.folderRole(ctx, detail.Thread.FolderID)
	if err != nil {
		return ThreadDetail{}, err
	}
	if role != "trash" {
		return ThreadDetail{}, apperrors.ErrConflict
	}
	var originalFolderID string
	var syncToServer int
	err = s.store.DB().QueryRowContext(ctx, `SELECT original_folder_id, sync_to_server
		FROM thread_trash_state WHERE thread_id = ?`, threadID).Scan(&originalFolderID, &syncToServer)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ThreadDetail{}, fmt.Errorf("loading trash state: %w", err)
	}
	if originalFolderID == "" {
		err = s.store.DB().QueryRowContext(ctx, "SELECT id FROM folders WHERE account_id = ? AND role = 'inbox'",
			detail.Thread.AccountID).Scan(&originalFolderID)
		if err != nil {
			return ThreadDetail{}, apperrors.ErrNotFound
		}
		syncToServer = 1
	}
	sync := syncToServer != 0
	return s.UpdateThread(ctx, principal, threadID, UpdateThreadInput{
		FolderID:     &originalFolderID,
		SyncToServer: &sync,
	})
}

func (s *Service) DeleteThread(
	ctx context.Context,
	principal model.Principal,
	threadID string,
) (MailDeleteResult, error) {
	if err := s.require(principal, "mail.write"); err != nil {
		return MailDeleteResult{}, err
	}
	if principal.Kind != "user" {
		return MailDeleteResult{}, apperrors.ErrForbidden
	}
	detail, err := s.GetThread(ctx, principal, threadID)
	if err != nil {
		return MailDeleteResult{}, err
	}
	role, err := s.folderRole(ctx, detail.Thread.FolderID)
	if err != nil {
		return MailDeleteResult{}, err
	}
	if role != "trash" {
		return MailDeleteResult{}, apperrors.ErrConflict
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return MailDeleteResult{}, err
	}
	defer tx.Rollback()
	result, err := s.deleteThreadInTx(ctx, tx, threadID, detail.Thread.AccountID)
	if err != nil {
		return MailDeleteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return MailDeleteResult{}, err
	}
	s.audit(ctx, principal, "thread.delete", "thread", threadID, "succeeded", "")
	s.publish(principal, "thread.deleted", map[string]string{"threadId": threadID})
	if result.ServerPending > 0 {
		s.signalWorker()
	}
	return result, nil
}

func (s *Service) EmptyTrash(
	ctx context.Context,
	principal model.Principal,
	accountID string,
) (MailDeleteResult, error) {
	if err := s.require(principal, "mail.write"); err != nil {
		return MailDeleteResult{}, err
	}
	if principal.Kind != "user" {
		return MailDeleteResult{}, apperrors.ErrForbidden
	}
	if accountID != "" {
		if err := s.requireAccount(ctx, principal, accountID); err != nil {
			return MailDeleteResult{}, err
		}
	}
	query := `SELECT t.id, t.account_id FROM threads t
		JOIN folders f ON f.id = t.folder_id
		JOIN accounts a ON a.id = t.account_id
		WHERE a.owner_user_id = ? AND f.role = 'trash'`
	args := []any{ownerID(principal)}
	if accountID != "" {
		query += " AND t.account_id = ?"
		args = append(args, accountID)
	}
	query += " ORDER BY t.content_at, t.id"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return MailDeleteResult{}, fmt.Errorf("listing trashed threads: %w", err)
	}
	var threadIDs []string
	accountIDs := make(map[string]bool)
	for rows.Next() {
		var threadID, itemAccountID string
		if err := rows.Scan(&threadID, &itemAccountID); err != nil {
			rows.Close()
			return MailDeleteResult{}, err
		}
		threadIDs = append(threadIDs, threadID)
		accountIDs[itemAccountID] = true
	}
	if err := rows.Close(); err != nil {
		return MailDeleteResult{}, err
	}
	if err := rows.Err(); err != nil {
		return MailDeleteResult{}, err
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return MailDeleteResult{}, err
	}
	defer tx.Rollback()
	var result MailDeleteResult
	for _, threadID := range threadIDs {
		var itemAccountID string
		if err := tx.QueryRowContext(ctx, "SELECT account_id FROM threads WHERE id = ?", threadID).Scan(&itemAccountID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return MailDeleteResult{}, err
		}
		deleted, deleteErr := s.deleteThreadInTx(ctx, tx, threadID, itemAccountID)
		if errors.Is(deleteErr, apperrors.ErrConflict) {
			continue
		}
		if deleteErr != nil {
			return MailDeleteResult{}, deleteErr
		}
		result.Deleted += deleted.Deleted
		result.ServerPending += deleted.ServerPending
	}
	if err := tx.Commit(); err != nil {
		return MailDeleteResult{}, err
	}
	target := accountID
	if target == "" {
		target = "all"
	}
	s.audit(ctx, principal, "thread.empty_trash", "folder", target, "succeeded", "")
	for itemAccountID := range accountIDs {
		s.publishForAccount(ctx, itemAccountID, "thread.deleted", map[string]any{"emptyTrash": true})
	}
	if result.ServerPending > 0 {
		s.signalWorker()
	}
	return result, nil
}

func (s *Service) deleteThreadInTx(
	ctx context.Context,
	tx *sql.Tx,
	threadID, accountID string,
) (MailDeleteResult, error) {
	var currentAccountID, currentRole string
	if err := tx.QueryRowContext(ctx, `SELECT t.account_id, f.role
		FROM threads t JOIN folders f ON f.id = t.folder_id
		WHERE t.id = ?`, threadID).Scan(&currentAccountID, &currentRole); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MailDeleteResult{}, apperrors.ErrConflict
		}
		return MailDeleteResult{}, err
	}
	if currentAccountID != accountID || currentRole != "trash" {
		return MailDeleteResult{}, apperrors.ErrConflict
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.id, COALESCE(mi.internet_message_id, '')
		FROM messages m LEFT JOIN message_identities mi ON mi.message_id = m.id
		WHERE m.thread_id = ? ORDER BY m.id`, threadID)
	if err != nil {
		return MailDeleteResult{}, err
	}
	type messageIdentity struct {
		ID         string
		InternetID string
	}
	var messages []messageIdentity
	for rows.Next() {
		var message messageIdentity
		if err := rows.Scan(&message.ID, &message.InternetID); err != nil {
			rows.Close()
			return MailDeleteResult{}, err
		}
		messages = append(messages, message)
	}
	if err := rows.Close(); err != nil {
		return MailDeleteResult{}, err
	}
	if err := rows.Err(); err != nil {
		return MailDeleteResult{}, err
	}
	if len(messages) == 0 {
		return MailDeleteResult{}, nil
	}
	var connected int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM account_connections WHERE account_id = ?", accountID).Scan(&connected); err != nil {
		return MailDeleteResult{}, err
	}
	now := s.clock()
	result := MailDeleteResult{}
	for _, message := range messages {
		refs, refErr := deletionRefsForMessage(ctx, tx, message.ID)
		if refErr != nil {
			return MailDeleteResult{}, refErr
		}
		encodedRefs, marshalErr := json.Marshal(refs)
		if marshalErr != nil {
			return MailDeleteResult{}, marshalErr
		}
		deletionID, idErr := security.NewID("del")
		if idErr != nil {
			return MailDeleteResult{}, idErr
		}
		status := "done"
		if connected > 0 && len(refs) > 0 {
			status = "pending"
			result.ServerPending++
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO mail_deletions(
			id, account_id, internet_message_id, remote_refs, status, attempts, next_attempt_at,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?)`,
			deletionID, accountID, message.InternetID, string(encodedRefs), status,
			formatTime(now), formatTime(now), formatTime(now)); err != nil {
			return MailDeleteResult{}, err
		}
		if message.InternetID != "" {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO mail_deletion_identities(account_id, internet_message_id)
				VALUES (?, ?)`, accountID, message.InternetID); err != nil {
				return MailDeleteResult{}, err
			}
		}
		for _, ref := range refs {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO mail_deletion_refs(
				account_id, folder_id, uid_validity, uid
			) VALUES (?, ?, ?, ?)`, accountID, ref.FolderID, ref.UIDValidity, ref.UID); err != nil {
				return MailDeleteResult{}, err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM threads WHERE id = ? AND account_id = ?", threadID, accountID); err != nil {
		return MailDeleteResult{}, fmt.Errorf("deleting thread: %w", err)
	}
	result.Deleted = 1
	return result, nil
}

func deletionRefsForMessage(ctx context.Context, tx *sql.Tx, messageID string) ([]deletionRemoteRef, error) {
	rows, err := tx.QueryContext(ctx, `SELECT mr.folder_id, mf.remote_name, mr.uid_validity, mr.uid
		FROM message_remote mr JOIN mailbox_folders mf ON mf.folder_id = mr.folder_id
		WHERE mr.message_id = ? ORDER BY mr.updated_at, mr.uid`, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []deletionRemoteRef
	for rows.Next() {
		var ref deletionRemoteRef
		if err := rows.Scan(&ref.FolderID, &ref.RemoteName, &ref.UIDValidity, &ref.UID); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func (s *Service) remoteMessageWasDeleted(
	ctx context.Context,
	accountID, folderID string,
	uidValidity, uid uint32,
	internetMessageID string,
) bool {
	if internetMessageID != "" {
		var exists int
		if err := s.store.DB().QueryRowContext(ctx, `SELECT 1 FROM mail_deletion_identities
			WHERE account_id = ? AND internet_message_id = ?`, accountID, internetMessageID).Scan(&exists); err == nil {
			return true
		}
	}
	var exists int
	return s.store.DB().QueryRowContext(ctx, `SELECT 1 FROM mail_deletion_refs
		WHERE account_id = ? AND folder_id = ? AND uid_validity = ? AND uid = ?`,
		accountID, folderID, uidValidity, uid).Scan(&exists) == nil
}

func (s *Service) processMailDeletions(ctx context.Context) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, account_id, remote_refs, attempts
		FROM mail_deletions WHERE status IN ('pending', 'retry') AND next_attempt_at <= ?
		ORDER BY created_at LIMIT 20`, formatTime(s.clock()))
	if err != nil {
		return
	}
	var deletions []pendingMailDeletion
	for rows.Next() {
		var deletion pendingMailDeletion
		if err := rows.Scan(&deletion.ID, &deletion.AccountID, &deletion.RemoteRefs, &deletion.Attempts); err == nil {
			deletions = append(deletions, deletion)
		}
	}
	_ = rows.Close()
	for _, deletion := range deletions {
		if ctx.Err() != nil {
			return
		}
		s.processMailDeletion(ctx, deletion)
	}
}

func (s *Service) processMailDeletion(ctx context.Context, deletion pendingMailDeletion) {
	var refs []deletionRemoteRef
	if err := json.Unmarshal([]byte(deletion.RemoteRefs), &refs); err != nil {
		s.finishMailDeletion(ctx, deletion, err, false, true)
		return
	}
	if len(refs) == 0 {
		s.finishMailDeletion(ctx, deletion, nil, true, false)
		return
	}
	connection, config, credentials, err := s.connectionRuntime(ctx, deletion.AccountID)
	if errors.Is(err, sql.ErrNoRows) {
		s.finishMailDeletion(ctx, deletion, nil, true, false)
		return
	}
	if err != nil {
		s.finishMailDeletion(ctx, deletion, err, false, false)
		return
	}
	if !connection.Enabled {
		s.deferMailDeletion(ctx, deletion)
		return
	}
	if connection.ReceiveProtocol() == "pop3" {
		// POP3 exposes only a single inbox; deletions stay local and never
		// remove mail from the POP3 mailbox.
		s.finishMailDeletion(ctx, deletion, nil, true, false)
		return
	}
	for _, ref := range refs {
		if err := s.mailBackend.Delete(ctx, config.IMAP, credentials, ref.RemoteName, ref.UIDValidity, ref.UID); err != nil {
			s.finishMailDeletion(ctx, deletion, err, false, false)
			return
		}
	}
	s.finishMailDeletion(ctx, deletion, nil, true, false)
}

func (s *Service) finishMailDeletion(
	ctx context.Context,
	deletion pendingMailDeletion,
	processErr error,
	success, permanentFailure bool,
) {
	now := s.clock()
	if success {
		_, _ = s.store.DB().ExecContext(ctx, `UPDATE mail_deletions SET status = 'done', last_error = '',
			updated_at = ? WHERE id = ?`, formatTime(now), deletion.ID)
		return
	}
	attempts := deletion.Attempts + 1
	status := "retry"
	if permanentFailure || attempts >= 5 {
		status = "failed"
	}
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE mail_deletions SET status = ?, attempts = ?, next_attempt_at = ?,
		last_error = ?, updated_at = ? WHERE id = ?`,
		status, attempts, formatTime(now.Add(operationRetryDelay(attempts))), safeOperationError(processErr),
		formatTime(now), deletion.ID)
}

func (s *Service) deferMailDeletion(ctx context.Context, deletion pendingMailDeletion) {
	next := s.clock().Add(operationRetryDelay(deletion.Attempts))
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE mail_deletions SET status = 'pending', next_attempt_at = ?,
		updated_at = ? WHERE id = ?`, formatTime(next), formatTime(s.clock()), deletion.ID)
}

func (s *Service) folderRole(ctx context.Context, folderID string) (string, error) {
	var role string
	if err := s.store.DB().QueryRowContext(ctx, "SELECT role FROM folders WHERE id = ?", folderID).Scan(&role); err != nil {
		return "", apperrors.ErrNotFound
	}
	return role, nil
}
