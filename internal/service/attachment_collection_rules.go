package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

type AttachmentCollectionFilterRule struct {
	ID        string                     `json:"id"`
	Name      string                     `json:"name"`
	Filter    AttachmentCollectionFilter `json:"filter"`
	CreatedAt time.Time                  `json:"createdAt"`
	UpdatedAt time.Time                  `json:"updatedAt"`
}

type CreateAttachmentFilterRuleInput struct {
	Name   string                     `json:"name"`
	Filter AttachmentCollectionFilter `json:"filter"`
}

type AttachmentDownloadRecord struct {
	AttachmentID  string    `json:"attachmentId"`
	Filename      string    `json:"filename"`
	MimeType      string    `json:"mimeType"`
	Size          int64     `json:"size"`
	MessageID     string    `json:"messageId"`
	Subject       string    `json:"subject"`
	SenderName    string    `json:"senderName"`
	SenderEmail   string    `json:"senderEmail"`
	AccountID     string    `json:"accountId"`
	AccountName   string    `json:"accountName"`
	AccountEmail  string    `json:"accountEmail"`
	FolderName    string    `json:"folderName"`
	ReceivedAt    time.Time `json:"receivedAt"`
	DownloadedAt  time.Time `json:"downloadedAt"`
	DownloadCount int       `json:"downloadCount"`
	Available     bool      `json:"available"`
}

func (s *Service) ListAttachmentFilterRules(
	ctx context.Context,
	principal model.Principal,
) ([]AttachmentCollectionFilterRule, error) {
	if principal.Kind != "user" {
		return nil, apperrors.ErrForbidden
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, name, filter_json, created_at, updated_at
		FROM attachment_filter_rules
		WHERE owner_user_id = ?
		ORDER BY updated_at DESC, name COLLATE NOCASE, id`, ownerID(principal))
	if err != nil {
		return nil, fmt.Errorf("listing attachment filter rules: %w", err)
	}
	defer rows.Close()
	result := make([]AttachmentCollectionFilterRule, 0)
	for rows.Next() {
		var rule AttachmentCollectionFilterRule
		var filterJSON, createdAt, updatedAt string
		if err := rows.Scan(&rule.ID, &rule.Name, &filterJSON, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("reading attachment filter rule: %w", err)
		}
		rule.Filter = decodeJSON[AttachmentCollectionFilter](filterJSON)
		rule.CreatedAt = unixTime(createdAt)
		rule.UpdatedAt = unixTime(updatedAt)
		result = append(result, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading attachment filter rules: %w", err)
	}
	return result, nil
}

// CreateAttachmentFilterRule saves a reusable filter. Saving a rule with an
// existing case-insensitive name replaces that rule's conditions.
func (s *Service) CreateAttachmentFilterRule(
	ctx context.Context,
	principal model.Principal,
	input CreateAttachmentFilterRuleInput,
) (AttachmentCollectionFilterRule, error) {
	if principal.Kind != "user" {
		return AttachmentCollectionFilterRule{}, apperrors.ErrForbidden
	}
	name, err := normalizeAttachmentRuleName(input.Name)
	if err != nil {
		return AttachmentCollectionFilterRule{}, err
	}
	input.Filter.AttachmentIDs = nil
	compiled, err := s.compileAttachmentCollectionFilter(ctx, principal, input.Filter)
	if err != nil {
		return AttachmentCollectionFilterRule{}, err
	}
	normalized := normalizedAttachmentRuleFilter(compiled)
	filterJSONBytes, err := json.Marshal(normalized)
	if err != nil {
		return AttachmentCollectionFilterRule{}, fmt.Errorf("encoding attachment filter rule: %w", err)
	}
	filterJSON := string(filterJSONBytes)
	now := formatTime(s.clock().UTC())
	owner := ownerID(principal)

	var existingID, createdAt string
	err = s.store.DB().QueryRowContext(ctx, `SELECT id, created_at FROM attachment_filter_rules
		WHERE owner_user_id = ? AND name = ? COLLATE NOCASE`, owner, name).Scan(&existingID, &createdAt)
	if err == nil {
		if _, err := s.store.DB().ExecContext(ctx, `UPDATE attachment_filter_rules
			SET name = ?, filter_json = ?, updated_at = ?
			WHERE id = ? AND owner_user_id = ?`, name, filterJSON, now, existingID, owner); err != nil {
			return AttachmentCollectionFilterRule{}, fmt.Errorf("updating attachment filter rule: %w", err)
		}
		return AttachmentCollectionFilterRule{
			ID: existingID, Name: name, Filter: normalized,
			CreatedAt: unixTime(createdAt), UpdatedAt: unixTime(now),
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AttachmentCollectionFilterRule{}, fmt.Errorf("checking attachment filter rule name: %w", err)
	}

	var count int
	if err := s.store.DB().QueryRowContext(ctx,
		"SELECT COUNT(*) FROM attachment_filter_rules WHERE owner_user_id = ?", owner).Scan(&count); err != nil {
		return AttachmentCollectionFilterRule{}, fmt.Errorf("counting attachment filter rules: %w", err)
	}
	if count >= maxAttachmentCollectionRules {
		return AttachmentCollectionFilterRule{}, invalidField("name", "You can save at most 50 filter rules. Delete one before adding another.")
	}

	ruleID, err := security.NewID("afr")
	if err != nil {
		return AttachmentCollectionFilterRule{}, fmt.Errorf("creating attachment filter rule id: %w", err)
	}
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO attachment_filter_rules(
		id, owner_user_id, name, filter_json, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?)`, ruleID, owner, name, filterJSON, now, now); err != nil {
		return AttachmentCollectionFilterRule{}, fmt.Errorf("creating attachment filter rule: %w", err)
	}
	return AttachmentCollectionFilterRule{
		ID: ruleID, Name: name, Filter: normalized,
		CreatedAt: unixTime(now), UpdatedAt: unixTime(now),
	}, nil
}

func (s *Service) DeleteAttachmentFilterRule(
	ctx context.Context,
	principal model.Principal,
	ruleID string,
) error {
	if principal.Kind != "user" {
		return apperrors.ErrForbidden
	}
	ruleID = strings.TrimSpace(ruleID)
	if ruleID == "" {
		return apperrors.ErrNotFound
	}
	result, err := s.store.DB().ExecContext(ctx, `DELETE FROM attachment_filter_rules
		WHERE id = ? AND owner_user_id = ?`, ruleID, ownerID(principal))
	if err != nil {
		return fmt.Errorf("deleting attachment filter rule: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking attachment filter rule deletion: %w", err)
	}
	if affected == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

func normalizeAttachmentRuleName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		return "", invalidField("name", "Enter a name for the filter rule.")
	}
	if utf8.RuneCountInString(name) > maxAttachmentCollectionRuleName {
		return "", invalidField("name", "The rule name is too long.")
	}
	for _, char := range name {
		if char == '\x00' || char == '\r' || char == '\n' {
			return "", invalidField("name", "The rule name contains an invalid character.")
		}
	}
	return name, nil
}

func normalizedAttachmentRuleFilter(compiled compiledCollectionFilter) AttachmentCollectionFilter {
	filter := AttachmentCollectionFilter{
		FilePatterns: compiled.patterns,
		Keywords:     compiled.keywords,
		SenderEmails: compiled.senderEmails,
	}
	for _, id := range compiled.channels.accountIDs {
		filter.SourceChannels = append(filter.SourceChannels, "account:"+id)
	}
	for _, id := range compiled.channels.folderIDs {
		filter.SourceChannels = append(filter.SourceChannels, "folder:"+id)
	}
	return filter
}

func (s *Service) RecordAttachmentDownload(
	ctx context.Context,
	principal model.Principal,
	attachmentID string,
) error {
	return s.RecordAttachmentDownloads(ctx, principal, []string{attachmentID})
}

// RecordAttachmentDownloads stores a local history entry for each downloaded
// attachment. Entries keep a snapshot of the metadata so the history stays
// searchable even if the original mail is later removed.
func (s *Service) RecordAttachmentDownloads(
	ctx context.Context,
	principal model.Principal,
	attachmentIDs []string,
) error {
	owner := ownerID(principal)
	if owner == "" || len(attachmentIDs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(attachmentIDs))
	seen := make(map[string]bool, len(attachmentIDs))
	for _, raw := range attachmentIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		if len(ids) >= maxAttachmentCollectionItems {
			break
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting attachment download record: %w", err)
	}
	defer tx.Rollback()
	now := formatTime(s.clock().UTC())
	for start := 0; start < len(ids); start += 200 {
		end := start + 200
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		query := attachmentCollectionItemSelect + " WHERE acct.owner_user_id = ? AND a.id IN (" +
			sqlPlaceholders(len(chunk)) + ")"
		args := make([]any, 0, len(chunk)+2)
		args = append(args, owner)
		for _, id := range chunk {
			args = append(args, id)
		}
		if cutoff, limited := principal.ContentCutoff(); limited {
			query += " AND m.content_at >= ?"
			args = append(args, formatTime(cutoff))
		}
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("reading downloaded attachment metadata: %w", err)
		}
		items := make([]AttachmentCollectionItem, 0, len(chunk))
		for rows.Next() {
			item, err := scanAttachmentCollectionItem(rows)
			if err != nil {
				_ = rows.Close()
				return fmt.Errorf("reading downloaded attachment metadata: %w", err)
			}
			if !principal.CanAccount(item.AccountID) {
				continue
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("reading downloaded attachment metadata: %w", err)
		}
		_ = rows.Close()
		for _, item := range items {
			if _, err := tx.ExecContext(ctx, `INSERT INTO attachment_downloads(
				owner_user_id, attachment_id, filename, mime_type, size, message_id, subject,
				sender_name, sender_email, account_id, account_name, account_email, folder_name,
				received_at, downloaded_at, download_count
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
			ON CONFLICT(owner_user_id, attachment_id) DO UPDATE SET
				filename = excluded.filename,
				mime_type = excluded.mime_type,
				size = excluded.size,
				message_id = excluded.message_id,
				subject = excluded.subject,
				sender_name = excluded.sender_name,
				sender_email = excluded.sender_email,
				account_id = excluded.account_id,
				account_name = excluded.account_name,
				account_email = excluded.account_email,
				folder_name = excluded.folder_name,
				received_at = excluded.received_at,
				downloaded_at = excluded.downloaded_at,
				download_count = attachment_downloads.download_count + 1`,
				owner, item.AttachmentID, item.Filename, item.MimeType, item.Size, item.MessageID, item.Subject,
				item.SenderName, item.SenderEmail, item.AccountID, item.AccountName, item.AccountEmail,
				item.FolderName, formatTime(item.ReceivedAt), now); err != nil {
				return fmt.Errorf("recording downloaded attachment: %w", err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing attachment download record: %w", err)
	}
	return nil
}

func (s *Service) SearchAttachmentDownloads(
	ctx context.Context,
	principal model.Principal,
	query string,
	limit int,
) ([]AttachmentDownloadRecord, error) {
	if principal.Kind != "user" {
		return nil, apperrors.ErrForbidden
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > 200 {
		return nil, invalidField("q", "Search query must be at most 200 characters.")
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > maxAttachmentDownloadSearchLimit {
		limit = maxAttachmentDownloadSearchLimit
	}
	tokens := strings.Fields(strings.ToLower(query))
	rows, err := s.store.DB().QueryContext(ctx, `SELECT d.attachment_id, d.filename, d.mime_type, d.size,
		d.message_id, d.subject, d.sender_name, d.sender_email,
		d.account_id, d.account_name, d.account_email, d.folder_name,
		d.received_at, d.downloaded_at, d.download_count,
		CASE WHEN a.id IS NOT NULL AND acct.id IS NOT NULL THEN 1 ELSE 0 END
		FROM attachment_downloads d
		LEFT JOIN mail_attachments a ON a.id = d.attachment_id
		LEFT JOIN messages m ON m.id = a.message_id
		LEFT JOIN accounts acct ON acct.id = a.account_id AND acct.owner_user_id = d.owner_user_id
		WHERE d.owner_user_id = ?
		ORDER BY d.downloaded_at DESC, d.attachment_id
		LIMIT ?`, ownerID(principal), maxAttachmentDownloadSearchScan)
	if err != nil {
		return nil, fmt.Errorf("listing downloaded attachments: %w", err)
	}
	defer rows.Close()
	result := make([]AttachmentDownloadRecord, 0)
	for rows.Next() {
		var record AttachmentDownloadRecord
		var receivedAt, downloadedAt string
		var available int
		if err := rows.Scan(
			&record.AttachmentID, &record.Filename, &record.MimeType, &record.Size,
			&record.MessageID, &record.Subject, &record.SenderName, &record.SenderEmail,
			&record.AccountID, &record.AccountName, &record.AccountEmail, &record.FolderName,
			&receivedAt, &downloadedAt, &record.DownloadCount, &available,
		); err != nil {
			return nil, fmt.Errorf("reading downloaded attachment: %w", err)
		}
		record.ReceivedAt = unixTime(receivedAt)
		record.DownloadedAt = unixTime(downloadedAt)
		record.Available = available != 0
		if len(tokens) > 0 && !attachmentDownloadMatches(record, tokens) {
			continue
		}
		result = append(result, record)
		if len(result) >= limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading downloaded attachments: %w", err)
	}
	return result, nil
}

func attachmentDownloadMatches(record AttachmentDownloadRecord, tokens []string) bool {
	haystack := strings.ToLower(strings.Join([]string{
		record.Filename, record.Subject, record.SenderName, record.SenderEmail,
		record.AccountName, record.AccountEmail, record.FolderName,
	}, "\n"))
	for _, token := range tokens {
		if !strings.Contains(haystack, token) {
			return false
		}
	}
	return true
}
