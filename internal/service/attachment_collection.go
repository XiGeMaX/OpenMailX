package service

import (
	"archive/zip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

const (
	maxAttachmentCollectionPatterns     = 32
	maxAttachmentCollectionPatternRunes = 200
	maxAttachmentCollectionPatternBytes = 2000
	maxAttachmentCollectionChannels     = 128
	maxAttachmentCollectionItems        = 2000
	maxAttachmentCollectionSelectedIDs  = maxAttachmentCollectionItems
	maxAttachmentCollectionScan         = 50000
	maxAttachmentCollectionArchiveBytes = 512 << 20
	maxAttachmentCollectionRuleName     = 60
	maxAttachmentCollectionRules        = 50
	maxAttachmentDownloadSearchLimit    = 200
	maxAttachmentDownloadSearchScan     = 5000
)

// AttachmentCollectionFilter controls which stored attachments are collected.
// FilePatterns, Keywords and SenderEmails support case-insensitive substring
// matching and `*` / `?` globs. SourceChannels accept "all", "account:<id>" and
// "folder:<id>"; an empty list also means all accounts. Keywords match filename,
// subject, sender, account and folder fields. AttachmentIDs optionally narrows
// the result to specific attachments.
type AttachmentCollectionFilter struct {
	FilePatterns   []string `json:"filePatterns,omitempty"`
	Keywords       []string `json:"keywords,omitempty"`
	SenderEmails   []string `json:"senderEmails,omitempty"`
	SourceChannels []string `json:"sourceChannels,omitempty"`
	AttachmentIDs  []string `json:"attachmentIds,omitempty"`
}

type AttachmentCollectionLimits struct {
	MaxItems        int   `json:"maxItems"`
	MaxArchiveBytes int64 `json:"maxArchiveBytes"`
}

type AttachmentCollectionFolder struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Role            string `json:"role"`
	AttachmentCount int    `json:"attachmentCount"`
}

type AttachmentCollectionAccount struct {
	ID              string                       `json:"id"`
	Name            string                       `json:"name"`
	Email           string                       `json:"email"`
	Provider        string                       `json:"provider"`
	AttachmentCount int                          `json:"attachmentCount"`
	Folders         []AttachmentCollectionFolder `json:"folders"`
}

type AttachmentCollectionSender struct {
	Name            string `json:"name"`
	Email           string `json:"email"`
	AttachmentCount int    `json:"attachmentCount"`
}

type AttachmentCollectionOptions struct {
	Accounts []AttachmentCollectionAccount `json:"accounts"`
	Senders  []AttachmentCollectionSender  `json:"senders"`
	Limits   AttachmentCollectionLimits    `json:"limits"`
}

type AttachmentCollectionItem struct {
	AttachmentID string    `json:"attachmentId"`
	Filename     string    `json:"filename"`
	MimeType     string    `json:"mimeType"`
	Size         int64     `json:"size"`
	MessageID    string    `json:"messageId"`
	ThreadID     string    `json:"threadId"`
	Subject      string    `json:"subject"`
	SenderName   string    `json:"senderName"`
	SenderEmail  string    `json:"senderEmail"`
	AccountID    string    `json:"accountId"`
	AccountName  string    `json:"accountName"`
	AccountEmail string    `json:"accountEmail"`
	FolderID     string    `json:"folderId"`
	FolderName   string    `json:"folderName"`
	ReceivedAt   time.Time `json:"receivedAt"`
}

type AttachmentCollectionResult struct {
	Items      []AttachmentCollectionItem `json:"items"`
	TotalCount int                        `json:"totalCount"`
	TotalBytes int64                      `json:"totalBytes"`
	Truncated  bool                       `json:"truncated"`
}

type AttachmentCollectionArchive struct {
	Path          string
	Filename      string
	Size          int64
	AttachmentIDs []string
}

type collectionChannels struct {
	accountIDs []string
	folderIDs  []string
}

type compiledCollectionFilter struct {
	patterns      []string
	keywords      []string
	senderEmails  []string
	attachmentIDs map[string]bool
	channels      collectionChannels
}

const attachmentCollectionItemSelect = `SELECT a.id, a.filename, a.mime_type, a.size,
	m.id, m.thread_id, m.subject, m.from_json, m.received_at,
	acct.id, acct.name, acct.email, f.id, f.name
	FROM mail_attachments a
	JOIN messages m ON m.id = a.message_id
	JOIN accounts acct ON acct.id = a.account_id
	JOIN folders f ON f.id = m.folder_id`

func (s *Service) AttachmentCollectionOptions(
	ctx context.Context,
	principal model.Principal,
) (AttachmentCollectionOptions, error) {
	if principal.Kind != "user" {
		return AttachmentCollectionOptions{}, apperrors.ErrForbidden
	}
	result := AttachmentCollectionOptions{
		Accounts: []AttachmentCollectionAccount{},
		Senders:  []AttachmentCollectionSender{},
		Limits: AttachmentCollectionLimits{
			MaxItems: maxAttachmentCollectionItems, MaxArchiveBytes: maxAttachmentCollectionArchiveBytes,
		},
	}
	owner := ownerID(principal)
	accountRows, err := s.store.DB().QueryContext(ctx, `SELECT acct.id, acct.name, acct.email, acct.provider, COUNT(a.id)
		FROM accounts acct
		LEFT JOIN mail_attachments a ON a.account_id = acct.id
		WHERE acct.owner_user_id = ?
		GROUP BY acct.id, acct.name, acct.email, acct.provider
		HAVING COUNT(a.id) > 0
		ORDER BY acct.name COLLATE NOCASE, acct.id`, owner)
	if err != nil {
		return result, fmt.Errorf("listing attachment collection accounts: %w", err)
	}
	byID := make(map[string]int)
	for accountRows.Next() {
		var account AttachmentCollectionAccount
		if err := accountRows.Scan(&account.ID, &account.Name, &account.Email, &account.Provider, &account.AttachmentCount); err != nil {
			_ = accountRows.Close()
			return result, fmt.Errorf("reading attachment collection account: %w", err)
		}
		account.Folders = []AttachmentCollectionFolder{}
		byID[account.ID] = len(result.Accounts)
		result.Accounts = append(result.Accounts, account)
	}
	if err := accountRows.Err(); err != nil {
		_ = accountRows.Close()
		return result, fmt.Errorf("reading attachment collection accounts: %w", err)
	}
	_ = accountRows.Close()

	folderRows, err := s.store.DB().QueryContext(ctx, `SELECT f.id, f.account_id, f.name, f.role, COUNT(a.id)
		FROM folders f
		JOIN accounts acct ON acct.id = f.account_id
		LEFT JOIN messages m ON m.folder_id = f.id
		LEFT JOIN mail_attachments a ON a.message_id = m.id
		WHERE acct.owner_user_id = ?
		GROUP BY f.id, f.account_id, f.name, f.role
		HAVING COUNT(a.id) > 0
		ORDER BY f.account_id, f.name COLLATE NOCASE, f.id`, owner)
	if err != nil {
		return result, fmt.Errorf("listing attachment collection folders: %w", err)
	}
	defer folderRows.Close()
	for folderRows.Next() {
		var folder AttachmentCollectionFolder
		var accountID string
		if err := folderRows.Scan(&folder.ID, &accountID, &folder.Name, &folder.Role, &folder.AttachmentCount); err != nil {
			return result, fmt.Errorf("reading attachment collection folder: %w", err)
		}
		if index, ok := byID[accountID]; ok {
			result.Accounts[index].Folders = append(result.Accounts[index].Folders, folder)
		}
	}
	if err := folderRows.Err(); err != nil {
		return result, fmt.Errorf("reading attachment collection folders: %w", err)
	}
	_ = folderRows.Close()

	senderRows, err := s.store.DB().QueryContext(ctx, `SELECT m.from_json, COUNT(a.id)
		FROM mail_attachments a
		JOIN messages m ON m.id = a.message_id
		JOIN accounts acct ON acct.id = a.account_id
		WHERE acct.owner_user_id = ?
		GROUP BY m.from_json
		HAVING COUNT(a.id) > 0`, owner)
	if err != nil {
		return result, fmt.Errorf("listing attachment collection senders: %w", err)
	}
	senderIndex := make(map[string]int)
	for senderRows.Next() {
		var fromJSON string
		var count int
		if err := senderRows.Scan(&fromJSON, &count); err != nil {
			_ = senderRows.Close()
			return result, fmt.Errorf("reading attachment collection sender: %w", err)
		}
		from := decodeJSON[model.Participant](fromJSON)
		email := strings.TrimSpace(from.Address)
		if email == "" {
			continue
		}
		key := strings.ToLower(email)
		if index, ok := senderIndex[key]; ok {
			result.Senders[index].AttachmentCount += count
			if result.Senders[index].Name == "" {
				result.Senders[index].Name = strings.TrimSpace(from.Name)
			}
			continue
		}
		senderIndex[key] = len(result.Senders)
		result.Senders = append(result.Senders, AttachmentCollectionSender{
			Name: strings.TrimSpace(from.Name), Email: email, AttachmentCount: count,
		})
	}
	if err := senderRows.Err(); err != nil {
		_ = senderRows.Close()
		return result, fmt.Errorf("reading attachment collection senders: %w", err)
	}
	_ = senderRows.Close()
	sort.SliceStable(result.Senders, func(i, j int) bool {
		if result.Senders[i].AttachmentCount != result.Senders[j].AttachmentCount {
			return result.Senders[i].AttachmentCount > result.Senders[j].AttachmentCount
		}
		return strings.ToLower(result.Senders[i].Email) < strings.ToLower(result.Senders[j].Email)
	})
	return result, nil
}

func (s *Service) QueryAttachmentCollection(
	ctx context.Context,
	principal model.Principal,
	filter AttachmentCollectionFilter,
) (AttachmentCollectionResult, error) {
	if principal.Kind != "user" {
		return AttachmentCollectionResult{}, apperrors.ErrForbidden
	}
	compiled, err := s.compileAttachmentCollectionFilter(ctx, principal, filter)
	if err != nil {
		return AttachmentCollectionResult{}, err
	}
	return s.searchAttachmentCollection(ctx, principal, compiled)
}

func (s *Service) BuildAttachmentCollectionArchive(
	ctx context.Context,
	principal model.Principal,
	filter AttachmentCollectionFilter,
) (AttachmentCollectionArchive, error) {
	result, err := s.prepareAttachmentCollectionDownload(ctx, principal, filter)
	if err != nil {
		return AttachmentCollectionArchive{}, err
	}
	file, err := os.CreateTemp("", "openmailx-attachments-*.zip")
	if err != nil {
		return AttachmentCollectionArchive{}, fmt.Errorf("creating attachment archive: %w", err)
	}
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
	}
	zipWriter := zip.NewWriter(file)
	usedPaths := make(map[string]bool)
	var written int64
	for _, item := range result.Items {
		if err := ctx.Err(); err != nil {
			_ = zipWriter.Close()
			cleanup()
			return AttachmentCollectionArchive{}, err
		}
		content, err := s.attachmentCollectionContent(ctx, principal, item.AttachmentID)
		if err != nil {
			_ = zipWriter.Close()
			cleanup()
			return AttachmentCollectionArchive{}, err
		}
		written += int64(len(content))
		if written > maxAttachmentCollectionArchiveBytes {
			_ = zipWriter.Close()
			cleanup()
			return AttachmentCollectionArchive{}, apperrors.New(
				413, "ATTACHMENT_COLLECTION_TOO_LARGE",
				"The selected attachments exceed the archive size limit. Narrow the filters.",
			)
		}
		header := &zip.FileHeader{Name: uniqueArchivePath(item, usedPaths), Method: zip.Deflate}
		header.Modified = item.ReceivedAt.UTC()
		header.SetMode(0o600)
		writer, err := zipWriter.CreateHeader(header)
		if err != nil {
			_ = zipWriter.Close()
			cleanup()
			return AttachmentCollectionArchive{}, fmt.Errorf("writing attachment archive entry: %w", err)
		}
		if _, err := writer.Write(content); err != nil {
			_ = zipWriter.Close()
			cleanup()
			return AttachmentCollectionArchive{}, fmt.Errorf("writing attachment archive content: %w", err)
		}
	}
	if err := zipWriter.Close(); err != nil {
		cleanup()
		return AttachmentCollectionArchive{}, fmt.Errorf("finishing attachment archive: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		cleanup()
		return AttachmentCollectionArchive{}, fmt.Errorf("inspecting attachment archive: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(file.Name())
		return AttachmentCollectionArchive{}, fmt.Errorf("closing attachment archive: %w", err)
	}
	attachmentIDs := make([]string, 0, len(result.Items))
	for _, item := range result.Items {
		attachmentIDs = append(attachmentIDs, item.AttachmentID)
	}
	return AttachmentCollectionArchive{
		Path:          file.Name(),
		Filename:      fmt.Sprintf("openmailx-attachments-%s.zip", s.clock().UTC().Format("20060102-150405")),
		Size:          info.Size(),
		AttachmentIDs: attachmentIDs,
	}, nil
}

// ValidateAttachmentCollectionDownload applies the same result limits used by
// archive downloads so clients that save individual files enforce identical
// empty, truncation and size guardrails.
func (s *Service) ValidateAttachmentCollectionDownload(
	ctx context.Context,
	principal model.Principal,
	filter AttachmentCollectionFilter,
) (AttachmentCollectionResult, error) {
	result, err := s.prepareAttachmentCollectionDownload(ctx, principal, filter)
	if err != nil {
		return AttachmentCollectionResult{}, err
	}
	return result, nil
}

func (s *Service) prepareAttachmentCollectionDownload(
	ctx context.Context,
	principal model.Principal,
	filter AttachmentCollectionFilter,
) (AttachmentCollectionResult, error) {
	if principal.Kind != "user" {
		return AttachmentCollectionResult{}, apperrors.ErrForbidden
	}
	compiled, err := s.compileAttachmentCollectionFilter(ctx, principal, filter)
	if err != nil {
		return AttachmentCollectionResult{}, err
	}
	result, err := s.searchAttachmentCollection(ctx, principal, compiled)
	if err != nil {
		return AttachmentCollectionResult{}, err
	}
	if result.TotalCount == 0 {
		return AttachmentCollectionResult{}, apperrors.New(
			404, "ATTACHMENT_COLLECTION_EMPTY", "No attachments match these filters.",
		)
	}
	if result.Truncated {
		return AttachmentCollectionResult{}, apperrors.New(
			413, "ATTACHMENT_COLLECTION_TOO_MANY",
			"Too many attachments match. Narrow the filename patterns or source channels.",
		)
	}
	if result.TotalBytes > maxAttachmentCollectionArchiveBytes {
		return AttachmentCollectionResult{}, apperrors.New(
			413, "ATTACHMENT_COLLECTION_TOO_LARGE",
			"The selected attachments exceed the archive size limit. Narrow the filters.",
		)
	}
	return result, nil
}

func (s *Service) compileAttachmentCollectionFilter(
	ctx context.Context,
	principal model.Principal,
	filter AttachmentCollectionFilter,
) (compiledCollectionFilter, error) {
	patterns, err := normalizeAttachmentFilePatterns(filter.FilePatterns)
	if err != nil {
		return compiledCollectionFilter{}, err
	}
	keywords, err := normalizeAttachmentPatternList(
		filter.Keywords, "keywords", maxAttachmentCollectionPatterns,
	)
	if err != nil {
		return compiledCollectionFilter{}, err
	}
	senderEmails, err := normalizeAttachmentPatternList(
		filter.SenderEmails, "senderEmails", maxAttachmentCollectionPatterns,
	)
	if err != nil {
		return compiledCollectionFilter{}, err
	}
	attachmentIDs, err := normalizeAttachmentIDs(filter.AttachmentIDs)
	if err != nil {
		return compiledCollectionFilter{}, err
	}
	channels, err := s.resolveAttachmentChannels(ctx, principal, filter.SourceChannels)
	if err != nil {
		return compiledCollectionFilter{}, err
	}
	idSet := make(map[string]bool, len(attachmentIDs))
	for _, id := range attachmentIDs {
		idSet[id] = true
	}
	return compiledCollectionFilter{
		patterns:      patterns,
		keywords:      keywords,
		senderEmails:  senderEmails,
		attachmentIDs: idSet,
		channels:      channels,
	}, nil
}

func normalizeAttachmentFilePatterns(values []string) ([]string, error) {
	return normalizeAttachmentPatternList(values, "filePatterns", maxAttachmentCollectionPatterns)
}

func normalizeAttachmentPatternList(values []string, field string, maxCount int) ([]string, error) {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool)
	totalBytes := 0
	for _, value := range values {
		for _, segment := range strings.FieldsFunc(value, func(char rune) bool {
			return char == ',' || char == '，' || char == ';' || char == '；' || char == '\n' || char == '\r'
		}) {
			segment = strings.TrimSpace(segment)
			if segment == "" {
				continue
			}
			if utf8.RuneCountInString(segment) > maxAttachmentCollectionPatternRunes {
				return nil, invalidField(field, "Each condition must be at most 200 characters.")
			}
			if strings.ContainsRune(segment, '\x00') {
				return nil, invalidField(field, "Conditions contain an invalid character.")
			}
			totalBytes += len(segment)
			if totalBytes > maxAttachmentCollectionPatternBytes {
				return nil, invalidField(field, "Conditions are too long.")
			}
			lower := strings.ToLower(segment)
			if seen[lower] {
				continue
			}
			if len(result) >= maxCount {
				return nil, invalidField(field, fmt.Sprintf("Use at most %d conditions.", maxCount))
			}
			seen[lower] = true
			result = append(result, lower)
		}
	}
	return result, nil
}

func normalizeAttachmentIDs(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool)
	for _, raw := range values {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if len(id) > 200 || strings.ContainsRune(id, '\x00') {
			return nil, invalidField("attachmentIds", "One attachment identifier is invalid.")
		}
		if seen[id] {
			continue
		}
		if len(result) >= maxAttachmentCollectionSelectedIDs {
			return nil, invalidField("attachmentIds", fmt.Sprintf("Select at most %d attachments.", maxAttachmentCollectionSelectedIDs))
		}
		seen[id] = true
		result = append(result, id)
	}
	return result, nil
}

func (s *Service) resolveAttachmentChannels(
	ctx context.Context,
	principal model.Principal,
	values []string,
) (collectionChannels, error) {
	var result collectionChannels
	if len(values) == 0 {
		return result, nil
	}
	if len(values) > maxAttachmentCollectionChannels {
		return result, invalidField("sourceChannels", "Select at most 128 source channels.")
	}
	owner := ownerID(principal)
	accountSet := make(map[string]bool)
	folderAccount := make(map[string]string)
	rows, err := s.store.DB().QueryContext(ctx,
		"SELECT id FROM accounts WHERE owner_user_id = ?", owner)
	if err != nil {
		return result, fmt.Errorf("reading attachment source accounts: %w", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return result, fmt.Errorf("reading attachment source accounts: %w", err)
		}
		accountSet[id] = true
	}
	if err := rows.Close(); err != nil {
		return result, fmt.Errorf("closing attachment source account rows: %w", err)
	}
	folderRows, err := s.store.DB().QueryContext(ctx, `SELECT f.id, f.account_id
		FROM folders f JOIN accounts acct ON acct.id = f.account_id
		WHERE acct.owner_user_id = ?`, owner)
	if err != nil {
		return result, fmt.Errorf("reading attachment source folders: %w", err)
	}
	for folderRows.Next() {
		var folderID, accountID string
		if err := folderRows.Scan(&folderID, &accountID); err != nil {
			_ = folderRows.Close()
			return result, fmt.Errorf("reading attachment source folders: %w", err)
		}
		folderAccount[folderID] = accountID
	}
	if err := folderRows.Close(); err != nil {
		return result, fmt.Errorf("closing attachment source folder rows: %w", err)
	}

	accountSeen := make(map[string]bool)
	folderSeen := make(map[string]bool)
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || strings.EqualFold(value, "all") {
			// "all" includes everything and makes any other channel redundant.
			return collectionChannels{}, nil
		}
		kind, id, found := strings.Cut(value, ":")
		if !found || strings.TrimSpace(id) == "" {
			return result, invalidField("sourceChannels", "Use account:<id> or folder:<id> source channels.")
		}
		kind = strings.ToLower(strings.TrimSpace(kind))
		id = strings.TrimSpace(id)
		if len(id) > 200 {
			return result, invalidField("sourceChannels", "One source channel identifier is too long.")
		}
		switch kind {
		case "account":
			if !accountSet[id] {
				return result, invalidField("sourceChannels", "One or more selected sources are unavailable.")
			}
			if !principal.CanAccount(id) {
				return result, apperrors.ErrForbidden
			}
			if !accountSeen[id] {
				accountSeen[id] = true
				result.accountIDs = append(result.accountIDs, id)
			}
		case "folder":
			accountID, exists := folderAccount[id]
			if !exists {
				return result, invalidField("sourceChannels", "One or more selected sources are unavailable.")
			}
			if !principal.CanAccount(accountID) {
				return result, apperrors.ErrForbidden
			}
			if !folderSeen[id] {
				folderSeen[id] = true
				result.folderIDs = append(result.folderIDs, id)
			}
		default:
			return result, invalidField("sourceChannels", "Use account:<id> or folder:<id> source channels.")
		}
	}
	return result, nil
}

func (s *Service) searchAttachmentCollection(
	ctx context.Context,
	principal model.Principal,
	filter compiledCollectionFilter,
) (AttachmentCollectionResult, error) {
	result := AttachmentCollectionResult{Items: []AttachmentCollectionItem{}}
	query := attachmentCollectionItemSelect + " WHERE acct.owner_user_id = ?"
	args := []any{ownerID(principal)}
	if cutoff, limited := principal.ContentCutoff(); limited {
		query += " AND m.content_at >= ?"
		args = append(args, formatTime(cutoff))
	}
	if len(filter.attachmentIDs) > 0 && len(filter.attachmentIDs) <= 500 {
		ids := make([]string, 0, len(filter.attachmentIDs))
		for id := range filter.attachmentIDs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		query += " AND a.id IN (" + sqlPlaceholders(len(ids)) + ")"
		for _, id := range ids {
			args = append(args, id)
		}
	}
	var channelParts []string
	if len(filter.channels.accountIDs) > 0 {
		channelParts = append(channelParts, "m.account_id IN ("+sqlPlaceholders(len(filter.channels.accountIDs))+")")
		for _, id := range filter.channels.accountIDs {
			args = append(args, id)
		}
	}
	if len(filter.channels.folderIDs) > 0 {
		channelParts = append(channelParts, "m.folder_id IN ("+sqlPlaceholders(len(filter.channels.folderIDs))+")")
		for _, id := range filter.channels.folderIDs {
			args = append(args, id)
		}
	}
	if len(channelParts) > 0 {
		query += " AND (" + strings.Join(channelParts, " OR ") + ")"
	}
	query += " ORDER BY m.received_at DESC, a.id LIMIT ?"
	args = append(args, maxAttachmentCollectionScan+1)

	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return result, fmt.Errorf("searching attachment collection: %w", err)
	}
	defer rows.Close()
	scanned := 0
	for rows.Next() {
		scanned++
		if scanned > maxAttachmentCollectionScan {
			result.Truncated = true
			break
		}
		item, err := scanAttachmentCollectionItem(rows)
		if err != nil {
			return result, fmt.Errorf("reading attachment collection result: %w", err)
		}
		if !attachmentItemMatchesFilter(item, filter) {
			continue
		}
		if len(result.Items) >= maxAttachmentCollectionItems {
			result.Truncated = true
			break
		}
		result.Items = append(result.Items, item)
		result.TotalCount++
		result.TotalBytes += item.Size
	}
	if err := rows.Err(); err != nil {
		return result, fmt.Errorf("reading attachment collection result: %w", err)
	}
	if scanned > maxAttachmentCollectionScan {
		result.Truncated = true
	}
	return result, nil
}

func scanAttachmentCollectionItem(scanner interface{ Scan(...any) error }) (AttachmentCollectionItem, error) {
	var item AttachmentCollectionItem
	var fromJSON, receivedAt string
	if err := scanner.Scan(
		&item.AttachmentID, &item.Filename, &item.MimeType, &item.Size,
		&item.MessageID, &item.ThreadID, &item.Subject, &fromJSON, &receivedAt,
		&item.AccountID, &item.AccountName, &item.AccountEmail, &item.FolderID, &item.FolderName,
	); err != nil {
		return item, err
	}
	sender := decodeJSON[model.Participant](fromJSON)
	item.SenderName = sender.Name
	item.SenderEmail = sender.Address
	item.ReceivedAt = unixTime(receivedAt)
	return item, nil
}

func attachmentItemMatchesFilter(item AttachmentCollectionItem, filter compiledCollectionFilter) bool {
	if len(filter.attachmentIDs) > 0 && !filter.attachmentIDs[item.AttachmentID] {
		return false
	}
	if !filenameMatchesPatterns(item.Filename, filter.patterns) {
		return false
	}
	if len(filter.senderEmails) > 0 {
		sender := strings.ToLower(item.SenderEmail)
		matched := false
		for _, pattern := range filter.senderEmails {
			if filenameMatchesPattern(sender, pattern) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(filter.keywords) > 0 {
		fields := []string{
			item.Filename, item.Subject, item.SenderName, item.SenderEmail,
			item.AccountName, item.AccountEmail, item.FolderName,
		}
		matched := false
		for _, keyword := range filter.keywords {
			for _, field := range fields {
				if filenameMatchesPattern(strings.ToLower(field), keyword) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func (s *Service) attachmentCollectionContent(
	ctx context.Context,
	principal model.Principal,
	attachmentID string,
) ([]byte, error) {
	var content []byte
	err := s.store.DB().QueryRowContext(ctx, `SELECT a.content
		FROM mail_attachments a
		JOIN messages m ON m.id = a.message_id
		JOIN accounts acct ON acct.id = m.account_id
		WHERE a.id = ? AND acct.owner_user_id = ?`, attachmentID, ownerID(principal)).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperrors.New(409, "ATTACHMENT_COLLECTION_CHANGED", "An attachment changed while the archive was being built. Run the collection again.")
	}
	if err != nil {
		return nil, fmt.Errorf("reading attachment content: %w", err)
	}
	return content, nil
}

func filenameMatchesPatterns(filename string, patterns []string) bool {
	if len(patterns) == 0 {
		return true
	}
	lower := strings.ToLower(filename)
	for _, pattern := range patterns {
		if filenameMatchesPattern(lower, pattern) {
			return true
		}
	}
	return false
}

func filenameMatchesPattern(filename, pattern string) bool {
	if !strings.ContainsAny(pattern, "*?") {
		return strings.Contains(filename, pattern)
	}
	name := []rune(filename)
	glob := []rune(pattern)
	// A small wildcard matcher with backtracking for `*` and single-rune `?`.
	nameIndex, patternIndex := 0, 0
	starIndex, matchIndex := -1, 0
	for nameIndex < len(name) {
		switch {
		case patternIndex < len(glob) && (glob[patternIndex] == '?' || glob[patternIndex] == name[nameIndex]):
			nameIndex++
			patternIndex++
		case patternIndex < len(glob) && glob[patternIndex] == '*':
			starIndex = patternIndex
			matchIndex = nameIndex
			patternIndex++
		case starIndex >= 0:
			patternIndex = starIndex + 1
			matchIndex++
			nameIndex = matchIndex
		default:
			return false
		}
	}
	for patternIndex < len(glob) && glob[patternIndex] == '*' {
		patternIndex++
	}
	return patternIndex == len(glob)
}

func uniqueArchivePath(item AttachmentCollectionItem, used map[string]bool) string {
	accountLabel := firstNonEmpty(firstNonEmpty(strings.TrimSpace(item.AccountName), strings.TrimSpace(item.AccountEmail)), "account")
	accountSegment := safeArchiveSegment(accountLabel, "account")
	if email := strings.TrimSpace(item.AccountEmail); email != "" && !strings.EqualFold(email, accountLabel) {
		accountSegment = safeArchiveSegment(accountLabel+" ("+email+")", accountSegment)
	}
	folderSegment := safeArchiveSegment(strings.TrimSpace(item.FolderName), "folder")
	filename := safeArchiveSegment(strings.TrimSpace(item.Filename), "attachment")
	candidate := path.Join(accountSegment, folderSegment, filename)
	if !used[candidate] {
		used[candidate] = true
		return candidate
	}
	extension := path.Ext(filename)
	base := strings.TrimSuffix(filename, extension)
	for attempt := 2; ; attempt++ {
		candidate = path.Join(accountSegment, folderSegment, fmt.Sprintf("%s (%d)%s", base, attempt, extension))
		if !used[candidate] {
			used[candidate] = true
			return candidate
		}
	}
}

func safeArchiveSegment(value, fallback string) string {
	value = strings.TrimSpace(value)
	var builder strings.Builder
	for _, char := range value {
		if unicode.IsControl(char) || strings.ContainsRune(`/\<>:"|?*`, char) {
			builder.WriteRune('_')
			continue
		}
		builder.WriteRune(char)
	}
	clean := strings.Trim(builder.String(), " .")
	if clean == "" {
		clean = fallback
	}
	const maxRunes = 120
	if utf8.RuneCountInString(clean) > maxRunes {
		runes := []rune(clean)
		clean = string(runes[:maxRunes])
	}
	if clean == "." || clean == ".." {
		return fallback
	}
	return clean
}

func sqlPlaceholders(count int) string {
	if count <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", count), ",")
}
