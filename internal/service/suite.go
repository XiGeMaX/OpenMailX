package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

type CreateEventInput struct {
	CalendarID string    `json:"calendarId"`
	Title      string    `json:"title"`
	Location   string    `json:"location,omitempty"`
	StartsAt   time.Time `json:"startsAt"`
	EndsAt     time.Time `json:"endsAt"`
	AllDay     bool      `json:"allDay"`
	Attendees  []string  `json:"attendees,omitempty"`
	Notes      string    `json:"notes,omitempty"`
}

type UpdateEventInput struct {
	Title     *string    `json:"title,omitempty"`
	Location  *string    `json:"location,omitempty"`
	StartsAt  *time.Time `json:"startsAt,omitempty"`
	EndsAt    *time.Time `json:"endsAt,omitempty"`
	Attendees []string   `json:"attendees,omitempty"`
	Notes     *string    `json:"notes,omitempty"`
}

type CreateContactInput struct {
	AddressBookID string   `json:"addressBookId"`
	Name          string   `json:"name"`
	Email         string   `json:"email"`
	Phone         string   `json:"phone,omitempty"`
	Company       string   `json:"company,omitempty"`
	Notes         string   `json:"notes,omitempty"`
	Tags          []string `json:"tags,omitempty"`
}

type UpdateContactInput struct {
	Name    *string   `json:"name,omitempty"`
	Email   *string   `json:"email,omitempty"`
	Phone   *string   `json:"phone,omitempty"`
	Company *string   `json:"company,omitempty"`
	Notes   *string   `json:"notes,omitempty"`
	Tags    *[]string `json:"tags,omitempty"`
}

type CreateTaskInput struct {
	TaskListID string     `json:"taskListId"`
	Title      string     `json:"title"`
	Notes      string     `json:"notes,omitempty"`
	DueAt      *time.Time `json:"dueAt,omitempty"`
}

type UpdateTaskInput struct {
	Title       *string    `json:"title,omitempty"`
	Notes       *string    `json:"notes,omitempty"`
	DueAt       *time.Time `json:"dueAt,omitempty"`
	IsCompleted *bool      `json:"isCompleted,omitempty"`
}

func (s *Service) ListCalendars(ctx context.Context, principal model.Principal) ([]model.Calendar, error) {
	if err := s.require(principal, "calendar.read"); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT c.id, c.account_id, c.name, c.color, c.is_primary
		FROM calendars c JOIN accounts a ON a.id = c.account_id
		WHERE a.owner_user_id = ? ORDER BY c.name`, ownerID(principal))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.Calendar
	for rows.Next() {
		var calendar model.Calendar
		var primary int
		if err := rows.Scan(&calendar.ID, &calendar.AccountID, &calendar.Name, &calendar.Color, &primary); err != nil {
			return nil, err
		}
		if !principal.CanAccount(calendar.AccountID) {
			continue
		}
		calendar.IsPrimary = primary != 0
		result = append(result, calendar)
	}
	return result, rows.Err()
}

func (s *Service) ListEvents(ctx context.Context, principal model.Principal, accountID string) ([]model.Event, error) {
	if err := s.require(principal, "calendar.read"); err != nil {
		return nil, err
	}
	result, err := s.listLocalEvents(ctx, principal, accountID)
	if err != nil {
		return nil, err
	}
	imported, err := s.listImportedEvents(ctx, principal, accountID)
	if err != nil {
		return nil, err
	}
	result = append(result, imported...)
	sort.SliceStable(result, func(left, right int) bool {
		if result[left].StartsAt.Equal(result[right].StartsAt) {
			return result[left].Title < result[right].Title
		}
		return result[left].StartsAt.Before(result[right].StartsAt)
	})
	return result, nil
}

func (s *Service) listLocalEvents(ctx context.Context, principal model.Principal, accountID string) ([]model.Event, error) {
	query := `SELECT e.id, e.calendar_id, e.account_id, e.title, e.location, e.starts_at, e.ends_at,
		e.all_day, e.attendees, e.notes, e.content_at
		FROM events e JOIN accounts a ON a.id = e.account_id WHERE a.owner_user_id = ?`
	args := []any{ownerID(principal)}
	if accountID != "" {
		query += " AND e.account_id = ?"
		args = append(args, accountID)
	}
	if cutoff, limited := principal.ContentCutoff(); limited {
		query += " AND e.content_at >= ?"
		args = append(args, formatTime(cutoff))
	}
	query += " ORDER BY e.starts_at"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var result []model.Event
	for rows.Next() {
		var event model.Event
		var starts, ends, content, attendees string
		var allDay int
		if err := rows.Scan(&event.ID, &event.CalendarID, &event.AccountID, &event.Title, &event.Location, &starts, &ends, &allDay, &attendees, &event.Notes, &content); err != nil {
			return nil, err
		}
		if !principal.CanAccount(event.AccountID) {
			continue
		}
		event.StartsAt, event.EndsAt, event.ContentAt = unixTime(starts), unixTime(ends), unixTime(content)
		event.AllDay = allDay != 0
		event.Attendees = decodeJSON[[]string](attendees)
		result = append(result, event)
	}
	err = rows.Err()
	_ = rows.Close()
	return result, err
}

func (s *Service) listImportedEvents(ctx context.Context, principal model.Principal, accountID string) ([]model.Event, error) {
	query := `SELECT e.id, e.subscription_id, e.calendar_id, e.account_id, e.title, e.location,
		e.starts_at, e.ends_at, e.all_day, e.attendees, e.notes, e.content_at
		FROM calendar_subscription_events e
		JOIN calendar_subscriptions s ON s.id = e.subscription_id
		WHERE s.owner_user_id = ? AND s.enabled = 1`
	args := []any{ownerID(principal)}
	if accountID != "" {
		query += " AND e.account_id = ?"
		args = append(args, accountID)
	}
	if cutoff, limited := principal.ContentCutoff(); limited {
		query += " AND e.content_at >= ?"
		args = append(args, formatTime(cutoff))
	}
	query += " ORDER BY e.starts_at"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var result []model.Event
	for rows.Next() {
		var event model.Event
		var starts, ends, content, attendees string
		var allDay int
		if err := rows.Scan(
			&event.ID, &event.SubscriptionID, &event.CalendarID, &event.AccountID,
			&event.Title, &event.Location, &starts, &ends, &allDay, &attendees,
			&event.Notes, &content,
		); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if !principal.CanAccount(event.AccountID) {
			continue
		}
		event.StartsAt, event.EndsAt, event.ContentAt = unixTime(starts), unixTime(ends), unixTime(content)
		event.AllDay = allDay != 0
		event.Attendees = decodeJSON[[]string](attendees)
		result = append(result, event)
	}
	err = rows.Err()
	_ = rows.Close()
	return result, err
}

func (s *Service) CreateEvent(ctx context.Context, principal model.Principal, input CreateEventInput) (model.Event, error) {
	if err := s.require(principal, "calendar.create"); err != nil {
		return model.Event{}, err
	}
	if input.Title == "" || input.CalendarID == "" || !input.EndsAt.After(input.StartsAt) {
		return model.Event{}, apperrors.ErrInvalid
	}
	var accountID string
	if err := s.store.DB().QueryRowContext(ctx, "SELECT account_id FROM calendars WHERE id = ?", input.CalendarID).Scan(&accountID); err != nil {
		return model.Event{}, apperrors.ErrInvalid
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return model.Event{}, err
	}
	if len(input.Attendees) > 0 && principal.Kind == "mcp" && !principal.Can("calendar.invite") {
		return model.Event{}, apperrors.WithDetails(apperrors.ErrForbidden, map[string]string{"requiredCapability": "calendar.invite"})
	}
	id, err := security.NewID("evt")
	if err != nil {
		return model.Event{}, err
	}
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO events(id, calendar_id, account_id, title, location, starts_at, ends_at, all_day, attendees, notes, content_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, input.CalendarID, accountID, input.Title, input.Location, formatTime(input.StartsAt), formatTime(input.EndsAt), boolInt(input.AllDay), encodeJSON(input.Attendees), input.Notes, formatTime(now)); err != nil {
		return model.Event{}, fmt.Errorf("creating event: %w", err)
	}
	event := model.Event{ID: id, CalendarID: input.CalendarID, AccountID: accountID, Title: input.Title, Location: input.Location, StartsAt: input.StartsAt, EndsAt: input.EndsAt, AllDay: input.AllDay, Attendees: input.Attendees, Notes: input.Notes, ContentAt: now}
	s.audit(ctx, principal, "event.create", "event", id, "succeeded", "")
	s.publish(principal, "event.created", event)
	return event, nil
}

func (s *Service) UpdateEvent(ctx context.Context, principal model.Principal, eventID string, input UpdateEventInput) (model.Event, error) {
	if err := s.require(principal, "calendar.write"); err != nil {
		return model.Event{}, err
	}
	event, err := s.eventByID(ctx, eventID)
	if err != nil {
		return event, err
	}
	if err := s.requireAccount(ctx, principal, event.AccountID); err != nil {
		return event, err
	}
	if input.Title != nil {
		event.Title = *input.Title
	}
	if input.Location != nil {
		event.Location = *input.Location
	}
	if input.StartsAt != nil {
		event.StartsAt = *input.StartsAt
	}
	if input.EndsAt != nil {
		event.EndsAt = *input.EndsAt
	}
	if input.Notes != nil {
		event.Notes = *input.Notes
	}
	if input.Attendees != nil {
		if principal.Kind == "mcp" && !principal.Can("calendar.invite") {
			return event, apperrors.ErrForbidden
		}
		event.Attendees = input.Attendees
	}
	event.ContentAt = s.clock()
	if _, err := s.store.DB().ExecContext(ctx, `UPDATE events SET title = ?, location = ?, starts_at = ?, ends_at = ?, attendees = ?, notes = ?, content_at = ? WHERE id = ?`,
		event.Title, event.Location, formatTime(event.StartsAt), formatTime(event.EndsAt), encodeJSON(event.Attendees), event.Notes, formatTime(event.ContentAt), event.ID); err != nil {
		return event, err
	}
	s.publish(principal, "event.updated", event)
	return event, nil
}

func (s *Service) eventByID(ctx context.Context, id string) (model.Event, error) {
	var event model.Event
	var start, end, content, attendees string
	var allDay int
	err := s.store.DB().QueryRowContext(ctx, `SELECT id, calendar_id, account_id, title, location, starts_at, ends_at, all_day, attendees, notes, content_at FROM events WHERE id = ?`, id).Scan(&event.ID, &event.CalendarID, &event.AccountID, &event.Title, &event.Location, &start, &end, &allDay, &attendees, &event.Notes, &content)
	if errors.Is(err, sql.ErrNoRows) {
		return event, apperrors.ErrNotFound
	}
	if err != nil {
		return event, err
	}
	event.StartsAt, event.EndsAt, event.ContentAt = unixTime(start), unixTime(end), unixTime(content)
	event.AllDay = allDay != 0
	event.Attendees = decodeJSON[[]string](attendees)
	return event, nil
}

func (s *Service) DeleteEvent(ctx context.Context, principal model.Principal, id string) error {
	if err := s.require(principal, "calendar.write"); err != nil {
		return err
	}
	event, err := s.eventByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.requireAccount(ctx, principal, event.AccountID); err != nil {
		return err
	}
	result, err := s.store.DB().ExecContext(ctx, "DELETE FROM events WHERE id = ?", id)
	if err != nil {
		return err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return apperrors.ErrNotFound
	}
	s.audit(ctx, principal, "event.delete", "event", id, "succeeded", "")
	s.publish(principal, "event.deleted", map[string]string{"eventId": id})
	return nil
}

func (s *Service) ListContacts(ctx context.Context, principal model.Principal) ([]model.Contact, error) {
	if err := s.require(principal, "contacts.read"); err != nil {
		return nil, err
	}
	query := `SELECT c.id, c.address_book_id, c.account_id, c.name, c.email, c.phone, c.company,
		c.notes, c.tags, c.content_at FROM contacts c JOIN accounts a ON a.id = c.account_id
		WHERE a.owner_user_id = ?`
	args := []any{ownerID(principal)}
	if cutoff, limited := principal.ContentCutoff(); limited {
		query += " AND c.content_at >= ?"
		args = append(args, formatTime(cutoff))
	}
	query += " ORDER BY c.name"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.Contact
	for rows.Next() {
		contact, err := scanContact(rows)
		if err != nil {
			return nil, err
		}
		if principal.CanAccount(contact.AccountID) {
			result = append(result, contact)
		}
	}
	return result, rows.Err()
}

func (s *Service) ListAddressBooks(ctx context.Context, principal model.Principal) ([]model.AddressBook, error) {
	if err := s.require(principal, "contacts.read"); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT b.id, b.account_id, b.name FROM address_books b
		JOIN accounts a ON a.id = b.account_id WHERE a.owner_user_id = ? ORDER BY b.name`, ownerID(principal))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.AddressBook
	for rows.Next() {
		var addressBook model.AddressBook
		if err := rows.Scan(&addressBook.ID, &addressBook.AccountID, &addressBook.Name); err != nil {
			return nil, err
		}
		if principal.CanAccount(addressBook.AccountID) {
			result = append(result, addressBook)
		}
	}
	return result, rows.Err()
}

func scanContact(row scanner) (model.Contact, error) {
	var contact model.Contact
	var tags, content string
	if err := row.Scan(&contact.ID, &contact.AddressBookID, &contact.AccountID, &contact.Name, &contact.Email, &contact.Phone, &contact.Company, &contact.Notes, &tags, &content); err != nil {
		return contact, err
	}
	contact.Tags = decodeJSON[[]string](tags)
	return contact, nil
}

func (s *Service) CreateContact(ctx context.Context, principal model.Principal, input CreateContactInput) (model.Contact, error) {
	if err := s.require(principal, "contacts.create"); err != nil {
		return model.Contact{}, err
	}
	if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.Email) == "" {
		return model.Contact{}, apperrors.ErrInvalid
	}
	var accountID string
	if err := s.store.DB().QueryRowContext(ctx, "SELECT account_id FROM address_books WHERE id = ?", input.AddressBookID).Scan(&accountID); err != nil {
		return model.Contact{}, apperrors.ErrInvalid
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return model.Contact{}, err
	}
	id, err := security.NewID("contact")
	if err != nil {
		return model.Contact{}, err
	}
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO contacts(id, address_book_id, account_id, name, email, phone, company, notes, tags, content_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, input.AddressBookID, accountID, input.Name, input.Email, input.Phone, input.Company, input.Notes, encodeJSON(input.Tags), formatTime(now)); err != nil {
		return model.Contact{}, err
	}
	contact := model.Contact{ID: id, AddressBookID: input.AddressBookID, AccountID: accountID, Name: input.Name, Email: input.Email, Phone: input.Phone, Company: input.Company, Notes: input.Notes, Tags: input.Tags}
	s.publish(principal, "contact.created", contact)
	return contact, nil
}

func (s *Service) UpdateContact(ctx context.Context, principal model.Principal, contactID string, input UpdateContactInput) (model.Contact, error) {
	if err := s.require(principal, "contacts.write"); err != nil {
		return model.Contact{}, err
	}
	var contact model.Contact
	var tags string
	err := s.store.DB().QueryRowContext(ctx, `SELECT id, address_book_id, account_id, name, email, phone, company, notes, tags FROM contacts WHERE id = ?`, contactID).
		Scan(&contact.ID, &contact.AddressBookID, &contact.AccountID, &contact.Name, &contact.Email, &contact.Phone, &contact.Company, &contact.Notes, &tags)
	if errors.Is(err, sql.ErrNoRows) {
		return contact, apperrors.ErrNotFound
	}
	if err != nil {
		return contact, err
	}
	if err := s.requireAccount(ctx, principal, contact.AccountID); err != nil {
		return contact, err
	}
	contact.Tags = decodeJSON[[]string](tags)
	if input.Name != nil {
		contact.Name = strings.TrimSpace(*input.Name)
	}
	if input.Email != nil {
		contact.Email = strings.TrimSpace(*input.Email)
	}
	if input.Phone != nil {
		contact.Phone = *input.Phone
	}
	if input.Company != nil {
		contact.Company = *input.Company
	}
	if input.Notes != nil {
		contact.Notes = *input.Notes
	}
	if input.Tags != nil {
		contact.Tags = *input.Tags
	}
	if contact.Name == "" || contact.Email == "" {
		return model.Contact{}, apperrors.ErrInvalid
	}
	if _, err := s.store.DB().ExecContext(ctx, `UPDATE contacts SET name = ?, email = ?, phone = ?, company = ?, notes = ?, tags = ?, content_at = ? WHERE id = ?`,
		contact.Name, contact.Email, contact.Phone, contact.Company, contact.Notes, encodeJSON(contact.Tags), formatTime(s.clock()), contact.ID); err != nil {
		return contact, err
	}
	s.audit(ctx, principal, "contact.update", "contact", contact.ID, "succeeded", "")
	s.publish(principal, "contact.updated", contact)
	return contact, nil
}

func (s *Service) DeleteContact(ctx context.Context, principal model.Principal, id string) error {
	if err := s.require(principal, "contacts.write"); err != nil {
		return err
	}
	var accountID string
	err := s.store.DB().QueryRowContext(ctx, "SELECT account_id FROM contacts WHERE id = ?", id).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return apperrors.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return err
	}
	if _, err := s.store.DB().ExecContext(ctx, "DELETE FROM contacts WHERE id = ?", id); err != nil {
		return err
	}
	s.audit(ctx, principal, "contact.delete", "contact", id, "succeeded", "")
	s.publish(principal, "contact.deleted", map[string]string{"contactId": id})
	return nil
}

func (s *Service) ListTaskLists(ctx context.Context, principal model.Principal) ([]model.TaskList, error) {
	if err := s.require(principal, "tasks.read"); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT l.id, l.account_id, l.name FROM task_lists l
		JOIN accounts a ON a.id = l.account_id WHERE a.owner_user_id = ? ORDER BY l.name`, ownerID(principal))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.TaskList
	for rows.Next() {
		var list model.TaskList
		if err := rows.Scan(&list.ID, &list.AccountID, &list.Name); err != nil {
			return nil, err
		}
		if principal.CanAccount(list.AccountID) {
			result = append(result, list)
		}
	}
	return result, rows.Err()
}

func (s *Service) ListTasks(ctx context.Context, principal model.Principal) ([]model.Task, error) {
	if err := s.require(principal, "tasks.read"); err != nil {
		return nil, err
	}
	query := `SELECT t.id, t.task_list_id, t.account_id, t.title, t.notes, t.is_completed, t.due_at, t.content_at
		FROM tasks t JOIN accounts a ON a.id = t.account_id WHERE a.owner_user_id = ?`
	args := []any{ownerID(principal)}
	if cutoff, limited := principal.ContentCutoff(); limited {
		query += " AND t.content_at >= ?"
		args = append(args, formatTime(cutoff))
	}
	query += " ORDER BY t.is_completed, COALESCE(t.due_at, '9999'), t.content_at DESC"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.Task
	for rows.Next() {
		var task model.Task
		var completed int
		var due sql.NullString
		var content string
		if err := rows.Scan(&task.ID, &task.TaskListID, &task.AccountID, &task.Title, &task.Notes, &completed, &due, &content); err != nil {
			return nil, err
		}
		if !principal.CanAccount(task.AccountID) {
			continue
		}
		task.IsCompleted = completed != 0
		task.ContentAt = unixTime(content)
		if due.Valid {
			value := unixTime(due.String)
			task.DueAt = &value
		}
		result = append(result, task)
	}
	return result, rows.Err()
}

func (s *Service) CreateTask(ctx context.Context, principal model.Principal, input CreateTaskInput) (model.Task, error) {
	if err := s.require(principal, "tasks.create"); err != nil {
		return model.Task{}, err
	}
	if strings.TrimSpace(input.Title) == "" {
		return model.Task{}, apperrors.ErrInvalid
	}
	var accountID string
	if err := s.store.DB().QueryRowContext(ctx, "SELECT account_id FROM task_lists WHERE id = ?", input.TaskListID).Scan(&accountID); err != nil {
		return model.Task{}, apperrors.ErrInvalid
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return model.Task{}, err
	}
	id, err := security.NewID("task")
	if err != nil {
		return model.Task{}, err
	}
	now := s.clock()
	var due any
	if input.DueAt != nil {
		due = formatTime(*input.DueAt)
	}
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO tasks(id, task_list_id, account_id, title, notes, is_completed, due_at, content_at)
		VALUES (?, ?, ?, ?, ?, 0, ?, ?)`, id, input.TaskListID, accountID, input.Title, input.Notes, due, formatTime(now)); err != nil {
		return model.Task{}, err
	}
	task := model.Task{ID: id, TaskListID: input.TaskListID, AccountID: accountID, Title: input.Title, Notes: input.Notes, DueAt: input.DueAt, ContentAt: now}
	s.publish(principal, "task.created", task)
	return task, nil
}

func (s *Service) UpdateTask(ctx context.Context, principal model.Principal, taskID string, input UpdateTaskInput) (model.Task, error) {
	if err := s.require(principal, "tasks.write"); err != nil {
		return model.Task{}, err
	}
	var task model.Task
	var completed int
	var due sql.NullString
	var content string
	err := s.store.DB().QueryRowContext(ctx, `SELECT id, task_list_id, account_id, title, notes, is_completed, due_at, content_at FROM tasks WHERE id = ?`, taskID).Scan(&task.ID, &task.TaskListID, &task.AccountID, &task.Title, &task.Notes, &completed, &due, &content)
	if errors.Is(err, sql.ErrNoRows) {
		return task, apperrors.ErrNotFound
	}
	if err != nil {
		return task, err
	}
	if err := s.requireAccount(ctx, principal, task.AccountID); err != nil {
		return task, err
	}
	task.IsCompleted = completed != 0
	if input.Title != nil {
		task.Title = *input.Title
	}
	if input.Notes != nil {
		task.Notes = *input.Notes
	}
	if input.IsCompleted != nil {
		task.IsCompleted = *input.IsCompleted
	}
	if input.DueAt != nil {
		task.DueAt = input.DueAt
	}
	task.ContentAt = s.clock()
	var dueValue any
	if task.DueAt != nil {
		dueValue = formatTime(*task.DueAt)
	}
	if _, err := s.store.DB().ExecContext(ctx, `UPDATE tasks SET title = ?, notes = ?, is_completed = ?, due_at = ?, content_at = ? WHERE id = ?`, task.Title, task.Notes, boolInt(task.IsCompleted), dueValue, formatTime(task.ContentAt), task.ID); err != nil {
		return task, err
	}
	s.publish(principal, "task.updated", task)
	return task, nil
}

func (s *Service) DeleteTask(ctx context.Context, principal model.Principal, taskID string) error {
	if err := s.require(principal, "tasks.write"); err != nil {
		return err
	}
	var accountID string
	err := s.store.DB().QueryRowContext(ctx, "SELECT account_id FROM tasks WHERE id = ?", taskID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return apperrors.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return err
	}
	if _, err := s.store.DB().ExecContext(ctx, "DELETE FROM tasks WHERE id = ?", taskID); err != nil {
		return err
	}
	s.audit(ctx, principal, "task.delete", "task", taskID, "succeeded", "")
	s.publish(principal, "task.deleted", map[string]string{"taskId": taskID})
	return nil
}
