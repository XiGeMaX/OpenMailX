package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/security"
)

type externalDataEndpoints struct {
	calDAV  string
	cardDAV string
}

func defaultExternalDataEndpoints() externalDataEndpoints {
	return externalDataEndpoints{}
}

type externalSyncError struct {
	resource string
	status   int
}

func (e *externalSyncError) Error() string {
	return fmt.Sprintf("%s synchronization returned HTTP %d", e.resource, e.status)
}

type remoteCalendar struct {
	ID        string
	Name      string
	Color     string
	IsPrimary bool
	Events    []remoteCalendarEvent
}

type remoteCalendarEvent struct {
	ID        string
	Title     string
	Location  string
	StartsAt  time.Time
	EndsAt    time.Time
	AllDay    bool
	Attendees []string
	Notes     string
}

type remoteContact struct {
	ID      string
	Name    string
	Email   string
	Phone   string
	Company string
	Notes   string
}

func (s *Service) syncExternalData(ctx context.Context, accountID string, credentials mailclient.Credentials) error {
	account, err := s.accountByID(ctx, accountID)
	if err != nil {
		return err
	}
	if account.Provider != "imap" {
		return nil
	}
	if !containsString(account.Capabilities, "calendar") && !containsString(account.Capabilities, "contacts") {
		return nil
	}
	if containsString(account.Capabilities, "calendar") {
		calendars, err := s.fetchDAVCalendars(ctx, accountID, credentials)
		if err != nil {
			return fmt.Errorf("synchronizing calendar data: %w", err)
		}
		if err := s.storeRemoteCalendars(ctx, accountID, calendars); err != nil {
			return fmt.Errorf("storing calendar data: %w", err)
		}
	}
	if containsString(account.Capabilities, "contacts") {
		contacts, err := s.fetchDAVContacts(ctx, accountID, credentials)
		if err != nil {
			return fmt.Errorf("synchronizing contact data: %w", err)
		}
		if err := s.storeRemoteContacts(ctx, accountID, contacts); err != nil {
			return fmt.Errorf("storing contact data: %w", err)
		}
	}
	s.publishForAccount(ctx, accountID, "account.external-data.synced", map[string]string{"accountId": accountID})
	return nil
}

func (s *Service) storeRemoteCalendars(ctx context.Context, accountID string, calendars []remoteCalendar) error {
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.clock()
	hasPrimary := false
	for _, calendar := range calendars {
		hasPrimary = hasPrimary || calendar.IsPrimary
	}
	var existingPrimary string
	err = tx.QueryRowContext(ctx, `SELECT id FROM calendars WHERE account_id = ? ORDER BY is_primary DESC, rowid LIMIT 1`, accountID).Scan(&existingPrimary)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE calendars SET is_primary = 0 WHERE account_id = ?", accountID); err != nil {
		return err
	}
	for calendarIndex, calendar := range calendars {
		primary := calendar.IsPrimary || (!hasPrimary && calendarIndex == 0)
		localID, found, err := externalLocalID(ctx, tx, accountID, "calendar", "", calendar.ID)
		if err != nil {
			return err
		}
		if !found && calendar.IsPrimary && existingPrimary != "" {
			localID, found = existingPrimary, true
		}
		if !found {
			localID, err = security.NewID("cal")
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO calendars(id, account_id, name, color, is_primary)
				VALUES (?, ?, ?, ?, ?)`,
				localID, accountID, calendar.Name, calendar.Color, boolInt(primary)); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE calendars SET name = ?, color = ?, is_primary = ? WHERE id = ? AND account_id = ?`,
			calendar.Name, calendar.Color, boolInt(primary), localID, accountID); err != nil {
			return err
		}
		if err := putExternalMapping(ctx, tx, accountID, "calendar", "", calendar.ID, localID, now); err != nil {
			return err
		}
		if err := replaceRemoteEvents(ctx, tx, accountID, localID, calendar, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func replaceRemoteEvents(ctx context.Context, tx *sql.Tx, accountID, calendarID string, calendar remoteCalendar, now time.Time) error {
	seen := make(map[string]struct{}, len(calendar.Events))
	for _, event := range calendar.Events {
		seen[event.ID] = struct{}{}
		localID, found, err := externalLocalID(ctx, tx, accountID, "event", calendar.ID, event.ID)
		if err != nil {
			return err
		}
		if !found {
			localID, err = security.NewID("evt")
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO events(
				id, calendar_id, account_id, title, location, starts_at, ends_at,
				all_day, attendees, notes, content_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				localID, calendarID, accountID, event.Title, event.Location, formatTime(event.StartsAt),
				formatTime(event.EndsAt), boolInt(event.AllDay), encodeJSON(event.Attendees),
				event.Notes, formatTime(now)); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE events SET calendar_id = ?, account_id = ?, title = ?,
			location = ?, starts_at = ?, ends_at = ?, all_day = ?, attendees = ?, notes = ?, content_at = ?
			WHERE id = ?`,
			calendarID, accountID, event.Title, event.Location, formatTime(event.StartsAt),
			formatTime(event.EndsAt), boolInt(event.AllDay), encodeJSON(event.Attendees),
			event.Notes, formatTime(now), localID); err != nil {
			return err
		}
		if err := putExternalMapping(ctx, tx, accountID, "event", calendar.ID, event.ID, localID, now); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT remote_id, local_id FROM external_sync_records
		WHERE account_id = ? AND resource_type = 'event' AND container_id = ?`, accountID, calendar.ID)
	if err != nil {
		return err
	}
	type removedExternal struct {
		remoteID string
		localID  string
	}
	var removed []removedExternal
	for rows.Next() {
		var remoteID, localID string
		if err := rows.Scan(&remoteID, &localID); err != nil {
			rows.Close()
			return err
		}
		if _, exists := seen[remoteID]; !exists {
			removed = append(removed, removedExternal{remoteID: remoteID, localID: localID})
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range removed {
		if _, err := tx.ExecContext(ctx, "DELETE FROM events WHERE id = ? AND account_id = ?", item.localID, accountID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM external_sync_records
			WHERE account_id = ? AND resource_type = 'event' AND container_id = ? AND remote_id = ?`,
			accountID, calendar.ID, item.remoteID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) storeRemoteContacts(ctx context.Context, accountID string, contacts []remoteContact) error {
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var addressBookID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM address_books WHERE account_id = ? ORDER BY rowid LIMIT 1`, accountID).Scan(&addressBookID)
	if errors.Is(err, sql.ErrNoRows) {
		addressBookID, err = security.NewID("book")
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO address_books(id, account_id, name)
			SELECT ?, ?, name FROM accounts WHERE id = ?`, addressBookID, accountID, accountID)
	}
	if err != nil {
		return err
	}
	now := s.clock()
	seen := make(map[string]struct{}, len(contacts))
	for _, contact := range contacts {
		seen[contact.ID] = struct{}{}
		localID, found, err := externalLocalID(ctx, tx, accountID, "contact", "", contact.ID)
		if err != nil {
			return err
		}
		if !found {
			localID, err = security.NewID("contact")
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO contacts(
				id, address_book_id, account_id, name, email, phone, company, notes, tags, content_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '[]', ?)`,
				localID, addressBookID, accountID, contact.Name, contact.Email, contact.Phone,
				contact.Company, contact.Notes, formatTime(now)); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE contacts SET address_book_id = ?, name = ?, email = ?,
			phone = ?, company = ?, notes = ?, content_at = ? WHERE id = ? AND account_id = ?`,
			addressBookID, contact.Name, contact.Email, contact.Phone, contact.Company, contact.Notes,
			formatTime(now), localID, accountID); err != nil {
			return err
		}
		if err := putExternalMapping(ctx, tx, accountID, "contact", "", contact.ID, localID, now); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT remote_id, local_id FROM external_sync_records
		WHERE account_id = ? AND resource_type = 'contact' AND container_id = ''`, accountID)
	if err != nil {
		return err
	}
	type removedExternal struct {
		remoteID string
		localID  string
	}
	var removed []removedExternal
	for rows.Next() {
		var remoteID, localID string
		if err := rows.Scan(&remoteID, &localID); err != nil {
			rows.Close()
			return err
		}
		if _, exists := seen[remoteID]; !exists {
			removed = append(removed, removedExternal{remoteID: remoteID, localID: localID})
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range removed {
		if _, err := tx.ExecContext(ctx, "DELETE FROM contacts WHERE id = ? AND account_id = ?", item.localID, accountID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM external_sync_records
			WHERE account_id = ? AND resource_type = 'contact' AND container_id = '' AND remote_id = ?`,
			accountID, item.remoteID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func externalLocalID(ctx context.Context, tx *sql.Tx, accountID, resourceType, containerID, remoteID string) (string, bool, error) {
	var localID string
	err := tx.QueryRowContext(ctx, `SELECT local_id FROM external_sync_records
		WHERE account_id = ? AND resource_type = ? AND container_id = ? AND remote_id = ?`,
		accountID, resourceType, containerID, remoteID).Scan(&localID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return localID, err == nil, err
}

func putExternalMapping(ctx context.Context, tx *sql.Tx, accountID, resourceType, containerID, remoteID, localID string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO external_sync_records(
		account_id, resource_type, container_id, remote_id, local_id, updated_at
	) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(account_id, resource_type, container_id, remote_id)
	DO UPDATE SET local_id = excluded.local_id, updated_at = excluded.updated_at`,
		accountID, resourceType, containerID, remoteID, localID, formatTime(now))
	return err
}
