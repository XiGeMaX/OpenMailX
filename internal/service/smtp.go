package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"mime"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

const maxOutgoingAttachmentBytes = 20 << 20

type SendAttachmentInput struct {
	Filename string `json:"filename"`
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data"`
}

type decodedAttachment struct {
	ID       string
	Filename string
	MimeType string
	Size     int64
	Content  []byte
	SHA256   string
}

func decodeSendAttachments(values []SendAttachmentInput) ([]decodedAttachment, error) {
	total := 0
	result := make([]decodedAttachment, 0, len(values))
	for _, value := range values {
		filename := mailclient.SafeFilename(value.Filename)
		if strings.TrimSpace(value.Data) == "" {
			return nil, invalidField("attachments", "An attachment is empty.")
		}
		content, err := base64.StdEncoding.DecodeString(value.Data)
		if err != nil || len(content) == 0 {
			return nil, invalidField("attachments", "An attachment could not be decoded.")
		}
		total += len(content)
		if total > maxOutgoingAttachmentBytes || len(content) > maxOutgoingAttachmentBytes {
			return nil, apperrors.New(422, "ATTACHMENT_TOO_LARGE", "Attachments may total at most 20 MB.")
		}
		mimeType := strings.TrimSpace(value.MimeType)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		mediaType, _, parseErr := mime.ParseMediaType(mimeType)
		if parseErr != nil || strings.ContainsAny(mimeType, "\r\n") {
			mimeType = "application/octet-stream"
		} else {
			mimeType = mediaType
		}
		id, err := security.NewID("att")
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(content)
		result = append(result, decodedAttachment{
			ID: id, Filename: filename, MimeType: mimeType, Size: int64(len(content)), Content: content, SHA256: hex.EncodeToString(sum[:]),
		})
	}
	return result, nil
}

func (s *Service) processOutbox(ctx context.Context) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id FROM outbox
		WHERE status IN ('queued', 'retry') AND send_at <= ?
		AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
		ORDER BY send_at LIMIT 10`, formatTime(s.clock()), formatTime(s.clock()))
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		s.processOutboxItem(ctx, id)
	}
}

func (s *Service) processOutboxItem(ctx context.Context, outboxID string) {
	item, requestHash, err := s.loadOutboxItem(ctx, outboxID)
	if err != nil {
		return
	}
	_ = requestHash
	account, err := s.accountByID(ctx, item.AccountID)
	if err != nil {
		s.deferOutbox(ctx, outboxID, "The sender account is unavailable.")
		return
	}
	if account.Provider == "local" {
		if delivered, deliverErr := s.deliverLocal(ctx, account, item); deliverErr != nil {
			s.markOutboxRetry(ctx, delivered, "The message could not be saved in the local mailbox.")
		}
		return
	}
	connection, config, credentials, err := s.connectionRuntime(ctx, item.AccountID)
	if err != nil || !connection.Enabled {
		s.deferOutbox(ctx, outboxID, "Reconnect the account before sending.")
		return
	}
	now := formatTime(s.clock())
	result, err := s.store.DB().ExecContext(ctx, `UPDATE outbox SET status = 'sending', attempts = attempts + 1,
		next_attempt_at = NULL, error = '', updated_at = ? WHERE id = ? AND status IN ('queued', 'retry')`, now, outboxID)
	if err != nil {
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return
	}
	item.Attempts++
	attachments, err := s.outboxAttachments(ctx, outboxID, true)
	if err != nil {
		s.markOutboxRetry(ctx, item, "The queued attachments could not be loaded.")
		return
	}
	raw, outgoingMessageID, err := s.buildOutgoingMessage(ctx, account, item, attachments)
	if err != nil {
		s.markOutboxRetry(ctx, item, "The message could not be prepared.")
		return
	}
	recipients := make([]string, 0, len(item.To)+len(item.Cc)+len(item.Bcc))
	for _, group := range [][]model.Participant{item.To, item.Cc, item.Bcc} {
		for _, participant := range group {
			recipients = append(recipients, participant.Address)
		}
	}
	sendResult, sendErr := s.mailBackend.Send(ctx, config.SMTP, credentials, account.Email, recipients, raw)
	if sendErr != nil {
		if sendResult.Ambiguous {
			s.markOutboxUnknown(ctx, item.ID, "The server may have accepted this message. Check Sent before sending it again.")
			return
		}
		s.markOutboxRetry(ctx, item, safeDeliveryError(sendErr))
		return
	}
	appendNote := ""
	var remoteSentName string
	if connection.ReceiveProtocol() == "pop3" {
		// POP3 has no server-side folders; the delivered copy stays in the
		// local Sent folder and nothing is appended to the server.
	} else if err := s.store.DB().QueryRowContext(ctx, `SELECT mf.remote_name FROM mailbox_folders mf
		JOIN folders f ON f.id = mf.folder_id
		WHERE f.account_id = ? AND f.role = 'sent' LIMIT 1`, account.ID).Scan(&remoteSentName); err == nil {
		if appendErr := s.mailBackend.Append(ctx, config.IMAP, credentials, remoteSentName, raw, s.clock()); appendErr != nil {
			appendNote = "Sent, but the server did not accept the copy in Sent."
		}
	} else {
		appendNote = "Sent, but no remote Sent folder is connected yet."
	}
	if err := s.recordDeliveredMessage(ctx, account, item, attachments, outgoingMessageID, appendNote); err != nil {
		s.markOutboxUnknown(ctx, item.ID, "The server accepted the message, but local delivery confirmation could not be saved. Check Sent before sending again.")
		return
	}
	item.Status = "sent"
	item.Error = appendNote
	item.Attachments = attachmentModels(attachments)
	s.publishForAccount(ctx, item.AccountID, "outbox.updated", item)
}

func (s *Service) buildOutgoingMessage(
	ctx context.Context,
	account model.Account,
	item model.OutboxItem,
	attachments []decodedAttachment,
) ([]byte, string, error) {
	domain := "openmailx.local"
	if at := strings.LastIndex(account.Email, "@"); at >= 0 && at+1 < len(account.Email) {
		domain = account.Email[at+1:]
	}
	messageID := item.ID + "@" + domain
	outgoing := mailclient.OutgoingMessage{
		From: mailclient.Address{Name: account.Name, Address: account.Email},
		To:   mapBackAddresses(item.To), Cc: mapBackAddresses(item.Cc),
		Subject: item.Subject, Body: item.Body, HTML: item.BodyHTML, MessageID: messageID,
		Date: item.CreatedAt, Attachments: wireAttachments(attachments),
	}
	if item.ThreadID != "" {
		var parentID, referencesJSON string
		if err := s.store.DB().QueryRowContext(ctx, `SELECT mi.internet_message_id, mi.references_json
			FROM message_identities mi JOIN messages m ON m.id = mi.message_id
			WHERE m.thread_id = ? ORDER BY m.content_at DESC, m.received_at DESC LIMIT 1`, item.ThreadID).Scan(&parentID, &referencesJSON); err == nil && parentID != "" {
			outgoing.InReplyTo = parentID
			outgoing.References = append(decodeJSON[[]string](referencesJSON), parentID)
			outgoing.References = uniqueStrings(outgoing.References)
		}
	}
	raw, err := mailclient.BuildMessage(outgoing)
	return raw, messageID, err
}

func (s *Service) recordDeliveredMessage(
	ctx context.Context,
	account model.Account,
	item model.OutboxItem,
	attachments []decodedAttachment,
	internetMessageID, deliveryNote string,
) error {
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.clock()
	var sentFolder string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM folders WHERE account_id = ? AND role = 'sent'", account.ID).Scan(&sentFolder); err != nil {
		return err
	}
	threadID := item.ThreadID
	existingThread := false
	originalFolder := sentFolder
	if threadID != "" {
		var threadAccount string
		err := tx.QueryRowContext(ctx, "SELECT account_id, folder_id FROM threads WHERE id = ?", threadID).Scan(&threadAccount, &originalFolder)
		if err == nil && threadAccount == account.ID {
			existingThread = true
		} else {
			threadID = ""
		}
	}
	if threadID == "" {
		threadID, err = security.NewID("thr")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO threads(id, account_id, folder_id, subject, participants, preview,
			is_read, is_flagged, has_attachments, message_count, unread_count, content_at, updated_at)
			VALUES (?, ?, ?, ?, '[]', '', 1, 0, 0, 0, 0, ?, ?)`,
			threadID, account.ID, sentFolder, item.Subject, formatTime(now), formatTime(now)); err != nil {
			return err
		}
	}
	messageID, err := security.NewID("msg")
	if err != nil {
		return err
	}
	metadata := attachmentModels(attachments)
	if _, err := tx.ExecContext(ctx, `INSERT INTO messages(id, thread_id, account_id, folder_id,
		from_json, to_json, cc_json, subject, preview, body, body_html, received_at, content_at,
		is_read, is_flagged, is_draft, attachments)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 0, 0, ?)`,
		messageID, threadID, account.ID, sentFolder,
		encodeJSON(model.Participant{Name: account.Name, Address: account.Email}),
		encodeJSON(item.To), encodeJSON(item.Cc), item.Subject, truncate(item.Body, 140), item.Body, item.BodyHTML,
		formatTime(item.CreatedAt), formatTime(item.CreatedAt), encodeJSON(metadata)); err != nil {
		return err
	}
	for _, attachment := range attachments {
		if _, err := tx.ExecContext(ctx, `INSERT INTO mail_attachments(
			id, message_id, account_id, filename, mime_type, content_id, size, sha256, content, created_at
		) VALUES (?, ?, ?, ?, ?, '', ?, ?, ?, ?)`,
			attachment.ID, messageID, account.ID, attachment.Filename, attachment.MimeType,
			len(attachment.Content), attachment.SHA256, attachment.Content, formatTime(now)); err != nil {
			return err
		}
	}
	if internetMessageID != "" {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO message_identities(
			message_id, account_id, internet_message_id, references_json, created_at
		) VALUES (?, ?, ?, '[]', ?)`, messageID, account.ID, internetMessageID, formatTime(now)); err != nil {
			return err
		}
	}
	if err := recomputeThread(ctx, tx, threadID, now); err != nil {
		return err
	}
	if existingThread {
		if _, err := tx.ExecContext(ctx, "UPDATE threads SET folder_id = ? WHERE id = ?", originalFolder, threadID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE outbox SET status = 'sent', error = ?, next_attempt_at = NULL, updated_at = ? WHERE id = ?`,
		deliveryNote, formatTime(now), item.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) RetryOutbox(ctx context.Context, principal model.Principal, outboxID string) (model.OutboxItem, error) {
	if principal.Kind != "user" || !principal.Can("mail.send") {
		return model.OutboxItem{}, apperrors.ErrForbidden
	}
	item, _, err := s.loadOutboxItem(ctx, outboxID)
	if err != nil {
		return model.OutboxItem{}, err
	}
	if err := s.requireAccount(ctx, principal, item.AccountID); err != nil {
		return model.OutboxItem{}, err
	}
	if item.Status == "unknown" {
		return model.OutboxItem{}, apperrors.New(409, "DELIVERY_STATE_UNKNOWN", "This message may already have been sent. Confirm it in Sent before creating a new message.")
	}
	if item.Status != "failed" && item.Status != "retry" {
		return model.OutboxItem{}, apperrors.New(409, "OUTBOX_NOT_RETRYABLE", "Only failed or waiting messages can be retried.")
	}
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx, `UPDATE outbox SET status = 'queued', send_at = ?, next_attempt_at = NULL,
		error = '', updated_at = ? WHERE id = ? AND status IN ('failed', 'retry')`,
		formatTime(now), formatTime(now), outboxID); err != nil {
		return model.OutboxItem{}, err
	}
	item.Status = "queued"
	item.SendAt = now
	item.Error = ""
	s.audit(ctx, principal, "outbox.retry", "outbox", outboxID, "queued", "")
	s.publish(principal, "outbox.updated", item)
	s.signalWorker()
	return item, nil
}

func (s *Service) CancelOutbox(ctx context.Context, principal model.Principal, outboxID string) (model.OutboxItem, error) {
	if principal.Kind != "user" || !principal.Can("mail.send") {
		return model.OutboxItem{}, apperrors.ErrForbidden
	}
	item, _, err := s.loadOutboxItem(ctx, outboxID)
	if err != nil {
		return model.OutboxItem{}, err
	}
	if err := s.requireAccount(ctx, principal, item.AccountID); err != nil {
		return model.OutboxItem{}, err
	}
	now := s.clock()
	if item.Status != "queued" || !item.SendAt.After(now) {
		return model.OutboxItem{}, apperrors.New(409, "OUTBOX_NOT_CANCELABLE", "Only queued messages scheduled for a future time can be canceled.")
	}
	result, err := s.store.DB().ExecContext(ctx, `UPDATE outbox SET status = 'canceled', error = 'Canceled before delivery.',
		next_attempt_at = NULL, updated_at = ? WHERE id = ? AND status = 'queued' AND send_at > ?`,
		formatTime(now), outboxID, formatTime(now))
	if err != nil {
		return model.OutboxItem{}, err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return model.OutboxItem{}, apperrors.New(409, "OUTBOX_NOT_CANCELABLE", "This message is no longer waiting to be sent.")
	}
	item.Status = "canceled"
	item.Error = "Canceled before delivery."
	item.UpdatedAt = now
	s.audit(ctx, principal, "outbox.cancel", "outbox", outboxID, "canceled", "")
	s.publish(principal, "outbox.updated", item)
	return item, nil
}

func (s *Service) loadOutboxItem(ctx context.Context, id string) (model.OutboxItem, string, error) {
	var item model.OutboxItem
	var toJSON, ccJSON, bccJSON, sendAt, created, updated string
	var requestHash string
	err := s.store.DB().QueryRowContext(ctx, `SELECT id, account_id, thread_id, to_json, cc_json, bcc_json,
		subject, body, body_html, status, idempotency_key, request_hash, send_at, created_at, error, attempts, updated_at
		FROM outbox WHERE id = ?`, id).Scan(
		&item.ID, &item.AccountID, &item.ThreadID, &toJSON, &ccJSON, &bccJSON,
		&item.Subject, &item.Body, &item.BodyHTML, &item.Status, &item.IdempotencyKey, &requestHash,
		&sendAt, &created, &item.Error, &item.Attempts, &updated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return item, "", apperrors.ErrNotFound
	}
	if err != nil {
		return item, "", err
	}
	item.To = decodeJSON[[]model.Participant](toJSON)
	item.Cc = decodeJSON[[]model.Participant](ccJSON)
	item.Bcc = decodeJSON[[]model.Participant](bccJSON)
	item.SendAt = unixTime(sendAt)
	item.CreatedAt = unixTime(created)
	item.UpdatedAt = unixTime(updated)
	metadata, err := s.outboxAttachments(ctx, id, false)
	if err != nil {
		return item, requestHash, err
	}
	item.Attachments = attachmentModels(metadata)
	return item, requestHash, nil
}

func (s *Service) outboxAttachments(ctx context.Context, outboxID string, withContent bool) ([]decodedAttachment, error) {
	query := `SELECT id, filename, mime_type, size, sha256 FROM outbox_attachments WHERE outbox_id = ? ORDER BY created_at, id`
	if withContent {
		query = `SELECT id, filename, mime_type, size, sha256, content FROM outbox_attachments WHERE outbox_id = ? ORDER BY created_at, id`
	}
	rows, err := s.store.DB().QueryContext(ctx, query, outboxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []decodedAttachment
	for rows.Next() {
		var attachment decodedAttachment
		var size int64
		if withContent {
			if err := rows.Scan(&attachment.ID, &attachment.Filename, &attachment.MimeType, &size, &attachment.SHA256, &attachment.Content); err != nil {
				return nil, err
			}
		} else {
			if err := rows.Scan(&attachment.ID, &attachment.Filename, &attachment.MimeType, &size, &attachment.SHA256); err != nil {
				return nil, err
			}
		}
		attachment.Size = size
		result = append(result, attachment)
	}
	return result, rows.Err()
}

func (s *Service) markOutboxRetry(ctx context.Context, item model.OutboxItem, message string) {
	status := "retry"
	next := s.clock().Add(deliveryRetryDelay(item.Attempts))
	if item.Attempts >= 5 {
		status = "failed"
		next = s.clock().Add(24 * time.Hour)
	}
	now := formatTime(s.clock())
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE outbox SET status = ?, error = ?, next_attempt_at = ?, updated_at = ? WHERE id = ?`,
		status, message, formatTime(next), now, item.ID)
	item.Status = status
	item.Error = message
	s.publishForAccount(ctx, item.AccountID, "outbox.updated", item)
}

func (s *Service) deferOutbox(ctx context.Context, outboxID, message string) {
	now := s.clock()
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE outbox SET status = 'retry', error = ?, next_attempt_at = ?, updated_at = ?
		WHERE id = ? AND status IN ('queued', 'retry')`,
		message, formatTime(now.Add(retryInterval)), formatTime(now), outboxID)
}

func (s *Service) markOutboxUnknown(ctx context.Context, outboxID, message string) {
	now := formatTime(s.clock())
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE outbox SET status = 'unknown', error = ?, next_attempt_at = NULL, updated_at = ? WHERE id = ?`,
		message, now, outboxID)
}

func safeDeliveryError(err error) string {
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "authentication"):
		return "The SMTP server rejected the account credentials."
	case strings.Contains(lower, "recipient"):
		return "The SMTP server rejected a recipient address."
	case strings.Contains(lower, "sender"):
		return "The SMTP server rejected the sender address."
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline"):
		return "The SMTP server did not respond in time. The message may be retried safely."
	case strings.Contains(lower, "tls") || strings.Contains(lower, "certificate"):
		return "A secure TLS connection to the SMTP server could not be established."
	default:
		return "The message was not accepted by the SMTP server."
	}
}

func deliveryRetryDelay(attempts int) time.Duration {
	minutes := 2
	for range min(attempts, 5) {
		minutes *= 2
	}
	if minutes > 60 {
		minutes = 60
	}
	return time.Duration(minutes) * time.Minute
}

func attachmentModels(values []decodedAttachment) []model.Attachment {
	if len(values) == 0 {
		return nil
	}
	result := make([]model.Attachment, 0, len(values))
	for _, value := range values {
		result = append(result, model.Attachment{
			ID: value.ID, Filename: value.Filename, MimeType: value.MimeType, Size: value.Size,
		})
	}
	return result
}

func wireAttachments(values []decodedAttachment) []mailclient.RawAttachment {
	result := make([]mailclient.RawAttachment, 0, len(values))
	for _, value := range values {
		result = append(result, mailclient.RawAttachment{
			Filename: value.Filename, MimeType: value.MimeType, Content: value.Content,
		})
	}
	return result
}

func mapBackAddresses(values []model.Participant) []mailclient.Address {
	result := make([]mailclient.Address, 0, len(values))
	for _, value := range values {
		result = append(result, mailclient.Address{Name: value.Name, Address: value.Address})
	}
	return result
}
