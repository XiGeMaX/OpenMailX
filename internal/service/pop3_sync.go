package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
)

// pop3UIDValidity marks message_remote rows that belong to the synthetic POP3
// inbox cursor. POP3 has no server-side UIDVALIDITY; the constant keeps POP3
// mappings separate from IMAP cursors.
const pop3UIDValidity uint32 = 0x504f5033 // "POP3"

// syncPOP3Account downloads messages that have not been seen before into the
// local inbox. POP3 exposes a single inbox with no server-side folders, flags
// or IDLE; new mail arrives through the regular polling schedule.
func (s *Service) syncPOP3Account(
	ctx context.Context,
	accountID string,
	connection model.AccountConnection,
	credentials mailclient.Credentials,
	messageLimit int,
) error {
	if messageLimit < minMessagesPerRun || messageLimit > maxMessagesPerRun {
		messageLimit = defaultMessagesPerRun
	}
	now := s.clock()
	folder, err := s.ensurePOP3InboxMapping(ctx, accountID, now)
	if err != nil {
		return err
	}
	endpoint := mailclient.Endpoint{Host: connection.POP3Host, Port: connection.POP3Port, Security: connection.POP3Security}
	session, err := s.mailBackend.OpenPOP3(ctx, endpoint, credentials)
	if err != nil {
		return fmt.Errorf("opening POP3 mailbox: %w", err)
	}
	defer session.Close()
	remote, err := session.UIDL()
	if err != nil {
		return fmt.Errorf("listing POP3 messages: %w", err)
	}
	known, maxUID, err := s.pop3KnownUIDLs(ctx, accountID)
	if err != nil {
		return err
	}
	firstSync := len(known) == 0
	since := now.Add(-initialSyncWindow)
	routing := s.loadSpamRouting(ctx, accountID)
	imported := 0
	nextUID := maxUID + 1
	for _, message := range remote {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, exists := known[message.UIDL]; exists {
			continue
		}
		if imported >= messageLimit {
			break
		}
		raw, retrieveErr := session.Retrieve(message.Index)
		if retrieveErr != nil {
			return fmt.Errorf("retrieving POP3 message: %w", retrieveErr)
		}
		parsed, parseErr := mailclient.ParseMessage(raw, now)
		if parseErr != nil {
			continue
		}
		if firstSync && !parsed.Date.IsZero() && parsed.Date.Before(since) {
			// Messages older than the initial sync window are remembered by
			// UIDL so they are not downloaded again on every poll.
			if err := s.recordPOP3Message(ctx, accountID, message.UIDL, nextUID, ""); err != nil {
				return err
			}
			nextUID++
			continue
		}
		uid := nextUID
		nextUID++
		if err := s.importPOP3Message(ctx, accountID, folder, message.UIDL, uid, parsed, raw, routing, !firstSync); err != nil {
			return err
		}
		imported++
	}
	return nil
}

// ensurePOP3InboxMapping returns the local inbox folder with a POP3 mailbox
// mapping so message_remote rows and deletion guards can reference it.
func (s *Service) ensurePOP3InboxMapping(ctx context.Context, accountID string, now time.Time) (localMailFolder, error) {
	var folder localMailFolder
	err := s.store.DB().QueryRowContext(ctx, `SELECT f.id, f.name, f.role,
		COALESCE(mf.remote_name, ''), COALESCE(mf.delimiter, '/'), COALESCE(mf.special_use, ''),
		COALESCE(mf.uid_validity, 0), COALESCE(mf.last_uid, 0)
		FROM folders f LEFT JOIN mailbox_folders mf ON mf.folder_id = f.id
		WHERE f.account_id = ? AND f.role = 'inbox'`, accountID).Scan(
		&folder.ID, &folder.Name, &folder.Role, &folder.RemoteName, &folder.Delimiter,
		&folder.SpecialUse, &folder.UIDValidity, &folder.LastUID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return folder, errors.New("local inbox folder is missing")
	}
	if err != nil {
		return folder, fmt.Errorf("loading POP3 inbox folder: %w", err)
	}
	folder.HasMapping = folder.RemoteName != ""
	if !folder.HasMapping {
		if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO mailbox_folders(
			folder_id, account_id, remote_name, delimiter, special_use, uid_validity, last_uid, updated_at
		) VALUES (?, ?, 'INBOX', '/', '', ?, 0, ?)`,
			folder.ID, accountID, pop3UIDValidity, formatTime(now)); err != nil {
			return folder, fmt.Errorf("creating POP3 inbox mapping: %w", err)
		}
		folder.RemoteName = "INBOX"
		folder.Delimiter = "/"
		folder.UIDValidity = pop3UIDValidity
		folder.LastUID = 0
		folder.HasMapping = true
	} else if folder.UIDValidity != pop3UIDValidity {
		if _, err := s.store.DB().ExecContext(ctx, `UPDATE mailbox_folders SET remote_name = 'INBOX',
			delimiter = '/', special_use = '', uid_validity = ?, last_uid = 0, updated_at = ? WHERE folder_id = ?`,
			pop3UIDValidity, formatTime(now), folder.ID); err != nil {
			return folder, fmt.Errorf("resetting POP3 inbox mapping: %w", err)
		}
		folder.RemoteName = "INBOX"
		folder.UIDValidity = pop3UIDValidity
		folder.LastUID = 0
	}
	return folder, nil
}

func (s *Service) pop3KnownUIDLs(ctx context.Context, accountID string) (map[string]uint32, uint32, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT uidl, uid FROM pop3_messages WHERE account_id = ?`, accountID)
	if err != nil {
		return nil, 0, fmt.Errorf("loading POP3 message index: %w", err)
	}
	defer rows.Close()
	known := make(map[string]uint32)
	var maxUID uint32
	for rows.Next() {
		var uidl string
		var uid uint32
		if err := rows.Scan(&uidl, &uid); err != nil {
			return nil, 0, err
		}
		known[uidl] = uid
		if uid > maxUID {
			maxUID = uid
		}
	}
	return known, maxUID, rows.Err()
}

func (s *Service) recordPOP3Message(ctx context.Context, accountID, uidl string, uid uint32, messageID string) error {
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO pop3_messages(account_id, uidl, uid, message_id, created_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(account_id, uidl) DO NOTHING`,
		accountID, uidl, uid, messageID, formatTime(s.clock())); err != nil {
		return fmt.Errorf("recording POP3 message: %w", err)
	}
	return nil
}

func (s *Service) importPOP3Message(
	ctx context.Context,
	accountID string,
	folder localMailFolder,
	uidl string,
	uid uint32,
	parsed mailclient.ParsedMessage,
	raw []byte,
	routing spamRouting,
	notify bool,
) error {
	if s.remoteMessageWasDeleted(ctx, accountID, folder.ID, pop3UIDValidity, uid, parsed.MessageID) {
		return s.recordPOP3Message(ctx, accountID, uidl, uid, "")
	}
	destinationFolderID := routing.destination(folder, parsed)
	prepared := preparedRemoteMessage{
		remote: mailclient.RemoteMessage{
			UID: uid, Flags: []string{}, InternalDate: parsed.Date, Size: uint32(len(raw)), Raw: raw,
		},
		parsed:              parsed,
		destinationFolderID: destinationFolderID,
		filteredAsSpam:      folder.Role == "inbox" && destinationFolderID != folder.ID,
		notify:              notify && destinationFolderID == folder.ID,
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	results, err := s.importRemoteMessageBatchTx(ctx, tx, accountID, folder, pop3UIDValidity, []preparedRemoteMessage{prepared})
	if err != nil {
		return err
	}
	messageID := ""
	if len(results) > 0 {
		messageID = results[0].messageID
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO pop3_messages(account_id, uidl, uid, message_id, created_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(account_id, uidl) DO NOTHING`,
		accountID, uidl, uid, messageID, formatTime(s.clock())); err != nil {
		return fmt.Errorf("recording POP3 message: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, result := range results {
		s.dispatchRemoteImport(ctx, accountID, result)
	}
	return nil
}
