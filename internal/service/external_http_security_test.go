package service

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/outboundhttp"
)

func TestUserConfiguredIntegrationsRejectPrivateDestinations(t *testing.T) {
	app := newTestService(t, true)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	safeClient := outboundhttp.NewPublicClient(outboundhttp.Options{
		Timeout:        2 * time.Second,
		AllowedSchemes: []string{"http", "https"},
	})
	app.calendarHTTP = safeClient
	app.notificationHTTP = safeClient
	app.aiHTTP = safeClient

	principal := app.UserPrincipal()
	calendars, err := app.ListCalendars(t.Context(), principal)
	requireNoError(t, err)
	_, err = app.CreateCalendarSubscription(t.Context(), principal, CreateCalendarSubscriptionInput{
		CalendarID: calendars[0].ID,
		Name:       "Private feed",
		URL:        server.URL,
	})
	requireErrorCode(t, err, "ICS_FETCH_FAILED")

	channel, err := app.CreateNotificationChannel(t.Context(), principal, NotificationChannelInput{
		Name: "Private webhook",
		Type: notificationTypeWebhook,
		URL:  server.URL,
	})
	requireNoError(t, err)
	if err := app.TestNotificationChannel(t.Context(), principal, channel.ID); err == nil {
		t.Fatal("notification test reached a private destination")
	}

	_, err = app.UpdateAIAssistantConfig(t.Context(), principal, AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         server.URL,
		Model:           "test-model",
		ReasoningEffort: aiReasoningOff,
	})
	requireNoError(t, err)
	if _, err := app.RunAIAssistantAction(t.Context(), principal, AIAssistantActionInput{
		Action:  "summarize",
		Content: "Private provider request",
	}); err == nil {
		t.Fatal("AI request reached a private destination")
	}
	if requests.Load() != 0 {
		t.Fatalf("private destination received %d requests", requests.Load())
	}
}
