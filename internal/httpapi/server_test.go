package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/buildinfo"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/platformcaps"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
	"github.com/openmailx/openmailx/internal/testsupport"
)

const testSessionToken = "omx_session_test-only-token"

func newHTTPTestServer(t *testing.T) (*service.Service, *httptest.Server) {
	t.Helper()
	app, _, server := newHTTPTestServerWithStore(t)
	return app, server
}

func newHTTPTestServerWithStore(t *testing.T) (*service.Service, *store.Store, *httptest.Server) {
	return newHTTPTestServerWithStoreAndCapabilities(t, nil)
}

func newHTTPTestServerWithCapabilities(
	t *testing.T,
	capabilities *platformcaps.Registry,
) (*service.Service, *httptest.Server) {
	t.Helper()
	app, _, server := newHTTPTestServerWithStoreAndCapabilities(t, capabilities)
	return app, server
}

func newHTTPTestServerWithStoreAndCapabilities(
	t *testing.T,
	capabilities *platformcaps.Registry,
) (*service.Service, *store.Store, *httptest.Server) {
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
	api := New(app, testSessionToken, logger)
	if capabilities != nil {
		api = NewWithCapabilities(app, testSessionToken, logger, capabilities)
	}
	server := httptest.NewServer(api.Handler())
	t.Cleanup(server.Close)
	return app, database, server
}

func registerHTTPAdmin(t *testing.T, app *service.Service) (model.Principal, string) {
	t.Helper()
	result, err := app.Register(t.Context(), service.RegisterInput{
		Name: "Test Admin", Username: "admin", Password: "admin-password-123",
	})
	if err != nil {
		t.Fatalf("register admin: %v", err)
	}
	if result.Session == nil {
		t.Fatal("first registration did not create a session")
	}
	principal, err := app.AuthenticateUserSession(t.Context(), result.Session.SessionToken)
	if err != nil {
		t.Fatalf("authenticate admin: %v", err)
	}
	return principal, result.Session.SessionToken
}

func setUserSession(request *http.Request, token string) {
	request.Header.Set("X-OpenMailX-Session", testSessionToken)
	request.Header.Set(userSessionHeader, token)
}

func requireNoErrorForHTTP(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func requireErrorIsForHTTP(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("expected %v, got %v", target, err)
	}
}

func TestApplicationContentSecurityPolicySupportsRemoteMailImages(t *testing.T) {
	for _, directive := range []string{
		"default-src 'self'",
		"img-src 'self' data: blob: http: https:",
		"connect-src 'self' http://127.0.0.1:* http://localhost:* ws://127.0.0.1:* ws://localhost:*",
		"frame-ancestors 'none'",
		"base-uri 'self'",
		"form-action 'self'",
	} {
		if !strings.Contains(applicationContentSecurityPolicy, directive) {
			t.Fatalf("application CSP is missing %q: %s", directive, applicationContentSecurityPolicy)
		}
	}
}

func TestUpdateAccountAccentContract(t *testing.T) {
	app, database, server := newHTTPTestServerWithStore(t)
	principal, userToken := registerHTTPAdmin(t, app)
	account := testsupport.CreateAccount(t, database, principal, "imap", "Support", "support@example.com", "#2864dc")
	request := func(method, path, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(
			t.Context(),
			method,
			server.URL+path,
			strings.NewReader(body),
		)
		if err != nil {
			t.Fatal(err)
		}
		setUserSession(req, userToken)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}

	accountPath := "/api/v1/accounts/" + account.ID
	response := request(
		http.MethodPatch,
		accountPath,
		`{"accent":"#12ABEF"}`,
	)
	var updated model.Account
	if err := json.NewDecoder(response.Body).Decode(&updated); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || updated.Accent != "#12abef" {
		t.Fatalf("update account accent = %d %+v", response.StatusCode, updated)
	}

	for _, body := range []string{
		`{"accent":"blue"}`,
		`{"accent":"#112233","name":"Unexpected"}`,
	} {
		response = request(http.MethodPatch, accountPath, body)
		var failure struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.NewDecoder(response.Body).Decode(&failure); err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusUnprocessableEntity ||
			failure.Error.Code != "VALIDATION_ERROR" {
			t.Fatalf("invalid account accent = %d %+v", response.StatusCode, failure.Error)
		}
	}
}

func TestPasswordRecoveryContract(t *testing.T) {
	app, server := newHTTPTestServer(t)
	registered, err := app.Register(t.Context(), service.RegisterInput{
		Name: "Owner", Username: "owner", Password: "initial-password",
	})
	requireNoErrorForHTTP(t, err)
	if registered.RecoveryCode == "" || registered.Session == nil {
		t.Fatalf("registration = %+v, want a recovery code and session", registered)
	}

	resetRequest, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/auth/password/reset",
		strings.NewReader(`{
			"username":"owner",
			"recoveryCode":"`+registered.RecoveryCode+`",
			"newPassword":"replacement-password"
		}`),
	)
	requireNoErrorForHTTP(t, err)
	resetRequest.Header.Set("X-OpenMailX-Session", testSessionToken)
	resetRequest.Header.Set("Content-Type", "application/json")
	resetResponse, err := http.DefaultClient.Do(resetRequest)
	requireNoErrorForHTTP(t, err)
	_ = resetResponse.Body.Close()
	if resetResponse.StatusCode != http.StatusNoContent {
		t.Fatalf("reset password status = %d, want %d", resetResponse.StatusCode, http.StatusNoContent)
	}

	_, err = app.AuthenticateUserSession(t.Context(), registered.Session.SessionToken)
	requireErrorIsForHTTP(t, err, apperrors.ErrUnauthorized)
	recovered, err := app.Login(t.Context(), service.LoginInput{
		Username: "owner", Password: "replacement-password",
	})
	requireNoErrorForHTTP(t, err)

	generateRequest, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/auth/recovery-code",
		strings.NewReader(`{"password":"replacement-password"}`),
	)
	requireNoErrorForHTTP(t, err)
	setUserSession(generateRequest, recovered.SessionToken)
	generateRequest.Header.Set("Content-Type", "application/json")
	generateResponse, err := http.DefaultClient.Do(generateRequest)
	requireNoErrorForHTTP(t, err)
	var generated service.RecoveryCodeResult
	requireNoErrorForHTTP(t, json.NewDecoder(generateResponse.Body).Decode(&generated))
	_ = generateResponse.Body.Close()
	if generateResponse.StatusCode != http.StatusOK || generated.RecoveryCode == "" {
		t.Fatalf("generate recovery code = %d %+v", generateResponse.StatusCode, generated)
	}

	statusRequest, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+"/api/v1/auth/recovery-code",
		nil,
	)
	requireNoErrorForHTTP(t, err)
	setUserSession(statusRequest, recovered.SessionToken)
	statusResponse, err := http.DefaultClient.Do(statusRequest)
	requireNoErrorForHTTP(t, err)
	var recoveryStatus service.RecoveryCodeStatus
	requireNoErrorForHTTP(t, json.NewDecoder(statusResponse.Body).Decode(&recoveryStatus))
	_ = statusResponse.Body.Close()
	if statusResponse.StatusCode != http.StatusOK || !recoveryStatus.Configured {
		t.Fatalf("recovery code status = %d %+v", statusResponse.StatusCode, recoveryStatus)
	}
}

func TestWailsPreflightAllowsPutConfigurationRequests(t *testing.T) {
	_, server := newHTTPTestServer(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodOptions, server.URL+"/api/v1/mail/spam-filter", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", "wails://wails")
	request.Header.Set("Access-Control-Request-Method", http.MethodPut)
	request.Header.Set("Access-Control-Request-Headers", "content-type,x-openmailx-session,x-openmailx-user-session")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("PUT preflight status = %d, want 204", response.StatusCode)
	}
	if response.Header.Get("Access-Control-Allow-Origin") != "wails://wails" {
		t.Fatalf("PUT preflight origin = %q", response.Header.Get("Access-Control-Allow-Origin"))
	}
	allowedMethods := make(map[string]bool)
	for _, method := range strings.Split(response.Header.Get("Access-Control-Allow-Methods"), ",") {
		allowedMethods[strings.TrimSpace(method)] = true
	}
	if !allowedMethods[http.MethodPut] {
		t.Fatalf("PUT preflight methods = %q", response.Header.Get("Access-Control-Allow-Methods"))
	}
}

func TestPWAStaticAssetsUseInstallableContentTypes(t *testing.T) {
	_, server := newHTTPTestServer(t)
	tests := []struct {
		path        string
		contentType string
	}{
		{path: "/site.webmanifest", contentType: "application/manifest+json; charset=utf-8"},
		{path: "/sw.js", contentType: "text/javascript; charset=utf-8"},
		{path: "/icon-192.png", contentType: "image/png"},
		{path: "/apple-touch-icon.png", contentType: "image/png"},
	}
	for _, test := range tests {
		if test.path == "/sw.js" && !pwaAssetsExpected() {
			continue
		}
		response, err := http.Get(server.URL + test.path)
		if err != nil {
			t.Fatalf("GET %s: %v", test.path, err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", test.path, response.StatusCode)
		}
		if got := response.Header.Get("Content-Type"); got != test.contentType {
			t.Fatalf("GET %s Content-Type = %q, want %q", test.path, got, test.contentType)
		}
	}
	response, err := http.Get(server.URL + "/site.webmanifest")
	if err != nil {
		t.Fatalf("GET manifest: %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if response.Header.Get("Cache-Control") != "no-cache" || !bytes.Contains(body, []byte(`"display": "standalone"`)) {
		t.Fatalf("manifest headers/body = %v %s", response.Header, body)
	}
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
		{name: "workspace event stream", method: http.MethodGet, path: "/api/v1/events/stream"},
		{name: "read connection", method: http.MethodGet, path: "/api/v1/accounts/acct_test/connection"},
		{name: "update connection", method: http.MethodPatch, path: "/api/v1/accounts/acct_test/connection"},
		{name: "disconnect connection", method: http.MethodDelete, path: "/api/v1/accounts/acct_test/connection"},
		{name: "reconnect connection", method: http.MethodPost, path: "/api/v1/accounts/acct_test/connection/reconnect"},
		{name: "request sync", method: http.MethodPost, path: "/api/v1/accounts/acct_test/sync"},
		{name: "test mailbox connection", method: http.MethodPost, path: "/api/v1/accounts/imap/test"},
		{name: "permanently delete thread", method: http.MethodDelete, path: "/api/v1/threads/thr_test"},
		{name: "empty trash", method: http.MethodDelete, path: "/api/v1/mail/trash"},
		{name: "read spam filter", method: http.MethodGet, path: "/api/v1/mail/spam-filter"},
		{name: "update spam filter", method: http.MethodPut, path: "/api/v1/mail/spam-filter"},
		{name: "generate AI spam keywords", method: http.MethodPost, path: "/api/v1/mail/spam-filter/ai-keywords"},
		{name: "generate AI attachment filter", method: http.MethodPost, path: "/api/v1/attachments/collection/ai-filter"},
		{name: "daily AI summary", method: http.MethodPost, path: "/api/v1/ai-assistant/daily-summary"},
		{name: "read translation config", method: http.MethodGet, path: "/api/v1/translation/config"},
		{name: "update translation config", method: http.MethodPut, path: "/api/v1/translation/config"},
		{name: "test translation provider", method: http.MethodPost, path: "/api/v1/translation/test"},
		{name: "translate mail", method: http.MethodPost, path: "/api/v1/translation/actions"},
		{name: "retry outbox", method: http.MethodPost, path: "/api/v1/outbox/send_test/retry"},
		{name: "list notification channels", method: http.MethodGet, path: "/api/v1/notification-channels"},
		{name: "create notification channel", method: http.MethodPost, path: "/api/v1/notification-channels"},
		{name: "update notification channel", method: http.MethodPatch, path: "/api/v1/notification-channels/ntc_test"},
		{name: "delete notification channel", method: http.MethodDelete, path: "/api/v1/notification-channels/ntc_test"},
		{name: "test notification channel", method: http.MethodPost, path: "/api/v1/notification-channels/ntc_test/test"},
		{name: "list notification deliveries", method: http.MethodGet, path: "/api/v1/notification-deliveries"},
		{name: "list calendar subscriptions", method: http.MethodGet, path: "/api/v1/calendar-subscriptions"},
		{name: "create calendar subscription", method: http.MethodPost, path: "/api/v1/calendar-subscriptions"},
		{name: "update calendar subscription", method: http.MethodPatch, path: "/api/v1/calendar-subscriptions/ics_test"},
		{name: "delete calendar subscription", method: http.MethodDelete, path: "/api/v1/calendar-subscriptions/ics_test"},
		{name: "sync calendar subscription", method: http.MethodPost, path: "/api/v1/calendar-subscriptions/ics_test/sync"},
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

func TestBootstrapIncludesPlatformCapabilities(t *testing.T) {
	app, server := newHTTPTestServer(t)
	_, userToken := registerHTTPAdmin(t, app)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/bootstrap", nil)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("bootstrap status = %d, want 200", response.StatusCode)
	}
	var bootstrap model.Bootstrap
	if err := json.NewDecoder(response.Body).Decode(&bootstrap); err != nil {
		t.Fatalf("decode bootstrap: %v", err)
	}
	capabilities := make(map[platformcaps.ID]platformcaps.Capability, len(bootstrap.Capabilities))
	for _, capability := range bootstrap.Capabilities {
		capabilities[capability.ID] = capability
	}
	if capability := capabilities[platformcaps.WebPWAInstall]; !capability.Available {
		t.Fatalf("default web PWA capability = %+v", capability)
	}
	if capability := capabilities[platformcaps.AuthGatewayPasswordChange]; capability.Available ||
		capability.Reason != platformcaps.ReasonPlatformUnsupported {
		t.Fatalf("default web gateway password capability = %+v", capability)
	}
}

func TestConnectionResponseNeverReturnsCredentials(t *testing.T) {
	app, database, server := newHTTPTestServerWithStore(t)
	principal, userToken := registerHTTPAdmin(t, app)
	account := testsupport.CreateAccount(t, database, principal, "imap", "Private Mail", "private@example.com", "")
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
	setUserSession(request, userToken)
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
	if bytes.Contains(body, []byte("secret-value")) ||
		bytes.Contains(body, []byte(`"imapPassword"`)) ||
		bytes.Contains(body, []byte(`"smtpPassword"`)) {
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
	app, database, server := newHTTPTestServerWithStore(t)
	principal, userToken := registerHTTPAdmin(t, app)
	testsupport.SeedWorkspace(t, database, principal, time.Now().UTC())

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+"/api/v1/attachments/att_demo_1/download",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || !bytes.HasPrefix(body, []byte("%PDF")) {
		t.Fatalf("download status = %d, body = %q", response.StatusCode, body[:min(len(body), 64)])
	}
	if got := response.Header.Get("Content-Type"); got != "application/pdf" {
		t.Fatalf("Content-Type = %q, want application/pdf", got)
	}
	if got := response.Header.Get("Content-Disposition"); !strings.Contains(got, "launch-review.pdf") || !strings.HasPrefix(got, "attachment") {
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
	principal, userToken := registerHTTPAdmin(t, app)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, server.URL+"/api/v1/settings/mail.page_size", strings.NewReader(`{"value":"80"}`))
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("session settings update status = %d, want 200", response.StatusCode)
	}

	secret, err := app.CreateApiToken(t.Context(), principal, service.CreateApiTokenInput{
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
			if !strings.Contains(string(body), `window.__OPENMAILX_VERSION__="`+buildinfo.Version+`";`) {
				t.Fatal("session config did not contain the application version")
			}
		}
	}

	response, err := http.Get(server.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var health map[string]string
	if err := json.NewDecoder(response.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if health["version"] != buildinfo.Version {
		t.Fatalf("health version = %q, want %q", health["version"], buildinfo.Version)
	}
}

func TestLocalServerRejectsDNSRebindingHost(t *testing.T) {
	_, server := newHTTPTestServer(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/session-config.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "attacker.example"
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("rebound Host status = %d, want 403", response.StatusCode)
	}
	if strings.Contains(string(body), testSessionToken) {
		t.Fatal("rebound Host response exposed the local session token")
	}
}

func TestHealthReportsRuntimeInstanceID(t *testing.T) {
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x73}, 32))
	if err != nil {
		t.Fatal(err)
	}
	app := service.New(database)
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})
	api := New(app, testSessionToken, slog.New(slog.NewTextHandler(io.Discard, nil)))
	api.SetInstanceID("runtime_test")
	server := httptest.NewServer(api.Handler())
	t.Cleanup(server.Close)

	response, err := http.Get(server.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var health map[string]string
	if err := json.NewDecoder(response.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if health["service"] != "openmailx" || health["instanceId"] != "runtime_test" {
		t.Fatalf("health response = %v", health)
	}
}

func TestLocalServerRejectsCrossSiteBrowserRequests(t *testing.T) {
	_, server := newHTTPTestServer(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/session-config.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", "https://attacker.example")
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site request status = %d, want 403", response.StatusCode)
	}
	if strings.Contains(string(body), testSessionToken) {
		t.Fatal("cross-site response exposed the local session token")
	}
}

func TestMultiUserRegistrationInvitationAndLogoutContract(t *testing.T) {
	_, server := newHTTPTestServer(t)
	do := func(method, path, userToken string, body string) *http.Response {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-OpenMailX-Session", testSessionToken)
		if userToken != "" {
			request.Header.Set(userSessionHeader, userToken)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	response := do(http.MethodGet, "/api/v1/auth/status", "", "")
	var status model.AuthStatus
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || !status.SetupRequired || status.Authenticated {
		t.Fatalf("initial auth status = %d %+v", response.StatusCode, status)
	}

	response = do(http.MethodPost, "/api/v1/auth/register", "", `{
		"name":"Owner","username":"owner","password":"owner-password-123"
	}`)
	var admin model.RegistrationResult
	if err := json.NewDecoder(response.Body).Decode(&admin); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusCreated || admin.Session == nil || admin.User.Role != model.RoleAdmin {
		t.Fatalf("admin registration = %d %+v", response.StatusCode, admin)
	}
	adminToken := admin.Session.SessionToken

	response = do(http.MethodPost, "/api/v1/invitations", adminToken, `{
		"code":"studio-2026","label":"Studio","maxUses":2
	}`)
	var invitation model.Invitation
	if err := json.NewDecoder(response.Body).Decode(&invitation); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusCreated || invitation.Code != "STUDIO-2026" {
		t.Fatalf("invitation = %d %+v", response.StatusCode, invitation)
	}

	response = do(http.MethodPost, "/api/v1/auth/register", "", `{
		"name":"Member","username":"member","password":"member-password-123","inviteCode":"studio-2026"
	}`)
	var member model.RegistrationResult
	if err := json.NewDecoder(response.Body).Decode(&member); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusCreated || member.Session == nil || member.User.Role != model.RoleUser {
		t.Fatalf("invited registration = %d %+v", response.StatusCode, member)
	}

	response = do(http.MethodGet, "/api/v1/users", member.Session.SessionToken, "")
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("member user list status = %d, want 403", response.StatusCode)
	}
	response = do(http.MethodPost, "/api/v1/auth/logout", adminToken, "")
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("logout status = %d", response.StatusCode)
	}
	response = do(http.MethodGet, "/api/v1/auth/status", adminToken, "")
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if status.Authenticated {
		t.Fatalf("revoked session remained authenticated: %+v", status)
	}
}

func TestUserAndInvitationManagementContract(t *testing.T) {
	app, server := newHTTPTestServer(t)
	admin, adminToken := registerHTTPAdmin(t, app)
	invitation, err := app.CreateInvitation(t.Context(), admin, service.CreateInvitationInput{
		Code: "MANAGE-ME", Label: "Initial", MaxUses: 2,
	})
	if err != nil {
		t.Fatalf("create invitation: %v", err)
	}
	member, err := app.Register(t.Context(), service.RegisterInput{
		Name: "Member", Username: "member", Password: "member-password-123", InviteCode: invitation.Code,
	})
	if err != nil || member.Session == nil {
		t.Fatalf("register member: %v, %+v", err, member)
	}
	do := func(method, path, token, body string) *http.Response {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		setUserSession(request, token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}

	response := do(http.MethodPatch, "/api/v1/users/"+member.User.ID, member.Session.SessionToken, `{"name":"Blocked"}`)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("member update by member status = %d, want 403", response.StatusCode)
	}
	response = do(http.MethodPatch, "/api/v1/invitations/"+invitation.ID, member.Session.SessionToken, `{"label":"Blocked"}`)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("invitation update by member status = %d, want 403", response.StatusCode)
	}

	response = do(http.MethodPatch, "/api/v1/users/"+member.User.ID, adminToken, `{
		"name":"Updated Member","username":"updated.member","password":"updated-password-123","status":"disabled"
	}`)
	var updated model.User
	if err := json.NewDecoder(response.Body).Decode(&updated); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || updated.Name != "Updated Member" || updated.Username != "updated.member" || updated.Status != "disabled" {
		t.Fatalf("updated user = %d %+v", response.StatusCode, updated)
	}
	_, err = app.Login(t.Context(), service.LoginInput{Username: "updated.member", Password: "updated-password-123"})
	if appErr, ok := apperrors.As(err); !ok || appErr.Code != "ACCOUNT_NOT_ACTIVE" {
		t.Fatalf("disabled login error = %v", err)
	}

	response = do(http.MethodPatch, "/api/v1/invitations/"+invitation.ID, adminToken, `{
		"label":"Updated invite","maxUses":0,"clearExpiresAt":true
	}`)
	var updatedInvitation model.Invitation
	if err := json.NewDecoder(response.Body).Decode(&updatedInvitation); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || updatedInvitation.Label != "Updated invite" ||
		updatedInvitation.MaxUses != 0 || updatedInvitation.ExpiresAt != nil {
		t.Fatalf("updated invitation = %d %+v", response.StatusCode, updatedInvitation)
	}

	response = do(http.MethodPatch, "/api/v1/users/"+admin.ID, adminToken, `{"role":"user"}`)
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusConflict || body.Error.Code != "USER_SELF_PROTECTED" {
		t.Fatalf("self role change = %d %+v", response.StatusCode, body.Error)
	}
}

func TestPINLockUnlockAndLocalPasswordResetContract(t *testing.T) {
	app, server := newHTTPTestServer(t)
	_, userToken := registerHTTPAdmin(t, app)
	request := func(method, path, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(
			t.Context(),
			method,
			server.URL+path,
			strings.NewReader(body),
		)
		if err != nil {
			t.Fatal(err)
		}
		setUserSession(req, userToken)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}

	response := request(http.MethodPost, "/api/v1/auth/pin/configure", `{
		"pin":"4826","timeoutSeconds":300,"autoLockEnabled":true
	}`)
	var status model.PINStatus
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || !status.Configured || !status.AutoLockEnabled || status.Locked {
		t.Fatalf("configure PIN = %d %+v", response.StatusCode, status)
	}

	response = request(http.MethodPost, "/api/v1/auth/pin/lock", "")
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || !status.Locked {
		t.Fatalf("lock PIN = %d %+v", response.StatusCode, status)
	}

	response = request(http.MethodGet, "/api/v1/accounts", "")
	var lockedError struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&lockedError); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusLocked || lockedError.Error.Code != "PIN_LOCKED" {
		t.Fatalf("locked workspace = %d %+v", response.StatusCode, lockedError)
	}

	response = request(http.MethodGet, "/api/v1/auth/pin/status", "")
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || !status.Locked {
		t.Fatalf("locked PIN status = %d %+v", response.StatusCode, status)
	}

	response = request(http.MethodPost, "/api/v1/auth/pin/reset", `{
		"password":"wrong-password","pin":"135790"
	}`)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong-password PIN reset status = %d, want 401", response.StatusCode)
	}
	response = request(http.MethodPost, "/api/v1/auth/pin/reset", `{
		"password":"admin-password-123","pin":"135790"
	}`)
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || status.Locked {
		t.Fatalf("password PIN reset = %d %+v", response.StatusCode, status)
	}

	response = request(http.MethodPost, "/api/v1/auth/pin/activity", "")
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent ||
		response.Header.Get(pinUnlockedUntilHeader) == "" {
		t.Fatalf("PIN activity status = %d, lease header = %q",
			response.StatusCode, response.Header.Get(pinUnlockedUntilHeader))
	}

	response = request(http.MethodGet, "/api/v1/accounts", "")
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK ||
		response.Header.Get(pinUnlockedUntilHeader) == "" {
		t.Fatalf("unlocked workspace status = %d, lease header = %q",
			response.StatusCode, response.Header.Get(pinUnlockedUntilHeader))
	}
}

func TestMailProviderCatalogAndDiscoveryContract(t *testing.T) {
	app, server := newHTTPTestServer(t)
	_, userToken := registerHTTPAdmin(t, app)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/accounts/presets", nil)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var presets struct {
		Items []struct {
			ID            string `json:"id"`
			AuthType      string `json:"authType"`
			OAuthProvider string `json:"oauthProvider"`
			POP3Host      string `json:"pop3Host"`
			IMAPHost      string `json:"imapHost"`
			SMTPHost      string `json:"smtpHost"`
		} `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&presets); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || len(presets.Items) < 9 {
		t.Fatalf("mail presets response = %d %+v", response.StatusCode, presets.Items)
	}
	foundGmail, foundMicrosoft := false, false
	for _, preset := range presets.Items {
		if preset.ID == "gmail" && preset.AuthType == "password" &&
			preset.POP3Host == "pop.gmail.com" && preset.IMAPHost == "imap.gmail.com" &&
			preset.SMTPHost == "smtp.gmail.com" {
			foundGmail = true
		}
		if preset.ID == "microsoft" && preset.AuthType == "oauth2" &&
			preset.OAuthProvider == "microsoft" &&
			preset.IMAPHost == "outlook.office365.com" &&
			preset.SMTPHost == "smtp.office365.com" {
			foundMicrosoft = true
		}
	}
	if !foundGmail || !foundMicrosoft {
		t.Fatalf("mail presets missing password providers: %+v", presets.Items)
	}

	request, err = http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/accounts/discover",
		strings.NewReader(`{"email":"person@outlook.com"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var discovered struct {
		ProviderID    string `json:"providerId"`
		AuthType      string `json:"authType"`
		OAuthProvider string `json:"oauthProvider"`
		Source        string `json:"source"`
		IMAPHost      string `json:"imapHost"`
		SMTPHost      string `json:"smtpHost"`
	}
	if err := json.NewDecoder(response.Body).Decode(&discovered); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK ||
		discovered.ProviderID != "microsoft" ||
		discovered.AuthType != "oauth2" ||
		discovered.OAuthProvider != "microsoft" ||
		discovered.Source != "known" ||
		discovered.IMAPHost != "outlook.office365.com" ||
		discovered.SMTPHost != "smtp.office365.com" {
		t.Fatalf("mailbox discovery = %d %+v", response.StatusCode, discovered)
	}
}

func TestAttachmentCollectionAPIContract(t *testing.T) {
	app, database, server := newHTTPTestServerWithStore(t)
	principal, userToken := registerHTTPAdmin(t, app)
	testsupport.SeedWorkspace(t, database, principal, time.Now().UTC())

	request, err := http.NewRequestWithContext(
		t.Context(), http.MethodGet, server.URL+"/api/v1/attachments/collection/options", nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var options service.AttachmentCollectionOptions
	if err := json.NewDecoder(response.Body).Decode(&options); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || len(options.Accounts) != 2 ||
		options.Limits.MaxItems == 0 || options.Limits.MaxArchiveBytes == 0 {
		t.Fatalf("attachment collection options = %d %+v", response.StatusCode, options)
	}

	queryBody := `{"filePatterns":["*.pdf"],"sourceChannels":["all"]}`
	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodPost, server.URL+"/api/v1/attachments/collection/query",
		strings.NewReader(queryBody),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var result service.AttachmentCollectionResult
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || result.TotalCount != 3 || len(result.Items) != 3 ||
		result.TotalBytes <= 0 || result.Truncated {
		t.Fatalf("attachment collection query = %d %+v", response.StatusCode, result)
	}
	for _, item := range result.Items {
		if item.AttachmentID == "" || item.AccountID == "" || item.FolderID == "" || item.Filename == "" {
			t.Fatalf("incomplete attachment collection item = %+v", item)
		}
	}

	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodPost, server.URL+"/api/v1/attachments/collection/archive",
		strings.NewReader(queryBody),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	archiveBody, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK ||
		!strings.HasPrefix(response.Header.Get("Content-Type"), "application/zip") ||
		!strings.Contains(response.Header.Get("Content-Disposition"), "openmailx-attachments-") {
		t.Fatalf("attachment archive response = %d %q %q", response.StatusCode,
			response.Header.Get("Content-Type"), response.Header.Get("Content-Disposition"))
	}
	zipReader, err := zip.NewReader(bytes.NewReader(archiveBody), int64(len(archiveBody)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zipReader.File) != 3 {
		t.Fatalf("attachment archive entries = %d, want 3", len(zipReader.File))
	}

	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodPost, server.URL+"/api/v1/attachments/collection/query",
		strings.NewReader(`{"keywords":["september"],"senderEmails":["billing@paper.example"]}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var keywordResult service.AttachmentCollectionResult
	if err := json.NewDecoder(response.Body).Decode(&keywordResult); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || keywordResult.TotalCount != 1 ||
		keywordResult.Items[0].Filename != "invoice-2814.pdf" ||
		keywordResult.Items[0].SenderEmail != "billing@paper.example" {
		t.Fatalf("keyword attachment query = %d %+v", response.StatusCode, keywordResult)
	}

	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodGet, server.URL+"/api/v1/attachments/collection/downloads?q=invoice", nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var downloads struct {
		Items []service.AttachmentDownloadRecord `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&downloads); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || len(downloads.Items) != 1 ||
		downloads.Items[0].Filename != "invoice-2814.pdf" ||
		downloads.Items[0].DownloadCount != 1 || !downloads.Items[0].Available ||
		downloads.Items[0].SenderEmail != "billing@paper.example" {
		t.Fatalf("attachment download history = %d %+v", response.StatusCode, downloads.Items)
	}

	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodGet,
		server.URL+"/api/v1/attachments/"+result.Items[0].AttachmentID+"/download", nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("single attachment download = %d", response.StatusCode)
	}
	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodGet, server.URL+"/api/v1/attachments/collection/downloads", nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	downloads.Items = nil
	if err := json.NewDecoder(response.Body).Decode(&downloads); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || len(downloads.Items) != 3 {
		t.Fatalf("all attachment downloads = %d %+v", response.StatusCode, downloads.Items)
	}
	foundRedownload := false
	for _, item := range downloads.Items {
		if item.AttachmentID == result.Items[0].AttachmentID && item.DownloadCount == 2 {
			foundRedownload = true
		}
	}
	if !foundRedownload {
		t.Fatalf("redownload count was not recorded = %+v", downloads.Items)
	}

	ruleBody := `{"name":"发票 PDF","filter":{"keywords":["invoice"],"senderEmails":["billing@paper.example"]}}`
	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodPost, server.URL+"/api/v1/attachments/collection/rules",
		strings.NewReader(ruleBody),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var createdRule service.AttachmentCollectionFilterRule
	if err := json.NewDecoder(response.Body).Decode(&createdRule); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || createdRule.ID == "" || createdRule.Name != "发票 PDF" ||
		len(createdRule.Filter.Keywords) != 1 || createdRule.Filter.Keywords[0] != "invoice" {
		t.Fatalf("created attachment filter rule = %d %+v", response.StatusCode, createdRule)
	}
	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodGet, server.URL+"/api/v1/attachments/collection/rules", nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Items []service.AttachmentCollectionFilterRule `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&rules); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || len(rules.Items) != 1 || rules.Items[0].ID != createdRule.ID {
		t.Fatalf("attachment filter rules = %d %+v", response.StatusCode, rules.Items)
	}
	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodDelete,
		server.URL+"/api/v1/attachments/collection/rules/"+createdRule.ID, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("delete attachment filter rule = %d", response.StatusCode)
	}

	request, err = http.NewRequestWithContext(
		t.Context(), http.MethodPost, server.URL+"/api/v1/attachments/collection/archive",
		strings.NewReader(`{"filePatterns":["*.missing"]}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&failure); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNotFound || failure.Error.Code != "ATTACHMENT_COLLECTION_EMPTY" {
		t.Fatalf("empty attachment archive = %d %+v", response.StatusCode, failure.Error)
	}
}

type recordingMailTransport struct {
	verifyErr   error
	verifyCalls atomic.Int32
	imapUser    string
}

func (r *recordingMailTransport) Verify(_ context.Context, _ mailclient.Config, credentials mailclient.Credentials) error {
	r.verifyCalls.Add(1)
	r.imapUser = credentials.IMAPUsername
	return r.verifyErr
}

func (r *recordingMailTransport) VerifyPOP3(context.Context, mailclient.Config, mailclient.Credentials) error {
	r.verifyCalls.Add(1)
	return r.verifyErr
}

func (r *recordingMailTransport) OpenPOP3(context.Context, mailclient.Endpoint, mailclient.Credentials) (*mailclient.POP3Session, error) {
	return nil, errors.New("POP3 transport is not configured in this test")
}

func (r *recordingMailTransport) ListFolders(context.Context, mailclient.Endpoint, mailclient.Credentials) ([]mailclient.RemoteFolder, error) {
	return nil, nil
}

func (r *recordingMailTransport) FetchFolderBatches(
	context.Context, mailclient.Endpoint, mailclient.Credentials, string, mailclient.FolderCursor, time.Time, int,
	func(mailclient.FolderSnapshot, []mailclient.RemoteMessage) error,
) (mailclient.FolderSnapshot, error) {
	return mailclient.FolderSnapshot{}, nil
}

func (r *recordingMailTransport) WaitForMail(context.Context, mailclient.Endpoint, mailclient.Credentials, string) (bool, error) {
	return false, nil
}

func (r *recordingMailTransport) SetFlag(
	context.Context, mailclient.Endpoint, mailclient.Credentials, string, uint32, uint32, string, bool,
) error {
	return nil
}

func (r *recordingMailTransport) Move(
	context.Context, mailclient.Endpoint, mailclient.Credentials, string, uint32, uint32, string, string,
) (mailclient.MoveResult, error) {
	return mailclient.MoveResult{}, nil
}

func (r *recordingMailTransport) Delete(context.Context, mailclient.Endpoint, mailclient.Credentials, string, uint32, uint32) error {
	return nil
}

func (r *recordingMailTransport) Append(context.Context, mailclient.Endpoint, mailclient.Credentials, string, []byte, time.Time) error {
	return nil
}

func (r *recordingMailTransport) Send(
	context.Context, mailclient.Endpoint, mailclient.Credentials, string, []string, []byte,
) (mailclient.SendResult, error) {
	return mailclient.SendResult{}, nil
}

func newHTTPTestServerWithMailTransport(
	t *testing.T,
	transport service.MailTransport,
	capabilities *platformcaps.Registry,
) (*service.Service, *httptest.Server) {
	t.Helper()
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x73}, 32))
	if err != nil {
		t.Fatalf("open encrypted store: %v", err)
	}
	app := service.NewWithOptions(database, service.Options{
		MailTransport: transport,
	})
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	api := New(app, testSessionToken, logger)
	if capabilities != nil {
		api = NewWithCapabilities(app, testSessionToken, logger, capabilities)
	}
	server := httptest.NewServer(api.Handler())
	t.Cleanup(server.Close)
	return app, server
}

func TestAccountSettingsContract(t *testing.T) {
	app, database, server := newHTTPTestServerWithStore(t)
	principal, userToken := registerHTTPAdmin(t, app)
	account := testsupport.CreateAccount(t, database, principal, "imap", "Policy", "policy@example.com", "")
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := database.DB().ExecContext(t.Context(), `INSERT INTO account_connections(
		account_id, imap_host, imap_port, imap_security, imap_username,
		smtp_host, smtp_port, smtp_security, smtp_username, next_sync_at, created_at, updated_at
	) VALUES (?, 'imap.example.test', 993, 'tls', 'mailbox',
		'smtp.example.test', 465, 'tls', 'mailbox', ?, ?, ?)`,
		account.ID, now, now, now); err != nil {
		t.Fatalf("insert connection: %v", err)
	}

	request := func(body string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodPatch,
			server.URL+"/api/v1/accounts/"+account.ID+"/settings",
			strings.NewReader(body),
		)
		if err != nil {
			t.Fatal(err)
		}
		setUserSession(req, userToken)
		req.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		return response
	}

	response := request(`{"syncIntervalMinutes":15,"syncMessageLimit":250,"deleteBehavior":"server"}`)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("account settings status = %d, want 200", response.StatusCode)
	}
	var connection model.AccountConnection
	if err := json.NewDecoder(response.Body).Decode(&connection); err != nil {
		t.Fatal(err)
	}
	if connection.SyncIntervalMinutes != 15 || connection.SyncMessageLimit != 250 ||
		connection.DeleteBehavior != "server" {
		t.Fatalf("account settings response = %+v", connection)
	}

	response = request(`{"deleteBehavior":"everywhere"}`)
	failure := decodeFailureCode(t, response)
	if response.StatusCode != http.StatusUnprocessableEntity || failure != "VALIDATION_ERROR" {
		t.Fatalf("invalid delete behavior = %d %q", response.StatusCode, failure)
	}
}

func TestBackupRestoreContract(t *testing.T) {
	app, database, server := newHTTPTestServerWithStore(t)
	principal, userToken := registerHTTPAdmin(t, app)
	account := testsupport.CreateAccount(t, database, principal, "imap", "Backup", "backup@example.com", "")
	backup, err := app.CreateBackup(t.Context(), principal)
	requireNoErrorForHTTP(t, err)

	if _, err := database.DB().ExecContext(t.Context(),
		`UPDATE accounts SET accent = '#123456' WHERE id = ?`, account.ID); err != nil {
		t.Fatalf("change accent: %v", err)
	}

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/backups/"+backup.Filename+"/restore",
		nil,
	)
	requireNoErrorForHTTP(t, err)
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	requireNoErrorForHTTP(t, err)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("restore status = %d, body = %s", response.StatusCode, body)
	}
	var result service.BackupRestoreResult
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Restored != backup.Filename || result.SafetyBackup.Filename == "" ||
		result.SafetyBackup.Filename == backup.Filename {
		t.Fatalf("restore response = %+v", result)
	}
	var accent string
	if err := database.DB().QueryRowContext(t.Context(),
		"SELECT accent FROM accounts WHERE id = ?", account.ID).Scan(&accent); err != nil {
		t.Fatalf("read restored accent: %v", err)
	}
	if accent == "#123456" {
		t.Fatalf("restore kept the modified accent %q", accent)
	}

	missing, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/backups/missing.db/restore",
		nil,
	)
	requireNoErrorForHTTP(t, err)
	setUserSession(missing, userToken)
	missingResponse, err := http.DefaultClient.Do(missing)
	requireNoErrorForHTTP(t, err)
	defer missingResponse.Body.Close()
	if missingResponse.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("missing backup restore status = %d, want 422", missingResponse.StatusCode)
	}
}

func TestBackupDeleteContract(t *testing.T) {
	app, _, server := newHTTPTestServerWithStore(t)
	principal, userToken := registerHTTPAdmin(t, app)
	backup, err := app.CreateBackup(t.Context(), principal)
	requireNoErrorForHTTP(t, err)

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodDelete,
		server.URL+"/api/v1/backups/"+backup.Filename,
		nil,
	)
	requireNoErrorForHTTP(t, err)
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	requireNoErrorForHTTP(t, err)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("delete status = %d, body = %s", response.StatusCode, body)
	}
	backups, err := app.ListBackups(t.Context(), principal)
	requireNoErrorForHTTP(t, err)
	for _, item := range backups {
		if item.Filename == backup.Filename {
			t.Fatalf("backup %s still listed after delete", backup.Filename)
		}
	}

	missing, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodDelete,
		server.URL+"/api/v1/backups/missing.db",
		nil,
	)
	requireNoErrorForHTTP(t, err)
	setUserSession(missing, userToken)
	missingResponse, err := http.DefaultClient.Do(missing)
	requireNoErrorForHTTP(t, err)
	defer missingResponse.Body.Close()
	if missingResponse.StatusCode != http.StatusNotFound {
		t.Fatalf("missing backup delete status = %d, want 404", missingResponse.StatusCode)
	}

	invalid, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodDelete,
		server.URL+"/api/v1/backups/..%2Fworkspace.db",
		nil,
	)
	requireNoErrorForHTTP(t, err)
	setUserSession(invalid, userToken)
	invalidResponse, err := http.DefaultClient.Do(invalid)
	requireNoErrorForHTTP(t, err)
	defer invalidResponse.Body.Close()
	if invalidResponse.StatusCode != http.StatusUnprocessableEntity && invalidResponse.StatusCode != http.StatusNotFound {
		t.Fatalf("invalid backup delete status = %d", invalidResponse.StatusCode)
	}
}

func decodeFailureCode(t *testing.T, response *http.Response) string {
	t.Helper()
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&failure); err != nil {
		t.Fatal(err)
	}
	return failure.Error.Code
}
