package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/model"
)

func TestGoogleCalendarAndContactMirrorSynchronization(t *testing.T) {
	app := newTestService(t, false)
	account, err := app.CreateAccount(t.Context(), app.UserPrincipal(), model.Account{
		Provider: mailoauth.Gmail, Name: "Mirror", Email: "mirror@example.test",
		Capabilities: []string{"mail", "calendar", "contacts"},
	})
	requireNoError(t, err)

	var mu sync.Mutex
	updated := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testOAuthAccessToken {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		currentlyUpdated := updated
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/calendar/v3/users/me/calendarList":
			_, _ = w.Write([]byte(`{"items":[{"id":"primary-calendar","summary":"Primary","backgroundColor":"#336699","primary":true}]}`))
		case "/calendar/v3/calendars/primary-calendar/events":
			title := "Remote planning"
			if currentlyUpdated {
				title = "Updated planning"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{
				"id": "remote-event-1", "status": "confirmed", "summary": title,
				"location": "Studio", "description": "Agenda",
				"start":     map[string]string{"dateTime": "2026-12-18T09:00:00Z"},
				"end":       map[string]string{"dateTime": "2026-12-18T10:00:00Z"},
				"attendees": []map[string]string{{"email": "maya@example.test"}},
			}}})
		case "/v1/people/me/connections":
			name := "Maya Lin"
			if currentlyUpdated {
				name = "Maya Lin Updated"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"connections": []map[string]any{{
				"resourceName":   "people/remote-maya",
				"names":          []map[string]string{{"displayName": name}},
				"emailAddresses": []map[string]string{{"value": "maya@example.test"}},
				"phoneNumbers":   []map[string]string{{"value": "+1 555 0100"}},
			}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	app.externalURLs.google = upstream.URL
	credentials := mailclient.Credentials{OAuth: &mailclient.OAuthCredentials{
		Provider: mailoauth.Gmail, AccessToken: testOAuthAccessToken,
	}}

	requireNoError(t, app.syncExternalData(t.Context(), account.ID, credentials))
	events, err := app.ListEvents(t.Context(), app.UserPrincipal(), account.ID)
	requireNoError(t, err)
	if len(events) != 1 || events[0].Title != "Remote planning" ||
		events[0].Location != "Studio" || len(events[0].Attendees) != 1 {
		t.Fatalf("remote event mirror = %+v", events)
	}
	contacts, err := app.ListContacts(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(contacts) != 1 || contacts[0].Name != "Maya Lin" || contacts[0].Email != "maya@example.test" {
		t.Fatalf("remote contact mirror = %+v", contacts)
	}
	eventID, contactID := events[0].ID, contacts[0].ID

	mu.Lock()
	updated = true
	mu.Unlock()
	requireNoError(t, app.syncExternalData(t.Context(), account.ID, credentials))
	events, err = app.ListEvents(t.Context(), app.UserPrincipal(), account.ID)
	requireNoError(t, err)
	contacts, err = app.ListContacts(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(events) != 1 || events[0].ID != eventID || !strings.Contains(events[0].Title, "Updated") {
		t.Fatalf("updated event mirror was duplicated or overwritten incorrectly: %+v", events)
	}
	if len(contacts) != 1 || contacts[0].ID != contactID || !strings.Contains(contacts[0].Name, "Updated") {
		t.Fatalf("updated contact mirror was duplicated or overwritten incorrectly: %+v", contacts)
	}
}
