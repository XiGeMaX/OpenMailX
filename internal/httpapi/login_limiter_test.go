package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/service"
)

func TestLoginEndpointRateLimitsAccountBeforePasswordVerification(t *testing.T) {
	app, server := newHTTPTestServer(t)
	_, err := app.Register(t.Context(), service.RegisterInput{
		Name: "Rate Limited Owner", Username: "owner", Password: "owner-password-123",
	})
	requireNoErrorForHTTP(t, err)

	login := func(password string) (*http.Response, string) {
		t.Helper()
		payload, err := json.Marshal(map[string]string{
			"username": "owner",
			"password": password,
		})
		requireNoErrorForHTTP(t, err)
		request, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			server.URL+"/api/v1/auth/login",
			strings.NewReader(string(payload)),
		)
		requireNoErrorForHTTP(t, err)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-OpenMailX-Session", testSessionToken)
		response, err := http.DefaultClient.Do(request)
		requireNoErrorForHTTP(t, err)
		body, err := io.ReadAll(response.Body)
		requireNoErrorForHTTP(t, err)
		_ = response.Body.Close()
		return response, string(body)
	}

	for attempt := 0; attempt < maxAccountLoginFailures; attempt++ {
		response, _ := login("wrong-password")
		if response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want %d", attempt+1, response.StatusCode, http.StatusUnauthorized)
		}
	}
	response, body := login("owner-password-123")
	if response.StatusCode != http.StatusTooManyRequests ||
		response.Header.Get("Retry-After") == "" ||
		!strings.Contains(body, "LOGIN_RATE_LIMITED") {
		t.Fatalf("rate-limited login = %d %q %s", response.StatusCode, response.Header.Get("Retry-After"), body)
	}
}

func TestLoginLimiterExpiresAndClearsSuccessfulAccount(t *testing.T) {
	now := time.Date(2026, time.December, 16, 8, 0, 0, 0, time.UTC)
	limiter := newLoginRateLimiter()
	limiter.now = func() time.Time { return now }
	for attempt := 0; attempt < maxAccountLoginFailures; attempt++ {
		limiter.recordFailure("127.0.0.1", "owner")
	}
	if limiter.retryAfter("127.0.0.1", "owner") <= 0 {
		t.Fatal("account was not rate limited")
	}
	limiter.recordSuccess("owner")
	if delay := limiter.retryAfter("127.0.0.1", "owner"); delay != 0 {
		t.Fatalf("successful login retained account delay %s", delay)
	}
	for attempt := 0; attempt < maxAccountLoginFailures; attempt++ {
		limiter.recordFailure("127.0.0.1", "owner")
	}
	now = now.Add(loginAttemptWindow)
	if delay := limiter.retryAfter("127.0.0.1", "owner"); delay != 0 {
		t.Fatalf("expired login attempts retained delay %s", delay)
	}
}
