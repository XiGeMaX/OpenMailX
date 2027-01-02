package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

type localMailFolder struct {
	ID          string
	Name        string
	Role        string
	RemoteName  string
	Delimiter   string
	SpecialUse  string
	UIDValidity uint32
	LastUID     uint32
	HasMapping  bool
}

type syncCounts struct {
	Imported int
	Updated  int
	Skipped  int
}

type preparedRemoteMessage struct {
	remote              mailclient.RemoteMessage
	parsed              mailclient.ParsedMessage
	destinationFolderID string
	filteredAsSpam      bool
	notify              bool
}

type remoteImportResult struct {
	threadID     string
	messageID    string
	changed      bool
	notification *MailReceivedPayload
}

func (s *Service) syncAccountByID(ctx context.Context, accountID string, manual bool) {
	connection, config, credentials, err := s.connectionRuntime(ctx, accountID)
	if err != nil || !connection.Enabled {
		if err != nil {
			s.finishAccountSync(ctx, accountID, err, false, manual)
		}
		return
	}
	now := s.clock()
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE account_connections SET sync_state = 'syncing', last_sync_error = '', updated_at = ? WHERE account_id = ? AND enabled = 1`,
		formatTime(now), accountID)
	_, _ = s.store.DB().ExecContext(ctx, "UPDATE accounts SET status = 'syncing', updated_at = ? WHERE id = ?", formatTime(now), accountID)
	s.publishForAccount(ctx, accountID, "account.sync.started", map[string]any{"accountId": accountID, "manual": manual})

	if connection.ReceiveProtocol() == "pop3" {
		if err := s.syncPOP3Account(ctx, accountID, connection, credentials, connection.SyncMessageLimit); err != nil {
			s.finishAccountSync(ctx, accountID, err, false, manual)
			return
		}
		s.finishAccountSync(ctx, accountID, nil, true, manual)
		return
	}
	if err := s.syncAccountFolders(ctx, accountID, config, credentials, connection.SyncMessageLimit); err != nil {
		s.finishAccountSync(ctx, accountID, err, false, manual)
		return
	}
	if err := s.syncExternalData(ctx, accountID, credentials); err != nil {
		s.finishAccountSync(ctx, accountID, err, false, manual)
		return
	}
	s.finishAccountSync(ctx, accountID, nil, true, manual)
}

func (s *Service) finishAccountSync(ctx context.Context, accountID string, syncErr error, success, manual bool) {
	now := s.clock()
	errorText := ""
	nextSync := now
	state := "idle"
	accountStatus := "connected"
	if success {
		nextSync = now.Add(s.mailSyncIntervalForAccount(ctx, accountID))
		_, _ = s.store.DB().ExecContext(ctx, `UPDATE account_connections SET sync_state = ?, last_sync_at = ?,
			last_sync_error = '', next_sync_at = ?, updated_at = ? WHERE account_id = ?`,
			state, formatTime(now), formatTime(nextSync), formatTime(now), accountID)
		_, _ = s.store.DB().ExecContext(ctx, "UPDATE accounts SET status = ?, updated_at = ? WHERE id = ?", accountStatus, formatTime(now), accountID)
		s.publishForAccount(ctx, accountID, "account.synced", map[string]any{"accountId": accountID, "manual": manual})
		return
	}
	if syncErr != nil {
		errorText = safeSyncError(syncErr)
	}
	nextSync = now.Add(retryInterval)
	state = "error"
	accountStatus = "error"
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE account_connections SET sync_state = ?,
		last_sync_error = ?, next_sync_at = ?, updated_at = ? WHERE account_id = ?`,
		state, errorText, formatTime(nextSync), formatTime(now), accountID)
	_, _ = s.store.DB().ExecContext(ctx, "UPDATE accounts SET status = ?, updated_at = ? WHERE id = ?", accountStatus, formatTime(now), accountID)
	s.publishForAccount(ctx, accountID, "account.sync.failed", map[string]any{"accountId": accountID, "error": errorText, "manual": manual})
}

func safeSyncError(err error) string {
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "calendar"):
		return "The connected calendar could not be synchronized. Check the provider authorization and try again."
	case strings.Contains(lower, "contact"):
		return "The connected contacts could not be synchronized. Check the provider authorization and try again."
	case strings.Contains(lower, "authenticat") || strings.Contains(lower, "login"):
		return "The mail server rejected the account credentials."
	case strings.Contains(lower, "tls") || strings.Contains(lower, "certificate"):
		return "A secure TLS connection to the mail server could not be established."
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline"):
		return "The mail server did not respond in time."
	case strings.Contains(lower, "connect") || strings.Contains(lower, "network"):
		return "Could not connect to the mail server."
	default:
		return "The mailbox could not be synchronized. Check the connection and try again."
	}
}

func (s *Service) syncAccountFolders(
	ctx context.Context,
	accountID string,
	config mailclient.Config,
	credentials mailclient.Credentials,
	messageLimit int,
) error {
	if messageLimit < minMessagesPerRun || messageLimit > maxMessagesPerRun {
		messageLimit = defaultMessagesPerRun
	}
	remoteFolders, err := s.mailBackend.ListFolders(ctx, config.IMAP, credentials)
	if err != nil {
		return fmt.Errorf("listing remote folders: %w", err)
	}
	byRole := make(map[string]mailclient.RemoteFolder)
	for _, folder := range remoteFolders {
		if folder.Role == "" {
			continue
		}
		if _, exists := byRole[folder.Role]; !exists {
			byRole[folder.Role] = folder
		}
	}
	if len(byRole) == 0 {
		return errors.New("no standard mail folders were found")
	}
	roles := []string{"inbox", "sent", "drafts", "archive", "junk", "trash"}
	since := s.clock().Add(-initialSyncWindow)
	for _, role := range roles {
		remoteFolder, exists := byRole[role]
		if !exists {
			continue
		}
		folder, mapErr := s.mapRemoteFolder(ctx, accountID, role, remoteFolder, s.clock())
		if mapErr != nil {
			return mapErr
		}
		cursor := mailclient.FolderCursor{UIDValidity: folder.UIDValidity, LastUID: folder.LastUID}
		routing := s.loadSpamRouting(ctx, accountID)
		resetApplied := false
		processMessages := func(remoteMessages []mailclient.RemoteMessage, info mailclient.FolderSnapshot) error {
			if info.Reset && folder.UIDValidity != 0 && !resetApplied {
				if err := s.resetFolderMessages(ctx, accountID, folder.ID); err != nil {
					return err
				}
				resetApplied = true
			}
			prepared := make([]preparedRemoteMessage, 0, len(remoteMessages))
			for _, remoteMessage := range remoteMessages {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				parsed, parseErr := mailclient.ParseMessage(remoteMessage.Raw, remoteMessage.InternalDate)
				if parseErr != nil {
					continue
				}
				if s.remoteMessageWasDeleted(ctx, accountID, folder.ID, info.UIDValidity, remoteMessage.UID, parsed.MessageID) {
					continue
				}
				destinationFolderID := routing.destination(folder, parsed)
				prepared = append(prepared, preparedRemoteMessage{
					remote:              remoteMessage,
					parsed:              parsed,
					destinationFolderID: destinationFolderID,
					filteredAsSpam:      folder.Role == "inbox" && destinationFolderID != folder.ID,
					notify: folder.Role == "inbox" && folder.UIDValidity != 0 &&
						info.UIDValidity == folder.UIDValidity && !info.Reset,
				})
			}
			if len(prepared) == 0 {
				return nil
			}
			tx, beginErr := s.store.DB().BeginTx(ctx, nil)
			if beginErr != nil {
				return beginErr
			}
			results, importErr := s.importRemoteMessageBatchTx(
				ctx, tx, accountID, folder, info.UIDValidity, prepared,
			)
			if importErr != nil {
				_ = tx.Rollback()
				return importErr
			}
			if commitErr := tx.Commit(); commitErr != nil {
				return commitErr
			}
			for _, result := range results {
				s.dispatchRemoteImport(ctx, accountID, result)
			}
			return nil
		}
		queued := make([]mailclient.RemoteMessage, 0, messageImportBatchSize)
		consumeBatch := func(info mailclient.FolderSnapshot, messages []mailclient.RemoteMessage) error {
			queued = append(queued, messages...)
			for len(queued) >= messageImportBatchSize {
				batch := queued[:messageImportBatchSize]
				if err := processMessages(batch, info); err != nil {
					return err
				}
				queued = append([]mailclient.RemoteMessage(nil), queued[messageImportBatchSize:]...)
			}
			return nil
		}
		snapshot, fetchErr := s.mailBackend.FetchFolderBatches(
			ctx, config.IMAP, credentials, remoteFolder.Name, cursor, since, messageLimit, consumeBatch,
		)
		if fetchErr != nil {
			return fmt.Errorf("fetching %s: %w", role, fetchErr)
		}
		reset := snapshot.Reset && folder.UIDValidity != 0
		if reset && !resetApplied {
			if err := s.resetFolderMessages(ctx, accountID, folder.ID); err != nil {
				return err
			}
			resetApplied = true
		}
		if len(queued) > 0 {
			if err := processMessages(queued, snapshot); err != nil {
				return err
			}
		}
		if _, err := s.store.DB().ExecContext(ctx, `UPDATE mailbox_folders SET uid_validity = ?, last_uid = ?, updated_at = ? WHERE folder_id = ?`,
			snapshot.UIDValidity, snapshot.LastUID, formatTime(s.clock()), folder.ID); err != nil {
			return fmt.Errorf("saving folder cursor: %w", err)
		}
	}
	return nil
}

func (s *Service) mapRemoteFolder(ctx context.Context, accountID, role string, remote mailclient.RemoteFolder, now time.Time) (localMailFolder, error) {
	var folder localMailFolder
	err := s.store.DB().QueryRowContext(ctx, `SELECT f.id, f.name, f.role,
		COALESCE(mf.remote_name, ''), COALESCE(mf.delimiter, ?), COALESCE(mf.special_use, ''),
		COALESCE(mf.uid_validity, 0), COALESCE(mf.last_uid, 0)
		FROM folders f LEFT JOIN mailbox_folders mf ON mf.folder_id = f.id
		WHERE f.account_id = ? AND f.role = ?`, remote.Delimiter, accountID, role).Scan(
		&folder.ID, &folder.Name, &folder.Role, &folder.RemoteName, &folder.Delimiter,
		&folder.SpecialUse, &folder.UIDValidity, &folder.LastUID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return folder, errors.New("local standard folder is missing")
	}
	if err != nil {
		return folder, fmt.Errorf("loading local folder mapping: %w", err)
	}
	folder.HasMapping = folder.RemoteName != ""
	if !folder.HasMapping {
		if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO mailbox_folders(
			folder_id, account_id, remote_name, delimiter, special_use, uid_validity, last_uid, updated_at
		) VALUES (?, ?, ?, ?, ?, 0, 0, ?)`, folder.ID, accountID, remote.Name, remote.Delimiter, remote.Special, formatTime(now)); err != nil {
			return folder, fmt.Errorf("creating folder mapping: %w", err)
		}
	} else if folder.RemoteName != remote.Name || folder.Delimiter != remote.Delimiter || folder.SpecialUse != remote.Special {
		if folder.RemoteName != remote.Name {
			if _, err := s.store.DB().ExecContext(ctx, "DELETE FROM mailbox_folders WHERE account_id = ? AND remote_name = ? AND folder_id <> ?",
				accountID, remote.Name, folder.ID); err != nil {
				return folder, fmt.Errorf("replacing remote folder mapping: %w", err)
			}
			folder.UIDValidity = 0
			folder.LastUID = 0
		}
		if _, err := s.store.DB().ExecContext(ctx, `UPDATE mailbox_folders SET remote_name = ?, delimiter = ?,
			special_use = ?, uid_validity = ?, last_uid = ?, updated_at = ? WHERE folder_id = ?`,
			remote.Name, remote.Delimiter, remote.Special, folder.UIDValidity, folder.LastUID, formatTime(now), folder.ID); err != nil {
			return folder, fmt.Errorf("updating folder mapping: %w", err)
		}
	}
	folder.RemoteName = remote.Name
	folder.Delimiter = remote.Delimiter
	folder.SpecialUse = remote.Special
	return folder, nil
}

func (s *Service) resetFolderMessages(ctx context.Context, accountID, folderID string) error {
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT mr.message_id FROM message_remote mr
		JOIN messages m ON m.id = mr.message_id WHERE mr.account_id = ? AND mr.folder_id = ?`, accountID, folderID)
	if err != nil {
		return err
	}
	var threadIDs []string
	var messageIDs []string
	for rows.Next() {
		var messageID string
		if err := rows.Scan(&messageID); err != nil {
			rows.Close()
			return err
		}
		messageIDs = append(messageIDs, messageID)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, messageID := range messageIDs {
		var threadID string
		_ = tx.QueryRowContext(ctx, "SELECT thread_id FROM messages WHERE id = ?", messageID).Scan(&threadID)
		if threadID != "" {
			threadIDs = append(threadIDs, threadID)
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM message_remote WHERE account_id = ? AND folder_id = ?", accountID, folderID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM messages
		WHERE account_id = ? AND folder_id = ?
		AND id IN (SELECT message_id FROM message_identities)
		AND id NOT IN (SELECT message_id FROM message_remote)`, accountID, folderID); err != nil {
		return err
	}
	for _, threadID := range uniqueStrings(threadIDs) {
		if err := recomputeThread(ctx, tx, threadID, s.clock()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) importRemoteMessage(
	ctx context.Context,
	accountID string,
	folder localMailFolder,
	uidValidity uint32,
	remote mailclient.RemoteMessage,
	parsed mailclient.ParsedMessage,
	notify bool,
) error {
	if s.remoteMessageWasDeleted(ctx, accountID, folder.ID, uidValidity, remote.UID, parsed.MessageID) {
		return nil
	}
	routing := s.loadSpamRouting(ctx, accountID)
	destinationFolderID := routing.destination(folder, parsed)
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := s.importRemoteMessageTx(ctx, tx, accountID, folder, uidValidity, preparedRemoteMessage{
		remote: remote, parsed: parsed, destinationFolderID: destinationFolderID,
		filteredAsSpam: folder.Role == "inbox" && destinationFolderID != folder.ID, notify: notify,
	})
	if err != nil {
		return err
	}
	if result.changed {
		if err := recomputeThread(ctx, tx, result.threadID, s.clock()); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.dispatchRemoteImport(ctx, accountID, result)
	return nil
}

func (s *Service) importRemoteMessageBatchTx(
	ctx context.Context,
	tx *sql.Tx,
	accountID string,
	folder localMailFolder,
	uidValidity uint32,
	messages []preparedRemoteMessage,
) ([]remoteImportResult, error) {
	results := make([]remoteImportResult, 0, len(messages))
	affectedThreads := make(map[string]struct{})
	for _, message := range messages {
		result, err := s.importRemoteMessageTx(ctx, tx, accountID, folder, uidValidity, message)
		if err != nil {
			return nil, err
		}
		if result.changed {
			affectedThreads[result.threadID] = struct{}{}
		}
		results = append(results, result)
	}
	for threadID := range affectedThreads {
		if err := recomputeThread(ctx, tx, threadID, s.clock()); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func (s *Service) importRemoteMessageTx(
	ctx context.Context,
	tx *sql.Tx,
	accountID string,
	folder localMailFolder,
	uidValidity uint32,
	prepared preparedRemoteMessage,
) (remoteImportResult, error) {
	remote, parsed := prepared.remote, prepared.parsed
	flags := make([]string, 0, len(remote.Flags))
	isRead, isFlagged, isDraft := false, false, folder.Role == "drafts"
	for _, flag := range remote.Flags {
		normalized := strings.ToLower(flag)
		flags = append(flags, normalized)
		switch normalized {
		case `\seen`:
			isRead = true
		case `\flagged`:
			isFlagged = true
		case `\draft`:
			isDraft = true
		}
	}
	if parsed.MessageID != "" {
		var existingMessageID, threadID, existingFolderID string
		err := tx.QueryRowContext(ctx, `SELECT mi.message_id, m.thread_id, m.folder_id
			FROM message_identities mi JOIN messages m ON m.id = mi.message_id
			WHERE mi.account_id = ? AND mi.internet_message_id = ?`, accountID, parsed.MessageID).Scan(
			&existingMessageID, &threadID, &existingFolderID,
		)
		if err == nil {
			if _, err := tx.ExecContext(ctx, `INSERT INTO message_remote(message_id, account_id, folder_id, uid_validity, uid, flags_json, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(folder_id, uid_validity, uid) DO UPDATE SET
					message_id = excluded.message_id, account_id = excluded.account_id,
					flags_json = excluded.flags_json, updated_at = excluded.updated_at`,
				existingMessageID, accountID, folder.ID, uidValidity, remote.UID, encodeJSON(flags), formatTime(s.clock())); err != nil {
				return remoteImportResult{}, fmt.Errorf("mapping remote message: %w", err)
			}
			var pending int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_operations
				WHERE thread_id = ? AND status IN ('pending', 'retry', 'running')`, threadID).Scan(&pending); err != nil {
				return remoteImportResult{}, err
			}
			if pending == 0 {
				if _, err := tx.ExecContext(ctx, `UPDATE messages SET is_read = ?, is_flagged = ?, is_draft = ?
					WHERE id = ?`, boolInt(isRead), boolInt(isFlagged), boolInt(isDraft), existingMessageID); err != nil {
					return remoteImportResult{}, err
				}
			}
			return remoteImportResult{
				threadID: threadID, messageID: existingMessageID, changed: pending == 0,
			}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return remoteImportResult{}, err
		}
	}
	threadID, err := findThread(ctx, tx, accountID, parsed)
	if err != nil {
		return remoteImportResult{}, err
	}
	now := s.clock()
	if threadID == "" {
		threadID, err = security.NewID("thr")
		if err != nil {
			return remoteImportResult{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO threads(id, account_id, folder_id, subject, participants, preview,
			is_read, is_flagged, has_attachments, message_count, unread_count, content_at, updated_at)
			VALUES (?, ?, ?, ?, '[]', '', 1, 0, 0, 0, 0, ?, ?)`,
			threadID, accountID, prepared.destinationFolderID, parsed.Subject, formatTime(parsed.Date), formatTime(now)); err != nil {
			return remoteImportResult{}, fmt.Errorf("creating thread: %w", err)
		}
	}
	messageID, err := security.NewID("msg")
	if err != nil {
		return remoteImportResult{}, err
	}
	from := parsed.From
	if from.Address == "" {
		from = mailclient.Address{Name: "Unknown sender", Address: "unknown@invalid"}
	}
	bodyHTML, htmlText := mailclient.SanitizeReceivedRichText(parsed.HTML)
	body := parsed.Body
	if strings.TrimSpace(body) == "" {
		body = htmlText
	}
	attachments, attachmentRows, err := prepareRemoteAttachments(parsed.Attachments)
	if err != nil {
		return remoteImportResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO messages(id, thread_id, account_id, folder_id,
		from_json, to_json, cc_json, subject, preview, body, body_html, received_at, content_at,
		is_read, is_flagged, is_draft, attachments)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		messageID, threadID, accountID, prepared.destinationFolderID,
		encodeJSON(mapAddress(from)), encodeJSON(mapAddresses(parsed.To)), encodeJSON(mapAddresses(parsed.Cc)),
		parsed.Subject, truncate(body, 140), body, bodyHTML,
		formatTime(parsed.Date), formatTime(parsed.Date), boolInt(isRead), boolInt(isFlagged), boolInt(isDraft), encodeJSON(attachments)); err != nil {
		return remoteImportResult{}, fmt.Errorf("storing remote message: %w", err)
	}
	if err := storeRemoteAttachments(ctx, tx, accountID, messageID, attachmentRows, now); err != nil {
		return remoteImportResult{}, err
	}
	if parsed.MessageID != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO message_identities(message_id, account_id, internet_message_id, references_json, created_at)
			VALUES (?, ?, ?, ?, ?)`, messageID, accountID, parsed.MessageID, encodeJSON(parsed.References), formatTime(now)); err != nil {
			return remoteImportResult{}, fmt.Errorf("storing message identity: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO message_remote(message_id, account_id, folder_id, uid_validity, uid, flags_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(folder_id, uid_validity, uid) DO UPDATE SET
			message_id = excluded.message_id, account_id = excluded.account_id,
			flags_json = excluded.flags_json, updated_at = excluded.updated_at`,
		messageID, accountID, folder.ID, uidValidity, remote.UID, encodeJSON(flags), formatTime(now)); err != nil {
		return remoteImportResult{}, fmt.Errorf("storing remote mapping: %w", err)
	}
	result := remoteImportResult{threadID: threadID, messageID: messageID, changed: true}
	if prepared.notify && !prepared.filteredAsSpam && !isRead && !isDraft {
		result.notification = &MailReceivedPayload{
			ThreadID: threadID, MessageID: messageID,
			From: parsed.From.Address, FromName: parsed.From.Name,
			Subject: parsed.Subject, Preview: truncate(parsed.Body, 180),
		}
	}
	return result, nil
}

func (s *Service) dispatchRemoteImport(ctx context.Context, accountID string, result remoteImportResult) {
	if result.notification != nil {
		payload := s.completeMailReceivedPayload(ctx, accountID, result.threadID, result.messageID, *result.notification)
		s.enqueueMailNotification(ctx, payload)
		// mail.received is the shared new-mail alert contract: the owner's
		// SSE subscribers and the desktop shell subscribe to it, whether or
		// not any external notification channel is configured.
		s.publishForAccount(ctx, accountID, "mail.received", payload)
	}
	if result.threadID != "" {
		s.publishForAccount(ctx, accountID, "thread.updated", map[string]any{
			"threadId": result.threadID, "messageId": result.messageID,
		})
	}
}

func findThread(ctx context.Context, tx *sql.Tx, accountID string, parsed mailclient.ParsedMessage) (string, error) {
	candidates := make([]string, 0, len(parsed.References)+1)
	if parsed.InReplyTo != "" {
		candidates = append(candidates, parsed.InReplyTo)
	}
	for index := len(parsed.References) - 1; index >= 0; index-- {
		candidates = append(candidates, parsed.References[index])
	}
	seen := make(map[string]bool)
	for _, candidate := range candidates {
		if candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		var threadID string
		err := tx.QueryRowContext(ctx, `SELECT m.thread_id FROM message_identities mi
			JOIN messages m ON m.id = mi.message_id
			WHERE mi.account_id = ? AND mi.internet_message_id = ?`, accountID, candidate).Scan(&threadID)
		if err == nil {
			return threadID, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("finding message thread: %w", err)
		}
	}
	return "", nil
}

type preparedAttachment struct {
	ID        string
	Filename  string
	MimeType  string
	ContentID string
	SHA256    string
	Content   []byte
}

func prepareRemoteAttachments(values []mailclient.RawAttachment) ([]model.Attachment, []preparedAttachment, error) {
	attachments := make([]model.Attachment, 0, len(values))
	rows := make([]preparedAttachment, 0, len(values))
	for _, value := range values {
		attachmentID, err := security.NewID("att")
		if err != nil {
			return nil, nil, err
		}
		sum := sha256.Sum256(value.Content)
		checksum := hex.EncodeToString(sum[:])
		attachments = append(attachments, model.Attachment{
			ID: attachmentID, Filename: value.Filename, MimeType: value.MimeType, Size: int64(len(value.Content)),
		})
		rows = append(rows, preparedAttachment{
			ID: attachmentID, Filename: value.Filename, MimeType: value.MimeType,
			ContentID: value.ContentID, SHA256: checksum, Content: value.Content,
		})
	}
	return attachments, rows, nil
}

func storeRemoteAttachments(ctx context.Context, tx *sql.Tx, accountID, messageID string, values []preparedAttachment, now time.Time) error {
	for _, value := range values {
		if _, err := tx.ExecContext(ctx, `INSERT INTO mail_attachments(
			id, message_id, account_id, filename, mime_type, content_id, size, sha256, content, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			value.ID, messageID, accountID, value.Filename, value.MimeType, value.ContentID,
			len(value.Content), value.SHA256, value.Content, formatTime(now)); err != nil {
			return fmt.Errorf("storing mail attachment: %w", err)
		}
	}
	return nil
}

func recomputeThread(ctx context.Context, tx *sql.Tx, threadID string, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, thread_id, account_id, folder_id, from_json, to_json, cc_json,
		subject, preview, body, body_html, received_at, content_at, is_read, is_flagged, is_draft, attachments
		FROM messages WHERE thread_id = ? ORDER BY content_at, received_at, id`, threadID)
	if err != nil {
		return err
	}
	var messages []model.Message
	for rows.Next() {
		message, scanErr := scanMessage(rows)
		if scanErr != nil {
			rows.Close()
			return scanErr
		}
		messages = append(messages, message)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(messages) == 0 {
		_, err := tx.ExecContext(ctx, "DELETE FROM threads WHERE id = ?", threadID)
		return err
	}
	sort.SliceStable(messages, func(i, j int) bool {
		if messages[i].ContentAt.Equal(messages[j].ContentAt) {
			return messages[i].ReceivedAt.Before(messages[j].ReceivedAt)
		}
		return messages[i].ContentAt.Before(messages[j].ContentAt)
	})
	latest := messages[len(messages)-1]
	thread := rebuildThread(model.Thread{ID: threadID, AccountID: latest.AccountID}, messages, latest)
	_, err = tx.ExecContext(ctx, `UPDATE threads SET folder_id = ?, subject = ?, participants = ?, preview = ?,
		is_read = ?, is_flagged = ?, has_attachments = ?, message_count = ?, unread_count = ?,
		content_at = ?, updated_at = ? WHERE id = ?`,
		latest.FolderID, thread.Subject, encodeJSON(thread.Participants), thread.Preview,
		boolInt(thread.IsRead), boolInt(thread.IsFlagged), boolInt(thread.HasAttachments),
		thread.MessageCount, thread.UnreadCount, formatTime(thread.ContentAt), formatTime(now), threadID)
	if err != nil {
		return fmt.Errorf("refreshing thread metadata: %w", err)
	}
	return nil
}

func mapAddress(value mailclient.Address) model.Participant {
	return model.Participant{Name: value.Name, Address: value.Address}
}

func mapAddresses(values []mailclient.Address) []model.Participant {
	result := make([]model.Participant, 0, len(values))
	for _, value := range values {
		result = append(result, mapAddress(value))
	}
	return result
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func decodeStringSlice(raw string) []string {
	var result []string
	_ = json.Unmarshal([]byte(raw), &result)
	return result
}
