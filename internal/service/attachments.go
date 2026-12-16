package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

type AttachmentContent struct {
	ID       string
	Filename string
	MimeType string
	Content  []byte
}

func (s *Service) DownloadAttachment(ctx context.Context, principal model.Principal, attachmentID string) (AttachmentContent, error) {
	if err := s.require(principal, "mail.read"); err != nil {
		return AttachmentContent{}, err
	}
	var result AttachmentContent
	var accountID, contentType string
	query := `SELECT a.id, a.filename, a.mime_type, a.content, m.account_id, m.content_at
		FROM mail_attachments a JOIN messages m ON m.id = a.message_id
		JOIN accounts acct ON acct.id = m.account_id WHERE a.id = ? AND acct.owner_user_id = ?`
	args := []any{attachmentID, ownerID(principal)}
	if cutoff, limited := principal.ContentCutoff(); limited {
		query += " AND m.content_at >= ?"
		args = append(args, formatTime(cutoff))
	}
	err := s.store.DB().QueryRowContext(ctx, query, args...).Scan(
		&result.ID, &result.Filename, &result.MimeType, &result.Content, &accountID, &contentType,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return AttachmentContent{}, apperrors.ErrNotFound
	}
	if err != nil {
		return AttachmentContent{}, fmt.Errorf("loading attachment: %w", err)
	}
	if !principal.CanAccount(accountID) {
		return AttachmentContent{}, apperrors.ErrForbidden
	}
	return result, nil
}
