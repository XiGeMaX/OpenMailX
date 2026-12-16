package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
)

const testSessionToken = "omx_session_test-only-token"

func newHTTPTestServer(t *testing.T) (*service.Service, *httptest.Server) {
	t.Helper()
	app, _, server := newHTTPTestServerWithStore(t)
	return app, server
}

func newHTTPTestServerWithStore(t *testing.T) (*service.Service, *store.Store, *httptest.Server) {
	t.Helper()
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x73}, 32))
	if err != nil {
		t.Fatalf("open encrypted store: %v", err)
	}
	app := service.New(database)
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(New(app, testSessionToken, logger).Handler())
	t.Cleanup(server.Close)
	return app, database, server
}

func TestAuthenticationErrorContractAndRequestID(t *testing.T) {
	_, server := newHTTPTestServer(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/accounts", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Request-ID", "request-from-test")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.StatusCode)
	}
	if got := response.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if got := response.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	var body struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"requestId"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if body.Error.Code != "UNAUTHORIZED" || body.Error.RequestID != "request-from-test" || body.Error.Message == "" {
		t.Fatalf("unexpected error body: %+v", body.Error)
	}
	if got := response.Header.Get("X-Request-ID"); got != "request-from-test" {
		t.Fatalf("response request id = %q", got)
	}
}

func TestFrontendOnlyEndpointsRejectAPITokens(t *testing.T) {
	app, server := newHTTPTestServer(t)
	secret, err := app.CreateApiToken(t.Context(), app.UserPrincipal(), service.CreateApiTokenInput{
		Name: "automation", Scopes: []string{"mail.read"},
	})
	if err != nil {
		t.Fatalf("create API token: %v", err)
	}
	tests := []struct {
		name   string
		method string
		path   string
	}{
		{name: "bootstrap", method: http.MethodGet, path: "/api/v1/bootstrap"},
		{name: "demo seed", method: http.MethodPost, path: "/api/v1/demo/seed"},
		{name: "workspace event stream", method: http.MethodGet, path: "/api/v1/events/stream"},
		{name: "read connection", method: http.MethodGet, path: "/api/v1/accounts/acct_test/connection"},
		{name: "update connection", method: http.MethodPatch, path: "/api/v1/accounts/acct_test/connection"},
		{name: "disconnect connection", method: http.MethodDelete, path: "/api/v1/accounts/acct_test/connection"},
		{name: "reconnect connection", method: http.MethodPost, path: "/api/v1/accounts/acct_test/connection/reconnect"},
		{name: "request sync", method: http.MethodPost, path: "/api/v1/accounts/acct_test/sync"},
		{name: "retry outbox", method: http.MethodPost, path: "/api/v1/outbox/send_test/retry"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request, err := http.NewRequestWithContext(t.Context(), test.method, server.URL+test.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Authorization", "Bearer "+secret.Value)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", response.StatusCode)
			}
		})
	}
}

func TestConnectionResponseNeverReturnsCredentials(t *testing.T) {
	app, database, server := newHTTPTestServerWithStore(t)
	account, err := app.CreateAccount(t.Context(), app.UserPrincipal(), model.Account{
		Provider: "imap",
		Name:     "Private Mail",
		Email:    "private@example.com",
		Status:   "connected",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	secret := []byte(`{"imapPassword":"imap-secret-value","smtpPassword":"smtp-secret-value"}`)
	sealed, err := database.SealSecret(secret)
	if err != nil {
		t.Fatalf("seal credentials: %v", err)
	}
	now := "2026-12-16T08:00:00Z"
	if _, err := database.DB().ExecContext(t.Context(), `INSERT INTO account_connections(
		account_id, imap_host, imap_port, imap_security, imap_username,
		smtp_host, smtp_port, smtp_security, smtp_username,
		credential_cipher, enabled, sync_state, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 'idle', ?, ?)`,
		account.ID, "imap.example.com", 993, "tls", "private@example.com",
		"smtp.example.com", 465, "tls", "private@example.com", sealed, now, now); err != nil {
		t.Fatalf("insert connection: %v", err)
	}

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/accounts/"+account.ID+"/connection", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-OpenMailX-Session", testSessionToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte("secret-value")) || bytes.Contains(bytes.ToLower(body), []byte("password")) {
		t.Fatalf("connection response exposed credential fields: %s", body)
	}
	var connection model.AccountConnection
	if err := json.Unmarshal(body, &connection); err != nil {
		t.Fatalf("decode connection response: %v", err)
	}
	if connection.AccountID != account.ID || connection.IMAPHost != "imap.example.com" || !connection.Enabled {
		t.Fatalf("unexpected connection response: %+v", connection)
	}
}

func TestAttachmentDownloadContract(t *testing.T) {
	app, server := newHTTPTestServer(t)
	account, err := app.CreateAccount(t.Context(), app.UserPrincipal(), model.Account{
		Provider: "local",
		Name:     "Local",
		Email:    "local@example.com",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	content := []byte("attachment contract")
	item, err := app.Send(t.Context(), app.UserPrincipal(), service.SendInput{
		AccountID: account.ID,
		To:        []model.Participant{{Address: "recipient@example.com"}},
		Subject:   "Contract attachment",
		Body:      "See the attachment.",
		Attachments: []service.SendAttachmentInput{{
			Filename: "contract.txt",
			MimeType: "text/plain",
			Data:     base64.StdEncoding.EncodeToString(content),
		}},
		IdempotencyKey: "http-attachment-contract",
	})
	if err != nil {
		t.Fatalf("send local message: %v", err)
	}
	if len(item.Attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(item.Attachments))
	}

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+"/api/v1/attachments/"+item.Attachments[0].ID+"/download",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-OpenMailX-Session", testSessionToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || !bytes.Equal(body, content) {
		t.Fatalf("download status = %d, body = %q", response.StatusCode, body)
	}
	if got := response.Header.Get("Content-Type"); got != "text/plain" {
		t.Fatalf("Content-Type = %q, want text/plain", got)
	}
	if got := response.Header.Get("Content-Disposition"); !strings.Contains(got, "contract.txt") || !strings.HasPrefix(got, "attachment") {
		t.Fatalf("Content-Disposition = %q", got)
	}
	if response.Header.Get("Content-Security-Policy") != "sandbox" ||
		response.Header.Get("X-Content-Type-Options") != "nosniff" ||
		response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing attachment security headers: %v", response.Header)
	}
}

func TestSettingsContractWithSessionAndScopedToken(t *testing.T) {
	app, server := newHTTPTestServer(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, server.URL+"/api/v1/settings/mail.page_size", strings.NewReader(`{"value":"80"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-OpenMailX-Session", testSessionToken)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("session settings update status = %d, want 200", response.StatusCode)
	}

	secret, err := app.CreateApiToken(t.Context(), app.UserPrincipal(), service.CreateApiTokenInput{
		Name: "settings reader", Scopes: []string{"settings.read"},
	})
	if err != nil {
		t.Fatalf("create scoped token: %v", err)
	}
	request, err = http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/settings", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+secret.Value)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("settings read status = %d, want 200", response.StatusCode)
	}
	var page struct {
		Items []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Key != "mail.page_size" || page.Items[0].Value != "80" {
		t.Fatalf("unexpected settings: %+v", page.Items)
	}

	request, err = http.NewRequestWithContext(t.Context(), http.MethodPatch, server.URL+"/api/v1/settings/mail.page_size", strings.NewReader(`{"value":"wrong scope"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+secret.Value)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("read-only token update status = %d, want 403", response.StatusCode)
	}
}

func TestSessionConfigAndStaticSecurityHeaders(t *testing.T) {
	_, server := newHTTPTestServer(t)
	for _, path := range []string{"/session-config.js", "/"} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, response.StatusCode)
		}
		if response.Header.Get("X-Frame-Options") != "DENY" || response.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s is missing defensive headers", path)
		}
		if path == "/session-config.js" {
			if response.Header.Get("Cross-Origin-Resource-Policy") != "same-origin" {
				t.Fatal("session config is not protected by same-origin CORP")
			}
			if !strings.Contains(string(body), testSessionToken) {
				t.Fatal("session config did not contain the local session token")
			}
		}
	}
}
