package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	netmail "net/mail"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

type ThreadPage struct {
	Items      []model.Thread `json:"items"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

type ThreadDetail struct {
	Thread   model.Thread    `json:"thread"`
	Messages []model.Message `json:"messages"`
}

const maxThreadPageLimit = 250

type ThreadListInput struct {
	AccountID string
	FolderID  string
	Role      string
	Query     string
	View      string
	Limit     int
	Cursor    string
}

type MarkAllThreadsReadInput struct {
	AccountID string `json:"accountId"`
	FolderID  string `json:"folderId"`
	Role      string `json:"role"`
	Query     string `json:"query"`
	View      string `json:"view"`
}

type MarkAllThreadsReadResult struct {
	Updated int `json:"updated"`
}

type UpdateThreadInput struct {
	IsRead       *bool   `json:"isRead"`
	IsFlagged    *bool   `json:"isFlagged"`
	FolderID     *string `json:"folderId"`
	SyncToServer *bool   `json:"syncToServer,omitempty"`
}

type UpdateAccountInput struct {
	Accent string `json:"accent"`
}

type CreateDraftInput struct {
	AccountID   string                `json:"accountId"`
	To          []model.Participant   `json:"to"`
	Cc          []model.Participant   `json:"cc"`
	Subject     string                `json:"subject"`
	Body        string                `json:"body"`
	BodyHTML    string                `json:"bodyHtml,omitempty"`
	ThreadID    string                `json:"threadId,omitempty"`
	DraftID     string                `json:"draftId,omitempty"`
	Attachments []SendAttachmentInput `json:"attachments,omitempty"`
}

type SendInput struct {
	AccountID      string                `json:"accountId"`
	To             []model.Participant   `json:"to"`
	Cc             []model.Participant   `json:"cc,omitempty"`
	Bcc            []model.Participant   `json:"bcc,omitempty"`
	Subject        string                `json:"subject"`
	Body           string                `json:"body"`
	BodyHTML       string                `json:"bodyHtml,omitempty"`
	ThreadID       string                `json:"threadId,omitempty"`
	DraftID        string                `json:"draftId,omitempty"`
	SendAt         *time.Time            `json:"sendAt,omitempty"`
	Attachments    []SendAttachmentInput `json:"attachments,omitempty"`
	IdempotencyKey string                `json:"-"`
}

type SearchHit struct {
	MessageID string    `json:"messageId"`
	ThreadID  string    `json:"threadId"`
	AccountID string    `json:"accountId"`
	Subject   string    `json:"subject"`
	Sender    string    `json:"sender"`
	Preview   string    `json:"preview"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Service) ListAccounts(ctx context.Context, principal model.Principal) ([]model.Account, error) {
	if err := s.require(principal, "mail.read"); err != nil && !principal.Can("calendar.read") {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, provider, name, email, status, accent, capabilities, created_at, updated_at
		FROM accounts WHERE owner_user_id = ? AND provider IN ('imap', 'microsoft', 'local') ORDER BY name`, ownerID(principal))
	if err != nil {
		return nil, fmt.Errorf("listing accounts: %w", err)
	}
	defer rows.Close()
	var accounts []model.Account
	for rows.Next() {
		var account model.Account
		var capabilities, created, updated string
		if err := rows.Scan(&account.ID, &account.Provider, &account.Name, &account.Email, &account.Status, &account.Accent, &capabilities, &created, &updated); err != nil {
			return nil, fmt.Errorf("scanning account: %w", err)
		}
		if !principal.CanAccount(account.ID) {
			continue
		}
		account.Capabilities = decodeJSON[[]string](capabilities)
		account.CreatedAt = unixTime(created)
		account.UpdatedAt = unixTime(updated)
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func (s *Service) CreateAccount(ctx context.Context, principal model.Principal, account model.Account) (model.Account, error) {
	if principal.Kind != "user" {
		return account, apperrors.ErrForbidden
	}
	if strings.TrimSpace(account.Name) == "" || strings.TrimSpace(account.Email) == "" {
		return account, apperrors.ErrInvalid
	}
	id, err := security.NewID("acct")
	if err != nil {
		return account, err
	}
	now := s.clock()
	account.ID = id
	if account.Provider == "" {
		account.Provider = "local"
	}
	if account.Status == "" {
		account.Status = "connected"
	}
	if account.Accent == "" {
		account.Accent = "#2864dc"
	}
	if len(account.Capabilities) == 0 {
		account.Capabilities = []string{"mail", "calendar", "contacts", "tasks"}
	}
	account.CreatedAt = now
	account.UpdatedAt = now
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return account, fmt.Errorf("starting account transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO accounts(id, owner_user_id, provider, name, email, status, accent, capabilities, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, account.ID, ownerID(principal), account.Provider, account.Name, account.Email, account.Status, account.Accent, encodeJSON(account.Capabilities), formatTime(now), formatTime(now)); err != nil {
		return account, fmt.Errorf("creating account: %w", err)
	}
	standardFolders := []struct{ name, role string }{
		{"Inbox", "inbox"}, {"Sent", "sent"}, {"Drafts", "drafts"}, {"Archive", "archive"}, {"Junk", "junk"}, {"Trash", "trash"},
	}
	for _, folder := range standardFolders {
		folderID, idErr := security.NewID("fld")
		if idErr != nil {
			return account, idErr
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO folders(id, account_id, name, role) VALUES (?, ?, ?, ?)`, folderID, account.ID, folder.name, folder.role); err != nil {
			return account, fmt.Errorf("creating folder: %w", err)
		}
	}
	for table, name := range map[string]string{"calendars": account.Name, "address_books": account.Name, "task_lists": account.Name} {
		itemID, idErr := security.NewID(map[string]string{"calendars": "cal", "address_books": "book", "task_lists": "list"}[table])
		if idErr != nil {
			return account, idErr
		}
		var query string
		switch table {
		case "calendars":
			query = "INSERT INTO calendars(id, account_id, name, color, is_primary) VALUES (?, ?, ?, '#2864dc', 1)"
		case "address_books":
			query = "INSERT INTO address_books(id, account_id, name) VALUES (?, ?, ?)"
		default:
			query = "INSERT INTO task_lists(id, account_id, name) VALUES (?, ?, ?)"
		}
		if _, err := tx.ExecContext(ctx, query, itemID, account.ID, name); err != nil {
			return account, fmt.Errorf("creating %s: %w", table, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return account, fmt.Errorf("committing account: %w", err)
	}
	s.audit(ctx, principal, "account.create", "account", account.ID, "succeeded", "")
	s.publish(principal, "account.created", map[string]string{"accountId": account.ID})
	return account, nil
}

func (s *Service) UpdateAccount(
	ctx context.Context,
	principal model.Principal,
	accountID string,
	input UpdateAccountInput,
) (model.Account, error) {
	if err := s.require(principal, "mail.write"); err != nil {
		return model.Account{}, err
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return model.Account{}, err
	}
	accent := strings.ToLower(strings.TrimSpace(input.Accent))
	if !validColour(accent) {
		return model.Account{}, invalidField("accent", "Choose a valid accent colour.")
	}
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx,
		`UPDATE accounts SET accent = ?, updated_at = ? WHERE id = ?`,
		accent, formatTime(now), accountID,
	); err != nil {
		return model.Account{}, fmt.Errorf("updating account accent: %w", err)
	}
	account, err := s.accountByID(ctx, accountID)
	if err != nil {
		return model.Account{}, err
	}
	s.audit(ctx, principal, "account.update", "account", accountID, "succeeded", "")
	s.publish(principal, "account.updated", map[string]string{"accountId": accountID})
	return account, nil
}

func (s *Service) DeleteLocalWorkspace(
	ctx context.Context,
	principal model.Principal,
	accountID string,
) error {
	if principal.Kind != "user" {
		return apperrors.ErrForbidden
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting workspace deletion: %w", err)
	}
	defer tx.Rollback()
	var provider string
	err = tx.QueryRowContext(ctx,
		"SELECT provider FROM accounts WHERE id = ? AND owner_user_id = ?",
		accountID, ownerID(principal),
	).Scan(&provider)
	if errors.Is(err, sql.ErrNoRows) {
		return apperrors.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("loading workspace for deletion: %w", err)
	}
	if provider != "local" {
		return apperrors.New(409, "ACCOUNT_NOT_DELETABLE", "Only personal workspaces can be deleted. Disconnect remote mail accounts instead.")
	}
	result, err := tx.ExecContext(ctx,
		"DELETE FROM accounts WHERE id = ? AND owner_user_id = ? AND provider = 'local'",
		accountID, ownerID(principal),
	)
	if err != nil {
		return fmt.Errorf("deleting personal workspace: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking personal workspace deletion: %w", err)
	}
	if affected != 1 {
		return apperrors.ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing personal workspace deletion: %w", err)
	}
	s.audit(ctx, principal, "account.delete", "account", accountID, "succeeded", "")
	s.publish(principal, "account.deleted", map[string]string{"accountId": accountID})
	return nil
}

func (s *Service) ListFolders(ctx context.Context, principal model.Principal, accountID string) ([]model.Folder, error) {
	if err := s.require(principal, "mail.read"); err != nil {
		return nil, err
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, account_id, name, role FROM folders WHERE account_id = ? ORDER BY CASE role
		WHEN 'inbox' THEN 0 WHEN 'sent' THEN 1 WHEN 'drafts' THEN 2 WHEN 'archive' THEN 3 WHEN 'junk' THEN 4 WHEN 'trash' THEN 5 ELSE 6 END, name`, accountID)
	if err != nil {
		return nil, fmt.Errorf("listing folders: %w", err)
	}
	defer rows.Close()
	var folders []model.Folder
	for rows.Next() {
		var folder model.Folder
		if err := rows.Scan(&folder.ID, &folder.AccountID, &folder.Name, &folder.Role); err != nil {
			return nil, err
		}
		messages, err := s.allowedMessages(ctx, principal, "m.folder_id = ?", folder.ID)
		if err != nil {
			return nil, err
		}
		folder.TotalCount = len(messages)
		for _, message := range messages {
			if !message.IsRead && !message.IsDraft {
				folder.UnreadCount++
			}
		}
		folders = append(folders, folder)
	}
	return folders, rows.Err()
}

func (s *Service) allowedMessages(ctx context.Context, principal model.Principal, where string, args ...any) ([]model.Message, error) {
	query := `SELECT m.id, m.thread_id, m.account_id, m.folder_id, m.from_json, m.to_json, m.cc_json, m.subject,
		m.preview, m.body, m.body_html, m.received_at, m.content_at, m.is_read, m.is_flagged, m.is_draft, m.attachments
		FROM messages m JOIN accounts a ON a.id = m.account_id WHERE ` + where + " AND a.owner_user_id = ?"
	queryArgs := append([]any(nil), args...)
	queryArgs = append(queryArgs, ownerID(principal))
	if cutoff, limited := principal.ContentCutoff(); limited {
		query += " AND m.content_at >= ?"
		queryArgs = append(queryArgs, formatTime(cutoff))
	}
	rows, err := s.store.DB().QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("loading messages: %w", err)
	}
	defer rows.Close()
	var messages []model.Message
	for rows.Next() {
		message, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		if principal.CanAccount(message.AccountID) {
			messages = append(messages, message)
		}
	}
	return messages, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanMessage(row scanner) (model.Message, error) {
	var message model.Message
	var fromJSON, toJSON, ccJSON, attachments, received, content string
	var read, flagged, draft int
	if err := row.Scan(&message.ID, &message.ThreadID, &message.AccountID, &message.FolderID, &fromJSON, &toJSON, &ccJSON, &message.Subject, &message.Preview, &message.Body, &message.BodyHTML, &received, &content, &read, &flagged, &draft, &attachments); err != nil {
		return message, fmt.Errorf("scanning message: %w", err)
	}
	message.From = decodeJSON[model.Participant](fromJSON)
	message.To = decodeJSON[[]model.Participant](toJSON)
	message.Cc = decodeJSON[[]model.Participant](ccJSON)
	message.Attachments = decodeJSON[[]model.Attachment](attachments)
	message.ReceivedAt = unixTime(received)
	message.ContentAt = unixTime(content)
	message.IsRead = read != 0
	message.IsFlagged = flagged != 0
	message.IsDraft = draft != 0
	return message, nil
}

func (s *Service) ListThreads(ctx context.Context, principal model.Principal, input ThreadListInput) (ThreadPage, error) {
	if err := s.require(principal, "mail.read"); err != nil {
		return ThreadPage{}, err
	}
	if input.Limit <= 0 || input.Limit > maxThreadPageLimit {
		input.Limit = 40
	}
	input.Query = strings.ToLower(strings.TrimSpace(input.Query))
	var (
		items []model.Thread
		err   error
	)
	if _, limited := principal.ContentCutoff(); input.Query == "" && !limited {
		items, err = s.listStoredThreads(ctx, principal, input, input.Limit+1)
	} else {
		items, err = s.listMatchingThreadsDetailed(ctx, principal, input, input.Limit+1)
	}
	if err != nil {
		return ThreadPage{}, err
	}
	page := ThreadPage{Items: items}
	if len(items) > input.Limit {
		page.Items = items[:input.Limit]
		last := page.Items[len(page.Items)-1]
		page.NextCursor = encodeCursor(last.ContentAt, last.ID)
	}
	if page.Items == nil {
		page.Items = []model.Thread{}
	}
	return page, nil
}

func (s *Service) listStoredThreads(
	ctx context.Context,
	principal model.Principal,
	input ThreadListInput,
	stopAfter int,
) ([]model.Thread, error) {
	query := `SELECT t.id, t.account_id, t.folder_id, t.subject, t.participants, t.preview,
		t.is_read, t.is_flagged, t.has_attachments, t.message_count, t.unread_count, t.content_at, t.updated_at
		FROM threads t
		JOIN accounts a ON a.id = t.account_id
		JOIN folders f ON f.id = t.folder_id
		WHERE a.owner_user_id = ?`
	args := []any{ownerID(principal)}
	if input.AccountID != "" {
		query += " AND t.account_id = ?"
		args = append(args, input.AccountID)
	}
	if input.FolderID != "" {
		query += " AND t.folder_id = ?"
		args = append(args, input.FolderID)
	}
	if input.Role != "" {
		query += " AND f.role = ?"
		args = append(args, input.Role)
	}
	switch input.View {
	case "unread":
		query += " AND t.unread_count > 0"
	case "flagged":
		query += " AND t.is_flagged = 1"
	case "attachments":
		query += " AND t.has_attachments = 1"
	}
	cursorTime, cursorID := decodeCursor(input.Cursor)
	if !cursorTime.IsZero() {
		query += " AND (t.content_at < ? OR (t.content_at = ? AND t.id < ?))"
		cursorStamp := formatTime(cursorTime)
		args = append(args, cursorStamp, cursorStamp, cursorID)
	}
	query += " ORDER BY t.content_at DESC, t.id DESC"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing thread summaries: %w", err)
	}
	defer rows.Close()
	items := make([]model.Thread, 0, stopAfter)
	for rows.Next() {
		thread, scanErr := scanThread(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if !principal.CanAccount(thread.AccountID) {
			continue
		}
		items = append(items, thread)
		if stopAfter > 0 && len(items) == stopAfter {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Service) listMatchingThreads(
	ctx context.Context,
	principal model.Principal,
	input ThreadListInput,
	stopAfter int,
) ([]model.Thread, error) {
	if _, limited := principal.ContentCutoff(); strings.TrimSpace(input.Query) == "" && !limited {
		return s.listStoredThreads(ctx, principal, input, stopAfter)
	}
	return s.listMatchingThreadsDetailed(ctx, principal, input, stopAfter)
}

func (s *Service) listMatchingThreadsDetailed(
	ctx context.Context,
	principal model.Principal,
	input ThreadListInput,
	stopAfter int,
) ([]model.Thread, error) {
	query := `SELECT t.id, t.account_id, t.folder_id, t.subject, t.participants, t.preview,
		t.is_read, t.is_flagged, t.has_attachments, t.message_count, t.unread_count, t.content_at, t.updated_at
		FROM threads t
		JOIN accounts a ON a.id = t.account_id
		JOIN folders f ON f.id = t.folder_id
		WHERE a.owner_user_id = ?`
	args := []any{ownerID(principal)}
	if input.AccountID != "" {
		query += " AND t.account_id = ?"
		args = append(args, input.AccountID)
	}
	if input.FolderID != "" {
		query += " AND t.folder_id = ?"
		args = append(args, input.FolderID)
	}
	if input.Role != "" {
		query += " AND f.role = ?"
		args = append(args, input.Role)
	}
	query += " ORDER BY t.content_at DESC, t.id DESC"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing threads: %w", err)
	}
	defer rows.Close()
	var candidates []model.Thread
	for rows.Next() {
		thread, err := scanThread(rows)
		if err != nil {
			return nil, err
		}
		if !principal.CanAccount(thread.AccountID) {
			continue
		}
		candidates = append(candidates, thread)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cursorTime, cursorID := decodeCursor(input.Cursor)
	normalizedQuery := strings.ToLower(strings.TrimSpace(input.Query))
	var items []model.Thread
	for _, thread := range candidates {
		messages, err := s.allowedMessages(ctx, principal, "m.thread_id = ?", thread.ID)
		if err != nil {
			return nil, err
		}
		if len(messages) == 0 {
			continue
		}
		sort.Slice(messages, func(i, j int) bool { return messages[i].ReceivedAt.Before(messages[j].ReceivedAt) })
		latest := messages[len(messages)-1]
		visible := rebuildThread(thread, messages, latest)
		if !matchesView(visible, input.View) || !matchesQuery(messages, normalizedQuery) {
			continue
		}
		if !cursorTime.IsZero() && (visible.ContentAt.After(cursorTime) || (visible.ContentAt.Equal(cursorTime) && visible.ID >= cursorID)) {
			continue
		}
		items = append(items, visible)
		if stopAfter > 0 && len(items) == stopAfter {
			break
		}
	}
	return items, nil
}

func (s *Service) MarkAllThreadsRead(
	ctx context.Context,
	principal model.Principal,
	input MarkAllThreadsReadInput,
) (MarkAllThreadsReadResult, error) {
	if err := s.require(principal, "mail.write"); err != nil {
		return MarkAllThreadsReadResult{}, err
	}
	threads, err := s.listMatchingThreads(ctx, principal, ThreadListInput{
		AccountID: input.AccountID,
		FolderID:  input.FolderID,
		Role:      input.Role,
		Query:     input.Query,
		View:      input.View,
	}, 0)
	if err != nil {
		return MarkAllThreadsReadResult{}, err
	}
	unread := make([]model.Thread, 0, len(threads))
	for _, thread := range threads {
		if !thread.IsRead {
			unread = append(unread, thread)
		}
	}
	result := MarkAllThreadsReadResult{Updated: len(unread)}
	if len(unread) == 0 {
		return result, nil
	}

	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return MarkAllThreadsReadResult{}, fmt.Errorf("starting mark-all-read update: %w", err)
	}
	for _, thread := range unread {
		if _, err := tx.ExecContext(ctx, `UPDATE threads
			SET is_read = 1, unread_count = 0
			WHERE id = ? AND account_id = ?`, thread.ID, thread.AccountID); err != nil {
			_ = tx.Rollback()
			return MarkAllThreadsReadResult{}, fmt.Errorf("marking thread read: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE messages
			SET is_read = 1
			WHERE thread_id = ? AND account_id = ?`, thread.ID, thread.AccountID); err != nil {
			_ = tx.Rollback()
			return MarkAllThreadsReadResult{}, fmt.Errorf("marking messages read: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return MarkAllThreadsReadResult{}, fmt.Errorf("committing mark-all-read update: %w", err)
	}

	read := true
	for _, thread := range unread {
		if err := s.queueThreadWriteback(ctx, thread.AccountID, thread.ID, UpdateThreadInput{IsRead: &read}); err != nil {
			return MarkAllThreadsReadResult{}, fmt.Errorf("queueing mark-all-read writeback: %w", err)
		}
	}
	s.audit(ctx, principal, "thread.mark_all_read", "thread", input.AccountID, "succeeded", "")
	s.publish(principal, "thread.updated", map[string]int{"updated": result.Updated})
	return result, nil
}

func scanThread(row scanner) (model.Thread, error) {
	var thread model.Thread
	var participants, content, updated string
	var read, flagged, attachments int
	if err := row.Scan(&thread.ID, &thread.AccountID, &thread.FolderID, &thread.Subject, &participants, &thread.Preview, &read, &flagged, &attachments, &thread.MessageCount, &thread.UnreadCount, &content, &updated); err != nil {
		return thread, fmt.Errorf("scanning thread: %w", err)
	}
	thread.Participants = decodeJSON[[]model.Participant](participants)
	thread.IsRead = read != 0
	thread.IsFlagged = flagged != 0
	thread.HasAttachments = attachments != 0
	thread.ContentAt = unixTime(content)
	thread.UpdatedAt = unixTime(updated)
	return thread, nil
}

func rebuildThread(original model.Thread, messages []model.Message, latest model.Message) model.Thread {
	thread := original
	thread.Subject = latest.Subject
	thread.Preview = latest.Preview
	thread.ContentAt = latest.ContentAt
	thread.MessageCount = len(messages)
	thread.UnreadCount = 0
	thread.IsRead = true
	thread.IsFlagged = false
	thread.HasAttachments = false
	seen := make(map[string]bool)
	thread.Participants = nil
	for _, message := range messages {
		if !message.IsRead && !message.IsDraft {
			thread.UnreadCount++
			thread.IsRead = false
		}
		thread.IsFlagged = thread.IsFlagged || message.IsFlagged
		thread.HasAttachments = thread.HasAttachments || len(message.Attachments) > 0
		for _, participant := range append([]model.Participant{message.From}, message.To...) {
			if participant.Address != "" && !seen[participant.Address] {
				seen[participant.Address] = true
				thread.Participants = append(thread.Participants, participant)
			}
		}
	}
	return thread
}

func matchesView(thread model.Thread, view string) bool {
	switch view {
	case "unread":
		return thread.UnreadCount > 0
	case "flagged":
		return thread.IsFlagged
	case "attachments":
		return thread.HasAttachments
	default:
		return true
	}
}

func matchesQuery(messages []model.Message, query string) bool {
	if query == "" {
		return true
	}
	for _, message := range messages {
		haystack := strings.ToLower(strings.Join([]string{message.Subject, message.Preview, message.Body, message.From.Name, message.From.Address}, " "))
		if strings.Contains(haystack, query) {
			return true
		}
	}
	return false
}

func encodeCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(formatTime(at) + "|" + id))
}

func decodeCursor(cursor string) (time.Time, string) {
	if cursor == "" {
		return time.Time{}, ""
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, ""
	}
	parts := strings.SplitN(string(decoded), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, ""
	}
	return unixTime(parts[0]), parts[1]
}

func (s *Service) GetThread(ctx context.Context, principal model.Principal, threadID string) (ThreadDetail, error) {
	if err := s.require(principal, "mail.read"); err != nil {
		return ThreadDetail{}, err
	}
	var thread model.Thread
	row := s.store.DB().QueryRowContext(ctx, `SELECT id, account_id, folder_id, subject, participants, preview, is_read, is_flagged, has_attachments, message_count, unread_count, content_at, updated_at FROM threads WHERE id = ?`, threadID)
	var err error
	thread, err = scanThread(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ThreadDetail{}, apperrors.ErrNotFound
		}
		return ThreadDetail{}, err
	}
	if err := s.requireAccount(ctx, principal, thread.AccountID); err != nil {
		return ThreadDetail{}, err
	}
	messages, err := s.allowedMessages(ctx, principal, "m.thread_id = ?", threadID)
	if err != nil {
		return ThreadDetail{}, err
	}
	if len(messages) == 0 {
		return ThreadDetail{}, apperrors.ErrNotFound
	}
	sort.Slice(messages, func(i, j int) bool { return messages[i].ReceivedAt.Before(messages[j].ReceivedAt) })
	thread = rebuildThread(thread, messages, messages[len(messages)-1])
	return ThreadDetail{Thread: thread, Messages: messages}, nil
}

func (s *Service) UpdateThread(ctx context.Context, principal model.Principal, threadID string, input UpdateThreadInput) (ThreadDetail, error) {
	if err := s.require(principal, "mail.write"); err != nil {
		return ThreadDetail{}, err
	}
	detail, err := s.GetThread(ctx, principal, threadID)
	if err != nil {
		return ThreadDetail{}, err
	}
	if input.FolderID != nil {
		var destinationRole string
		if err := s.store.DB().QueryRowContext(ctx, "SELECT role FROM folders WHERE id = ? AND account_id = ?", *input.FolderID, detail.Thread.AccountID).Scan(&destinationRole); err != nil {
			return ThreadDetail{}, apperrors.ErrInvalid
		}
		previousRole, err := s.folderRole(ctx, detail.Thread.FolderID)
		if err != nil {
			return ThreadDetail{}, err
		}
		tx, txErr := s.store.DB().BeginTx(ctx, nil)
		if txErr != nil {
			return ThreadDetail{}, fmt.Errorf("starting mail move: %w", txErr)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE threads SET folder_id = ? WHERE id = ?", *input.FolderID, threadID); err != nil {
			_ = tx.Rollback()
			return ThreadDetail{}, fmt.Errorf("moving thread: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE messages SET folder_id = ? WHERE thread_id = ?", *input.FolderID, threadID); err != nil {
			_ = tx.Rollback()
			return ThreadDetail{}, fmt.Errorf("moving messages: %w", err)
		}
		if *input.FolderID != detail.Thread.FolderID {
			if destinationRole == "trash" && previousRole != "trash" {
				syncToServer := true
				if input.SyncToServer != nil {
					syncToServer = *input.SyncToServer
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO thread_trash_state(
					thread_id, original_folder_id, sync_to_server, deleted_at
				) VALUES (?, ?, ?, ?) ON CONFLICT(thread_id) DO UPDATE SET
					original_folder_id = excluded.original_folder_id,
					sync_to_server = excluded.sync_to_server,
					deleted_at = excluded.deleted_at`,
					threadID, detail.Thread.FolderID, boolInt(syncToServer), formatTime(s.clock())); err != nil {
					_ = tx.Rollback()
					return ThreadDetail{}, fmt.Errorf("saving trash state: %w", err)
				}
			} else if previousRole == "trash" && destinationRole != "trash" {
				if _, err := tx.ExecContext(ctx, "DELETE FROM thread_trash_state WHERE thread_id = ?", threadID); err != nil {
					_ = tx.Rollback()
					return ThreadDetail{}, fmt.Errorf("clearing trash state: %w", err)
				}
			}
		}
		if err := tx.Commit(); err != nil {
			return ThreadDetail{}, fmt.Errorf("committing mail move: %w", err)
		}
	}
	if input.IsRead != nil {
		value := boolInt(*input.IsRead)
		if _, err := s.store.DB().ExecContext(ctx, "UPDATE threads SET is_read = ?, unread_count = CASE WHEN ? = 1 THEN 0 ELSE unread_count END WHERE id = ?", value, value, threadID); err != nil {
			return ThreadDetail{}, fmt.Errorf("updating read state: %w", err)
		}
		if _, err := s.store.DB().ExecContext(ctx, "UPDATE messages SET is_read = ? WHERE thread_id = ?", value, threadID); err != nil {
			return ThreadDetail{}, fmt.Errorf("updating message read state: %w", err)
		}
	}
	if input.IsFlagged != nil {
		value := boolInt(*input.IsFlagged)
		if _, err := s.store.DB().ExecContext(ctx, "UPDATE threads SET is_flagged = ? WHERE id = ?", value, threadID); err != nil {
			return ThreadDetail{}, fmt.Errorf("updating flag: %w", err)
		}
		if _, err := s.store.DB().ExecContext(ctx, "UPDATE messages SET is_flagged = ? WHERE thread_id = ?", value, threadID); err != nil {
			return ThreadDetail{}, fmt.Errorf("updating message flag: %w", err)
		}
	}
	if err := s.queueThreadWriteback(ctx, detail.Thread.AccountID, threadID, input); err != nil {
		return ThreadDetail{}, fmt.Errorf("queueing mail writeback: %w", err)
	}
	s.audit(ctx, principal, "thread.update", "thread", threadID, "succeeded", "")
	s.publish(principal, "thread.updated", map[string]string{"threadId": threadID})
	return s.GetThread(ctx, principal, threadID)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (s *Service) CreateDraft(ctx context.Context, principal model.Principal, input CreateDraftInput) (model.Message, error) {
	if err := s.require(principal, "mail.create"); err != nil {
		return model.Message{}, err
	}
	if err := s.requireAccount(ctx, principal, input.AccountID); err != nil {
		return model.Message{}, err
	}
	body, bodyHTML, err := normalizeComposeBody(input.Body, input.BodyHTML)
	if err != nil {
		return model.Message{}, err
	}
	decodedAttachments, err := decodeSendAttachments(input.Attachments)
	if err != nil {
		return model.Message{}, err
	}
	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.Message{}, err
	}
	defer tx.Rollback()
	threadID := input.ThreadID
	messageID := input.DraftID
	folderID := ""
	if err := tx.QueryRowContext(ctx, "SELECT id FROM folders WHERE account_id = ? AND role = 'drafts'", input.AccountID).Scan(&folderID); err != nil {
		return model.Message{}, apperrors.ErrInvalid
	}
	if messageID != "" {
		var existingThread, existingAccount string
		var isDraft int
		if err := tx.QueryRowContext(ctx, "SELECT thread_id, account_id, is_draft FROM messages WHERE id = ?", messageID).Scan(&existingThread, &existingAccount, &isDraft); err != nil || existingAccount != input.AccountID || isDraft == 0 {
			return model.Message{}, apperrors.ErrInvalid
		}
		if threadID != "" && threadID != existingThread {
			return model.Message{}, apperrors.ErrInvalid
		}
		threadID = existingThread
	}
	if threadID == "" {
		threadID, err = security.NewID("thr")
		if err != nil {
			return model.Message{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO threads(id, account_id, folder_id, subject, participants, preview, is_read, is_flagged, has_attachments, message_count, unread_count, content_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, 0, 0, 0, 0, ?, ?)`, threadID, input.AccountID, folderID, input.Subject, encodeJSON(input.To), truncate(body, 140), formatTime(now), formatTime(now)); err != nil {
			return model.Message{}, fmt.Errorf("creating draft thread: %w", err)
		}
	} else {
		var threadAccount string
		if err := tx.QueryRowContext(ctx, "SELECT account_id FROM threads WHERE id = ?", threadID).Scan(&threadAccount); err != nil || threadAccount != input.AccountID {
			return model.Message{}, apperrors.ErrInvalid
		}
	}
	if messageID == "" {
		messageID, err = security.NewID("msg")
		if err != nil {
			return model.Message{}, err
		}
	}
	account, err := s.accountByID(ctx, input.AccountID)
	if err != nil {
		return model.Message{}, err
	}
	from := model.Participant{Name: account.Name, Address: account.Email}
	metadata := attachmentModels(decodedAttachments)
	if input.DraftID == "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages(id, thread_id, account_id, folder_id, from_json, to_json, cc_json, subject, preview, body, body_html, received_at, content_at, is_read, is_flagged, is_draft, attachments)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 0, 1, ?)`,
			messageID, threadID, input.AccountID, folderID, encodeJSON(from), encodeJSON(input.To), encodeJSON(input.Cc),
			input.Subject, truncate(body, 140), body, bodyHTML, formatTime(now), formatTime(now), encodeJSON(metadata)); err != nil {
			return model.Message{}, fmt.Errorf("creating draft: %w", err)
		}
	} else {
		result, updateErr := tx.ExecContext(ctx, `UPDATE messages SET folder_id = ?, from_json = ?, to_json = ?, cc_json = ?,
			subject = ?, preview = ?, body = ?, body_html = ?, received_at = ?, content_at = ?, attachments = ?
			WHERE id = ? AND account_id = ? AND is_draft = 1`,
			folderID, encodeJSON(from), encodeJSON(input.To), encodeJSON(input.Cc), input.Subject, truncate(body, 140),
			body, bodyHTML, formatTime(now), formatTime(now), encodeJSON(metadata), messageID, input.AccountID)
		if updateErr != nil {
			return model.Message{}, fmt.Errorf("updating draft: %w", updateErr)
		}
		if affected, _ := result.RowsAffected(); affected == 0 {
			return model.Message{}, apperrors.ErrInvalid
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM mail_attachments WHERE message_id = ?", messageID); err != nil {
			return model.Message{}, fmt.Errorf("replacing draft attachments: %w", err)
		}
	}
	for _, attachment := range decodedAttachments {
		if _, err := tx.ExecContext(ctx, `INSERT INTO mail_attachments(
			id, message_id, account_id, filename, mime_type, content_id, size, sha256, content, created_at
		) VALUES (?, ?, ?, ?, ?, '', ?, ?, ?, ?)`,
			attachment.ID, messageID, input.AccountID, attachment.Filename, attachment.MimeType,
			len(attachment.Content), attachment.SHA256, attachment.Content, formatTime(now)); err != nil {
			return model.Message{}, fmt.Errorf("storing draft attachment: %w", err)
		}
	}
	if err := recomputeThread(ctx, tx, threadID, now); err != nil {
		return model.Message{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE threads SET folder_id = ?, content_at = ?, updated_at = ? WHERE id = ?",
		folderID, formatTime(now), formatTime(now), threadID); err != nil {
		return model.Message{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.Message{}, err
	}
	eventType := "draft.created"
	if input.DraftID != "" {
		eventType = "draft.updated"
	}
	s.publish(principal, eventType, map[string]string{"messageId": messageID})
	return model.Message{ID: messageID, ThreadID: threadID, AccountID: input.AccountID, FolderID: folderID, From: from, To: input.To, Cc: input.Cc, Subject: input.Subject, Preview: truncate(body, 140), Body: body, BodyHTML: bodyHTML, ReceivedAt: now, ContentAt: now, IsRead: true, IsDraft: true, Attachments: metadata}, nil
}

func normalizeComposeBody(body, bodyHTML string) (string, string, error) {
	if len(bodyHTML) > 2<<20 {
		return "", "", apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "bodyHtml"})
	}
	safeHTML, derivedText := mailclient.SanitizeRichText(bodyHTML)
	body = strings.TrimRight(body, " \t\r\n")
	if strings.TrimSpace(body) == "" && derivedText != "" {
		body = derivedText
	}
	return body, safeHTML, nil
}

func refreshThreadTotals(ctx context.Context, tx *sql.Tx, threadID string, now time.Time, sent bool) error {
	var count, unread int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*), SUM(CASE WHEN is_read = 0 AND is_draft = 0 THEN 1 ELSE 0 END) FROM messages WHERE thread_id = ?", threadID).Scan(&count, &unread); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE threads SET message_count = ?, unread_count = ?, is_read = ?, updated_at = ? WHERE id = ?", count, unread, boolInt(unread == 0), formatTime(now), threadID); err != nil {
		return err
	}
	if sent {
		if _, err := tx.ExecContext(ctx, "UPDATE threads SET content_at = ? WHERE id = ?", formatTime(now), threadID); err != nil {
			return err
		}
	}
	return nil
}

func truncate(value string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(value), " "))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "..."
}

func (s *Service) Send(ctx context.Context, principal model.Principal, input SendInput) (model.OutboxItem, error) {
	if err := s.require(principal, "mail.send"); err != nil {
		return model.OutboxItem{}, err
	}
	if err := s.requireAccount(ctx, principal, input.AccountID); err != nil {
		return model.OutboxItem{}, err
	}
	if len(input.To) == 0 || strings.TrimSpace(input.Subject) == "" {
		return model.OutboxItem{}, apperrors.ErrInvalid
	}
	var err error
	if input.To, err = normalizeSendParticipants(input.To, "to"); err != nil {
		return model.OutboxItem{}, err
	}
	if input.Cc, err = normalizeSendParticipants(input.Cc, "cc"); err != nil {
		return model.OutboxItem{}, err
	}
	if input.Bcc, err = normalizeSendParticipants(input.Bcc, "bcc"); err != nil {
		return model.OutboxItem{}, err
	}
	if len(input.To)+len(input.Cc)+len(input.Bcc) > 100 {
		return model.OutboxItem{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "recipients"})
	}
	if input.IdempotencyKey == "" {
		return model.OutboxItem{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "Idempotency-Key"})
	}
	body, bodyHTML, err := normalizeComposeBody(input.Body, input.BodyHTML)
	if err != nil {
		return model.OutboxItem{}, err
	}
	input.Body = body
	input.BodyHTML = bodyHTML
	decodedAttachments, err := decodeSendAttachments(input.Attachments)
	if err != nil {
		return model.OutboxItem{}, err
	}
	callerScope := principal.Kind + ":" + principal.ID
	requestHash := hashSend(input)
	if existing, ok := s.findOutboxByKey(ctx, callerScope, input.IdempotencyKey); ok {
		if existing.requestHash != requestHash {
			return model.OutboxItem{}, apperrors.New(409, "IDEMPOTENCY_KEY_REUSED", "The idempotency key was used for a different message.")
		}
		return existing.item, nil
	}
	now := s.clock()
	sendAt := now
	if input.SendAt != nil {
		sendAt = input.SendAt.UTC()
		if sendAt.Before(now.Add(30*time.Second)) || sendAt.After(now.Add(30*24*time.Hour)) {
			return model.OutboxItem{}, apperrors.New(422, "INVALID_SEND_TIME", "Scheduled sends must be between 30 seconds and 30 days from now.")
		}
	}
	if err := s.requireSendApproval(ctx, principal, input, decodedAttachments); err != nil {
		return model.OutboxItem{}, err
	}
	itemID, err := security.NewID("send")
	if err != nil {
		return model.OutboxItem{}, err
	}
	item := model.OutboxItem{
		ID: itemID, AccountID: input.AccountID, ThreadID: input.ThreadID,
		To: input.To, Cc: input.Cc, Bcc: input.Bcc, Subject: input.Subject, Body: input.Body, BodyHTML: input.BodyHTML,
		Status: "queued", IdempotencyKey: input.IdempotencyKey, SendAt: sendAt,
		CreatedAt: now, UpdatedAt: now, Attachments: attachmentModels(decodedAttachments),
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.OutboxItem{}, fmt.Errorf("starting send claim: %w", err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO outbox(id, account_id, thread_id, to_json, cc_json, bcc_json,
		subject, body, body_html, status, caller_scope, idempotency_key, request_hash, send_at, created_at, error, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?)`,
		item.ID, item.AccountID, item.ThreadID, encodeJSON(item.To), encodeJSON(item.Cc), encodeJSON(item.Bcc),
		item.Subject, item.Body, item.BodyHTML, item.Status, callerScope, item.IdempotencyKey, requestHash,
		formatTime(item.SendAt), formatTime(item.CreatedAt), formatTime(item.UpdatedAt))
	if err != nil {
		_ = tx.Rollback()
		if existing, ok := s.findOutboxByKey(ctx, callerScope, input.IdempotencyKey); ok {
			if existing.requestHash != requestHash {
				return model.OutboxItem{}, apperrors.New(409, "IDEMPOTENCY_KEY_REUSED", "The idempotency key was used for a different message.")
			}
			return existing.item, nil
		}
		return model.OutboxItem{}, fmt.Errorf("claiming send intent: %w", err)
	}
	for _, attachment := range decodedAttachments {
		if _, err := tx.ExecContext(ctx, `INSERT INTO outbox_attachments(
			id, outbox_id, filename, mime_type, size, sha256, content, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			attachment.ID, item.ID, attachment.Filename, attachment.MimeType,
			len(attachment.Content), attachment.SHA256, attachment.Content, formatTime(now)); err != nil {
			return model.OutboxItem{}, fmt.Errorf("storing outbox attachment: %w", err)
		}
	}
	if input.DraftID != "" {
		if err := deleteSentDraft(ctx, tx, input.AccountID, input.DraftID, now); err != nil {
			return model.OutboxItem{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return model.OutboxItem{}, fmt.Errorf("committing send intent: %w", err)
	}
	account, err := s.accountByID(ctx, input.AccountID)
	if err != nil {
		return item, err
	}
	if input.SendAt == nil && account.Provider == "local" {
		item, err = s.deliverLocal(ctx, account, item)
		if err != nil {
			return model.OutboxItem{}, err
		}
	}
	if item.Status == "queued" {
		s.signalWorker()
	}
	s.consumeSendApproval(ctx, principal, input)
	s.audit(ctx, principal, "mail.send", "outbox", item.ID, item.Status, "")
	s.publish(principal, "outbox.updated", item)
	return item, nil
}

func normalizeSendParticipants(
	participants []model.Participant,
	field string,
) ([]model.Participant, error) {
	if len(participants) == 0 {
		return []model.Participant{}, nil
	}
	normalized := make([]model.Participant, 0, len(participants))
	for _, participant := range participants {
		rawAddress := strings.TrimSpace(participant.Address)
		if rawAddress == "" || len(rawAddress) > 512 || len([]rune(participant.Name)) > 256 {
			return nil, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": field})
		}
		parsed, err := netmail.ParseAddress(rawAddress)
		if err != nil || parsed.Address == "" || len(parsed.Address) > 254 {
			return nil, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": field})
		}
		name := strings.TrimSpace(participant.Name)
		if name == "" {
			name = strings.TrimSpace(parsed.Name)
		}
		if strings.ContainsAny(name, "\r\n") {
			return nil, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": field})
		}
		normalized = append(normalized, model.Participant{
			Name:    name,
			Address: parsed.Address,
		})
	}
	return normalized, nil
}

func hashSend(input SendInput) string {
	payload, _ := json.Marshal(struct {
		AccountID               string
		To, Cc, Bcc             any
		Subject, Body, BodyHTML string
		ThreadID, DraftID       string
		SendAt                  any
		Attachments             []SendAttachmentInput
	}{input.AccountID, input.To, input.Cc, input.Bcc, input.Subject, input.Body, input.BodyHTML, input.ThreadID, input.DraftID, input.SendAt, input.Attachments})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func deleteSentDraft(ctx context.Context, tx *sql.Tx, accountID, draftID string, now time.Time) error {
	var threadID string
	var isDraft int
	err := tx.QueryRowContext(ctx, "SELECT thread_id, is_draft FROM messages WHERE id = ? AND account_id = ?",
		draftID, accountID).Scan(&threadID, &isDraft)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if isDraft == 0 {
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "draftId"})
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM messages WHERE id = ? AND account_id = ? AND is_draft = 1", draftID, accountID); err != nil {
		return err
	}
	return recomputeThread(ctx, tx, threadID, now)
}

type storedOutbox struct {
	item        model.OutboxItem
	requestHash string
}

func (s *Service) findOutboxByKey(ctx context.Context, callerScope, key string) (storedOutbox, bool) {
	var result storedOutbox
	var toJSON, ccJSON, bccJSON, sendAt, created, updated string
	err := s.store.DB().QueryRowContext(ctx, `SELECT id, account_id, thread_id, to_json, cc_json, bcc_json,
		subject, body, body_html, status, idempotency_key, request_hash, send_at, created_at, error, attempts, updated_at
		FROM outbox WHERE caller_scope = ? AND idempotency_key = ?`, callerScope, key).Scan(
		&result.item.ID, &result.item.AccountID, &result.item.ThreadID, &toJSON, &ccJSON, &bccJSON,
		&result.item.Subject, &result.item.Body, &result.item.BodyHTML, &result.item.Status, &result.item.IdempotencyKey,
		&result.requestHash, &sendAt, &created, &result.item.Error, &result.item.Attempts, &updated,
	)
	if err != nil {
		return result, false
	}
	result.item.To = decodeJSON[[]model.Participant](toJSON)
	result.item.Cc = decodeJSON[[]model.Participant](ccJSON)
	result.item.Bcc = decodeJSON[[]model.Participant](bccJSON)
	result.item.SendAt = unixTime(sendAt)
	result.item.CreatedAt = unixTime(created)
	result.item.UpdatedAt = unixTime(updated)
	if attachments, attachmentErr := s.outboxAttachments(ctx, result.item.ID, false); attachmentErr == nil {
		result.item.Attachments = attachmentModels(attachments)
	}
	return result, true
}

func (s *Service) deliverLocal(ctx context.Context, account model.Account, item model.OutboxItem) (model.OutboxItem, error) {
	attachments, err := s.outboxAttachments(ctx, item.ID, true)
	if err != nil {
		return item, err
	}
	if err := s.recordDeliveredMessage(ctx, account, item, attachments, "", ""); err != nil {
		return item, err
	}
	item.Status = "sent"
	item.Error = ""
	item.Attachments = attachmentModels(attachments)
	return item, nil
}

func (s *Service) accountByID(ctx context.Context, accountID string) (model.Account, error) {
	var account model.Account
	var capabilities, created, updated string
	err := s.store.DB().QueryRowContext(ctx, `SELECT id, provider, name, email, status, accent, capabilities, created_at, updated_at FROM accounts WHERE id = ?`, accountID).Scan(&account.ID, &account.Provider, &account.Name, &account.Email, &account.Status, &account.Accent, &capabilities, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return account, apperrors.ErrNotFound
	}
	if err != nil {
		return account, err
	}
	account.Capabilities = decodeJSON[[]string](capabilities)
	account.CreatedAt = unixTime(created)
	account.UpdatedAt = unixTime(updated)
	return account, nil
}

func (s *Service) Search(ctx context.Context, principal model.Principal, query, accountID string, limit int) (ThreadPage, error) {
	if err := s.require(principal, "mail.read"); err != nil {
		return ThreadPage{}, err
	}
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	return s.ListThreads(ctx, principal, ThreadListInput{AccountID: accountID, Query: query, Limit: limit})
}

func (s *Service) ListOutbox(ctx context.Context, principal model.Principal) ([]model.OutboxItem, error) {
	if err := s.require(principal, "mail.read"); err != nil {
		return nil, err
	}
	if principal.Kind == "mcp" && principal.Tier != model.TierComplete {
		return []model.OutboxItem{}, nil
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT o.id FROM outbox o
		JOIN accounts a ON a.id = o.account_id WHERE a.owner_user_id = ? ORDER BY o.created_at DESC LIMIT 100`, ownerID(principal))
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var items []model.OutboxItem
	for _, id := range ids {
		item, _, err := s.loadOutboxItem(ctx, id)
		if err != nil {
			return nil, err
		}
		if !principal.CanAccount(item.AccountID) {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func parseLimit(raw string) int {
	value, _ := strconv.Atoi(raw)
	return value
}
