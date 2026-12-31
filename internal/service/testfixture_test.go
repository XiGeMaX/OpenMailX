package service

import (
	"context"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/testsupport"
)

func seedTestWorkspace(t *testing.T, app *Service) {
	t.Helper()
	database := testStore(t, app)
	principal := app.UserPrincipal()
	work := testsupport.CreateAccount(t, database, principal, "imap", "Aster Studio", "hello@aster.studio", "#2264d8")
	personal := testsupport.CreateAccount(t, database, principal, "imap", "Personal", "lin@openmailx.local", "#d65a31")
	testsupport.SeedMail(t, database, work, personal, testEpoch)
	if err := app.seedTestCalendar(t.Context(), principal, work, personal); err != nil {
		t.Fatalf("seed test calendar: %v", err)
	}
	if err := app.seedTestContactsAndTasks(t.Context(), principal, work, personal); err != nil {
		t.Fatalf("seed test contacts and tasks: %v", err)
	}
}

func createTestAccount(t *testing.T, app *Service, principal model.Principal, provider, name, email, accent string) model.Account {
	t.Helper()
	return testsupport.CreateAccount(t, testStore(t, app), principal, provider, name, email, accent)
}

func (s *Service) seedTestCalendar(ctx context.Context, principal model.Principal, work, personal model.Account) error {
	calendars, err := s.ListCalendars(ctx, principal)
	if err != nil {
		return err
	}
	byAccount := make(map[string]string)
	for _, calendar := range calendars {
		byAccount[calendar.AccountID] = calendar.ID
	}
	today := s.clock().Truncate(24 * time.Hour).Add(12 * time.Hour)
	events := []model.Event{
		{CalendarID: byAccount[work.ID], AccountID: work.ID, Title: "Launch review", StartsAt: today.Add(2 * time.Hour), EndsAt: today.Add(3 * time.Hour), Location: "Studio · Courtyard room"},
		{CalendarID: byAccount[work.ID], AccountID: work.ID, Title: "Accessibility pass", StartsAt: today.Add(26 * time.Hour), EndsAt: today.Add(27*time.Hour + 30*time.Minute), Location: "Focus room"},
		{CalendarID: byAccount[work.ID], AccountID: work.ID, Title: "Garden planting", StartsAt: today.Add(72*time.Hour + 9*time.Hour), EndsAt: today.Add(72*time.Hour + 11*time.Hour), Location: "Community garden"},
		{CalendarID: byAccount[personal.ID], AccountID: personal.ID, Title: "Train to the coast", StartsAt: today.Add(96 * time.Hour), EndsAt: today.Add(96*time.Hour + 5*time.Hour), Location: "Central Station"},
		{CalendarID: byAccount[personal.ID], AccountID: personal.ID, Title: "Dinner with Mum", StartsAt: today.Add(120 * time.Hour), EndsAt: today.Add(120*time.Hour + 2*time.Hour), Location: "Home"},
	}
	for _, event := range events {
		var count int
		if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE account_id = ? AND title = ?", event.AccountID, event.Title).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := s.CreateEvent(ctx, principal, CreateEventInput{CalendarID: event.CalendarID, Title: event.Title, Location: event.Location, StartsAt: event.StartsAt, EndsAt: event.EndsAt}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) seedTestContactsAndTasks(ctx context.Context, principal model.Principal, work, personal model.Account) error {
	var workBook, personalBook, workList, personalList string
	if err := s.store.DB().QueryRowContext(ctx, "SELECT id FROM address_books WHERE account_id = ?", work.ID).Scan(&workBook); err != nil {
		return err
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT id FROM address_books WHERE account_id = ?", personal.ID).Scan(&personalBook); err != nil {
		return err
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT id FROM task_lists WHERE account_id = ?", work.ID).Scan(&workList); err != nil {
		return err
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT id FROM task_lists WHERE account_id = ?", personal.ID).Scan(&personalList); err != nil {
		return err
	}
	contacts := []CreateContactInput{
		{AddressBookID: workBook, Name: "Maya Chen", Email: "maya@fieldnotes.example", Company: "Field Notes", Tags: []string{"Editorial"}},
		{AddressBookID: workBook, Name: "Jon Bell", Email: "jon@aster.studio", Company: "Aster Studio", Tags: []string{"Design"}},
		{AddressBookID: workBook, Name: "Nadia Okafor", Email: "nadia@aster.studio", Company: "Aster Studio", Tags: []string{"Studio"}},
		{AddressBookID: personalBook, Name: "Nora", Email: "nora@postcards.example", Tags: []string{"Friends"}},
		{AddressBookID: personalBook, Name: "Mum", Email: "mum@family.example", Tags: []string{"Family"}},
	}
	for _, contact := range contacts {
		var count int
		if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM contacts WHERE account_id = (SELECT account_id FROM address_books WHERE id = ?) AND email = ?", contact.AddressBookID, contact.Email).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := s.CreateContact(ctx, principal, contact); err != nil {
			return err
		}
	}
	due := s.clock().Add(24 * time.Hour)
	tasks := []CreateTaskInput{
		{TaskListID: workList, Title: "Send launch notes to Maya", Notes: "Add the council paragraph and keep the ending quiet.", DueAt: &due},
		{TaskListID: workList, Title: "Review keyboard focus after clearing search"},
		{TaskListID: workList, Title: "Book the courtyard room for Thursday", DueAt: &due},
		{TaskListID: personalList, Title: "Pack the books for Lisbon"},
		{TaskListID: personalList, Title: "Confirm Sunday dinner"},
	}
	for _, task := range tasks {
		var count int
		if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE account_id = (SELECT account_id FROM task_lists WHERE id = ?) AND title = ?", task.TaskListID, task.Title).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := s.CreateTask(ctx, principal, task); err != nil {
			return err
		}
	}
	return nil
}
