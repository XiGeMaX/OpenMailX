package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/openmailx/openmailx/internal/model"
)

type mutableICSFeed struct {
	mu    sync.RWMutex
	body  string
	limit int
}

func (feed *mutableICSFeed) set(body string) {
	feed.mu.Lock()
	defer feed.mu.Unlock()
	feed.body = body
}

func (feed *mutableICSFeed) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	feed.mu.RLock()
	defer feed.mu.RUnlock()
	if feed.limit > 0 {
		_, _ = io.WriteString(w, feed.body[:feed.limit])
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	_, _ = io.WriteString(w, feed.body)
}

func TestCalendarSubscriptionImportsRecurrenceAndCanBeManaged(t *testing.T) {
	app := newTestService(t, true)
	principal := app.UserPrincipal()
	calendars, err := app.ListCalendars(t.Context(), principal)
	requireNoError(t, err)
	if len(calendars) == 0 {
		t.Fatal("seeded workspace has no calendar")
	}
	feed := &mutableICSFeed{}
	feed.set(`BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//OpenMailX Test//EN
BEGIN:VEVENT
UID:single@example.test
DTSTAMP:20261216T080000Z
DTSTART:20261217T090000Z
DTEND:20261217T100000Z
SUMMARY:Imported planning
LOCATION:Studio
DESCRIPTION:First line\nSecond line
ATTENDEE:mailto:person@example.test
END:VEVENT
BEGIN:VEVENT
UID:weekly@example.test
DTSTAMP:20261216T080000Z
DTSTART:20261218T090000Z
DTEND:20261218T093000Z
RRULE:FREQ=WEEKLY;COUNT=3
EXDATE:20261225T090000Z
SUMMARY:Weekly standup
END:VEVENT
END:VCALENDAR`)
	server := httptest.NewServer(feed)
	defer server.Close()

	subscription, err := app.CreateCalendarSubscription(t.Context(), principal, CreateCalendarSubscriptionInput{
		CalendarID: calendars[0].ID,
		Name:       "Team calendar",
		URL:        server.URL,
		Color:      "#2f7f8f",
	})
	requireNoError(t, err)
	if !subscription.Enabled || subscription.EventCount != 3 || subscription.LastSyncedAt == nil {
		t.Fatalf("created subscription = %+v", subscription)
	}
	if normalized, err := normalizeCalendarSubscriptionURL("webcal://example.test/team.ics"); err != nil || normalized != "https://example.test/team.ics" {
		t.Fatalf("webcal URL normalization = %q, %v", normalized, err)
	}

	imported := subscriptionEvents(t, app, principal, subscription.ID)
	if len(imported) != 3 {
		t.Fatalf("imported events = %d, want 3: %+v", len(imported), imported)
	}
	if imported[0].Title != "Imported planning" || imported[0].Location != "Studio" ||
		imported[0].Notes != "First line\nSecond line" {
		t.Fatalf("single event was not imported faithfully: %+v", imported[0])
	}
	if len(imported[0].Attendees) != 1 || imported[0].Attendees[0] != "person@example.test" {
		t.Fatalf("imported attendees = %+v", imported[0].Attendees)
	}

	feed.set(`BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//OpenMailX Test//EN
BEGIN:VEVENT
UID:single@example.test
DTSTAMP:20261216T090000Z
DTSTART:20261217T110000Z
DTEND:20261217T120000Z
SUMMARY:Updated planning
END:VEVENT
END:VCALENDAR`)
	synced, err := app.SyncCalendarSubscription(t.Context(), principal, subscription.ID)
	requireNoError(t, err)
	if synced.EventCount != 1 || synced.SyncError != "" {
		t.Fatalf("synced subscription = %+v", synced)
	}
	imported = subscriptionEvents(t, app, principal, subscription.ID)
	if len(imported) != 1 || imported[0].Title != "Updated planning" {
		t.Fatalf("refresh did not replace old occurrences: %+v", imported)
	}

	disabled := false
	updated, err := app.UpdateCalendarSubscription(t.Context(), principal, subscription.ID, UpdateCalendarSubscriptionInput{Enabled: &disabled})
	requireNoError(t, err)
	if updated.Enabled || updated.EventCount != 1 {
		t.Fatalf("disabled subscription = %+v", updated)
	}
	if events := subscriptionEvents(t, app, principal, subscription.ID); len(events) != 0 {
		t.Fatalf("disabled subscription still exposed events: %+v", events)
	}

	enabled := true
	_, err = app.UpdateCalendarSubscription(t.Context(), principal, subscription.ID, UpdateCalendarSubscriptionInput{Enabled: &enabled})
	requireNoError(t, err)
	if events := subscriptionEvents(t, app, principal, subscription.ID); len(events) != 1 {
		t.Fatalf("re-enabled subscription events = %d, want 1", len(events))
	}

	requireNoError(t, app.DeleteCalendarSubscription(t.Context(), principal, subscription.ID))
	if events := subscriptionEvents(t, app, principal, subscription.ID); len(events) != 0 {
		t.Fatalf("deleted subscription still exposed events: %+v", events)
	}
	remaining, err := app.ListCalendarSubscriptions(t.Context(), principal)
	requireNoError(t, err)
	if len(remaining) != 0 {
		t.Fatalf("remaining subscriptions = %+v", remaining)
	}
}

func TestCalendarSubscriptionReturnsSafeErrorsForInvalidFeeds(t *testing.T) {
	app := newTestService(t, true)
	principal := app.UserPrincipal()
	calendars, err := app.ListCalendars(t.Context(), principal)
	requireNoError(t, err)
	feed := &mutableICSFeed{body: "this is not an iCalendar feed"}
	server := httptest.NewServer(feed)
	defer server.Close()

	_, err = app.CreateCalendarSubscription(t.Context(), principal, CreateCalendarSubscriptionInput{
		CalendarID: calendars[0].ID,
		Name:       "Broken",
		URL:        server.URL,
	})
	requireErrorCode(t, err, "ICS_INVALID")

	_, err = app.CreateCalendarSubscription(t.Context(), principal, CreateCalendarSubscriptionInput{
		CalendarID: calendars[0].ID,
		Name:       "Invalid URL",
		URL:        "file:///tmp/calendar.ics",
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")

	grant := createGrant(t, app, model.TierComplete)
	_, err = app.ListCalendarSubscriptions(t.Context(), grant)
	requireErrorCode(t, err, "FORBIDDEN")
}

func subscriptionEvents(t *testing.T, app *Service, principal model.Principal, subscriptionID string) []model.Event {
	t.Helper()
	events, err := app.ListEvents(t.Context(), principal, "")
	requireNoError(t, err)
	result := make([]model.Event, 0)
	for _, event := range events {
		if event.SubscriptionID == subscriptionID {
			result = append(result, event)
		}
	}
	return result
}
