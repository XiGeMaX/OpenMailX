package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/buildinfo"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/platformcaps"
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
	return newHTTPTestServerWithStoreAndOAuth(t, capabilities, mailoauth.Config{})
}

func newHTTPTestServerWithStoreAndOAuth(
	t *testing.T,
	capabilities *platformcaps.Registry,
	oauthConfig mailoauth.Config,
) (*service.Service, *store.Store, *httptest.Server) {
	t.Helper()
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x73}, 32))
	if err != nil {
		t.Fatalf("open encrypted store: %v", err)
	}
	app := service.NewWithOAuth(database, oauthConfig)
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

	response := request(
		http.MethodPost,
		"/api/v1/accounts",
		`{"name":"Support","email":"support@example.com"}`,
	)
	var account model.Account
	if err := json.NewDecoder(response.Body).Decode(&account); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusCreated || account.ID == "" {
		t.Fatalf("create account = %d %+v", response.StatusCode, account)
	}

	accountPath := "/api/v1/accounts/" + account.ID
	response = request(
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

func TestDeleteLocalWorkspaceContract(t *testing.T) {
	app, server := newHTTPTestServer(t)
	admin, userToken := registerHTTPAdmin(t, app)
	account, err := app.CreateAccount(t.Context(), admin, model.Account{
		Provider: "local", Name: "Personal", Email: "personal@example.test",
	})
	requireNoErrorForHTTP(t, err)
	remote, err := app.CreateAccount(t.Context(), admin, model.Account{
		Provider: "imap", Name: "Remote", Email: "remote@example.test",
	})
	requireNoErrorForHTTP(t, err)

	deleteRequest := func(accountID string) *http.Response {
		t.Helper()
		request, requestErr := http.NewRequestWithContext(
			t.Context(),
			http.MethodDelete,
			server.URL+"/api/v1/accounts/"+accountID,
			nil,
		)
		requireNoErrorForHTTP(t, requestErr)
		setUserSession(request, userToken)
		response, requestErr := http.DefaultClient.Do(request)
		requireNoErrorForHTTP(t, requestErr)
		return response
	}

	remoteResponse := deleteRequest(remote.ID)
	var remoteError struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	requireNoErrorForHTTP(t, json.NewDecoder(remoteResponse.Body).Decode(&remoteError))
	_ = remoteResponse.Body.Close()
	if remoteResponse.StatusCode != http.StatusConflict || remoteError.Error.Code != "ACCOUNT_NOT_DELETABLE" {
		t.Fatalf("delete remote account = %d %+v", remoteResponse.StatusCode, remoteError)
	}

	deleteResponse := deleteRequest(account.ID)
	_, _ = io.Copy(io.Discard, deleteResponse.Body)
	_ = deleteResponse.Body.Close()
	if deleteResponse.StatusCode != http.StatusNoContent {
		t.Fatalf("delete local workspace status = %d, want %d", deleteResponse.StatusCode, http.StatusNoContent)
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
		{name: "list OAuth providers", method: http.MethodGet, path: "/api/v1/accounts/oauth/providers"},
		{name: "start OAuth", method: http.MethodPost, path: "/api/v1/accounts/oauth/gmail/start"},
		{name: "poll OAuth", method: http.MethodGet, path: "/api/v1/accounts/oauth/flows/test-flow"},
		{name: "complete manual OAuth", method: http.MethodPost, path: "/api/v1/accounts/oauth/flows/test-flow/authorization-code"},
		{name: "cancel OAuth", method: http.MethodDelete, path: "/api/v1/accounts/oauth/flows/test-flow"},
		{name: "mark OAuth current tab", method: http.MethodPost, path: "/api/v1/accounts/oauth/flows/test-flow/current-tab"},
		{name: "reauthorize OAuth", method: http.MethodPost, path: "/api/v1/accounts/acct_test/connection/oauth/gmail/start"},
		{name: "request sync", method: http.MethodPost, path: "/api/v1/accounts/acct_test/sync"},
		{name: "test mailbox connection", method: http.MethodPost, path: "/api/v1/accounts/imap/test"},
		{name: "permanently delete thread", method: http.MethodDelete, path: "/api/v1/threads/thr_test"},
		{name: "empty trash", method: http.MethodDelete, path: "/api/v1/mail/trash"},
		{name: "read spam filter", method: http.MethodGet, path: "/api/v1/mail/spam-filter"},
		{name: "update spam filter", method: http.MethodPut, path: "/api/v1/mail/spam-filter"},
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

func TestDemoWorkspaceIsOnlyAvailableForBetaTags(t *testing.T) {
	tests := []struct {
		version string
		status  int
	}{
		{version: "0.3.4", status: http.StatusNotFound},
		{version: "0.3.4-rc.1", status: http.StatusNotFound},
		{version: "0.3.4-beta", status: http.StatusCreated},
		{version: "0.3.4-beta.1", status: http.StatusCreated},
	}
	for _, test := range tests {
		t.Run(test.version, func(t *testing.T) {
			previousVersion := buildinfo.Version
			buildinfo.Version = test.version
			t.Cleanup(func() {
				buildinfo.Version = previousVersion
			})

			app, server := newHTTPTestServer(t)
			_, userSession := registerHTTPAdmin(t, app)
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/api/v1/demo/seed", nil)
			if err != nil {
				t.Fatal(err)
			}
			setUserSession(request, userSession)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != test.status {
				t.Fatalf("POST /api/v1/demo/seed status = %d, want %d", response.StatusCode, test.status)
			}
		})
	}
}

func TestMailOAuthProviderContractAndUnconfiguredStart(t *testing.T) {
	app, server := newHTTPTestServer(t)
	_, userToken := registerHTTPAdmin(t, app)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/accounts/oauth/providers", nil)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var providers struct {
		Items []struct {
			ID         string `json:"id"`
			Label      string `json:"label"`
			Configured bool   `json:"configured"`
		} `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&providers); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || len(providers.Items) != 2 ||
		providers.Items[0].ID != "gmail" || providers.Items[1].ID != "microsoft" ||
		providers.Items[0].Configured || providers.Items[1].Configured {
		t.Fatalf("OAuth provider list = %d %+v", response.StatusCode, providers.Items)
	}

	request, err = http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/accounts/oauth/gmail/start",
		strings.NewReader(`{"name":"Gmail","email":"person@gmail.com"}`),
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
	if response.StatusCode != http.StatusConflict || failure.Error.Code != "OAUTH_NOT_CONFIGURED" {
		t.Fatalf("unconfigured OAuth start = %d %+v", response.StatusCode, failure)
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
	if capability := capabilities[platformcaps.OAuthLoopbackCallback]; !capability.Available {
		t.Fatalf("default web OAuth capability = %+v", capability)
	}
	if capability := capabilities[platformcaps.OAuthBrowserLogin]; !capability.Available {
		t.Fatalf("default web browser-login capability = %+v", capability)
	}
	if capability := capabilities[platformcaps.WebPWAInstall]; !capability.Available {
		t.Fatalf("default web PWA capability = %+v", capability)
	}
	if capability := capabilities[platformcaps.AuthGatewayPasswordChange]; capability.Available ||
		capability.Reason != platformcaps.ReasonPlatformUnsupported {
		t.Fatalf("default web gateway password capability = %+v", capability)
	}
}

func TestFnOSLoopbackOnlyOAuthFallbackStillFailsBeforeAuthentication(t *testing.T) {
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{
		StandaloneTCP: platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigMissing},
	})
	_, server := newHTTPTestServerWithCapabilities(t, capabilities)
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/accounts/oauth/flows/test-flow/current-tab",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var failure struct {
		Error struct {
			Code    string            `json:"code"`
			Details map[string]string `json:"details"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&failure); err != nil {
		t.Fatalf("decode capability failure: %v", err)
	}
	if response.StatusCode != http.StatusNotImplemented ||
		failure.Error.Code != "CAPABILITY_UNAVAILABLE" ||
		failure.Error.Details["capability"] != string(platformcaps.OAuthLoopbackCallback) ||
		failure.Error.Details["reason"] != string(platformcaps.ReasonTransportUnsupported) {
		t.Fatalf("capability failure = %d %+v", response.StatusCode, failure.Error)
	}
}

func TestManualAuthorizationCodeRouteUsesBrowserLoginCapability(t *testing.T) {
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	_, server := newHTTPTestServerWithCapabilities(t, capabilities)
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/accounts/oauth/flows/test-flow/authorization-code",
		strings.NewReader(`{"code":"unused"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("manual OAuth capability status = %d, want 401 instead of capability failure", response.StatusCode)
	}
}

func TestMicrosoftOAuthUsesAuthorizationCodeWhenLoopbackCallbackIsAvailable(t *testing.T) {
	var deviceRequested atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/devicecode" {
			http.NotFound(w, r)
			return
		}
		deviceRequested.Store(true)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code":      "device-code",
			"user_code":        "ABCD-EFGH",
			"verification_uri": "https://microsoft.com/devicelogin",
			"expires_in":       900,
			"interval":         5,
			"message":          "Use the code in the browser",
		})
	}))
	defer provider.Close()
	app, _, server := newHTTPTestServerWithStoreAndOAuth(t, nil, mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID: "microsoft-client",
			Endpoints: mailoauth.ProviderEndpoints{
				DeviceCodeURL: provider.URL + "/devicecode",
			},
		},
	})
	_, userToken := registerHTTPAdmin(t, app)
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/accounts/oauth/microsoft/start",
		strings.NewReader(`{}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var started service.OAuthStartResult
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	authorization, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	query := authorization.Query()
	if response.StatusCode != http.StatusCreated ||
		authorization.Hostname() != "login.microsoftonline.com" ||
		query.Get("response_type") != "code" ||
		query.Get("code_challenge_method") != "S256" ||
		query.Get("code_challenge") == "" ||
		query.Get("redirect_uri") == "" ||
		started.UserCode != "" ||
		started.PollIntervalSeconds != 0 ||
		started.ManualAuthorizationCode ||
		started.FlowID == "" ||
		deviceRequested.Load() {
		t.Fatalf("Microsoft callback authorization start = %d %+v", response.StatusCode, started)
	}
}

func TestOAuthSwitchesMicrosoftToAuthorizationCodeReturnWithoutCallback(t *testing.T) {
	var deviceRequested atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/devicecode" {
			http.NotFound(w, r)
			return
		}
		deviceRequested.Store(true)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code":      "device-code",
			"user_code":        "ABCD-EFGH",
			"verification_uri": "https://microsoft.com/devicelogin",
			"expires_in":       900,
			"interval":         5,
		})
	}))
	defer provider.Close()
	app, _, server := newHTTPTestServerWithStoreAndOAuth(t, nil, mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID: "microsoft-client",
			Endpoints: mailoauth.ProviderEndpoints{
				DeviceCodeURL: provider.URL + "/devicecode",
			},
		},
	})
	_, userToken := registerHTTPAdmin(t, app)
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/accounts/oauth/microsoft/start",
		strings.NewReader(`{}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set(NoLoopbackOAuthCallbackHeader, "1")
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var started service.OAuthStartResult
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	authorization, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	query := authorization.Query()
	if response.StatusCode != http.StatusCreated ||
		!started.ManualAuthorizationCode ||
		started.UserCode != "" ||
		started.PollIntervalSeconds != 0 ||
		started.FlowID == "" ||
		authorization.Hostname() != "login.microsoftonline.com" ||
		query.Get("response_type") != "code" ||
		query.Get("redirect_uri") != mailoauth.ManualAuthorizationCodeRedirectURI ||
		query.Get("code_challenge_method") != "S256" ||
		query.Get("code_challenge") == "" ||
		deviceRequested.Load() {
		t.Fatalf("automatic Microsoft authorization-code return = %d %+v", response.StatusCode, started)
	}
}

func TestOAuthUsesRuntimeAppropriateFlowsWithoutCallback(t *testing.T) {
	var deviceRequests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/devicecode" {
			http.NotFound(w, r)
			return
		}
		deviceRequests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code":      "device-code",
			"user_code":        "ABCD-EFGH",
			"verification_uri": "https://microsoft.com/devicelogin",
			"expires_in":       900,
			"interval":         5,
		})
	}))
	defer provider.Close()
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	app, _, server := newHTTPTestServerWithStoreAndOAuth(t, capabilities, mailoauth.Config{
		Gmail: mailoauth.ProviderConfig{ClientID: "gmail-client"},
		Microsoft: mailoauth.ProviderConfig{
			ClientID: "microsoft-client",
			Endpoints: mailoauth.ProviderEndpoints{
				DeviceCodeURL: provider.URL + "/devicecode",
			},
		},
	})
	_, userToken := registerHTTPAdmin(t, app)
	startRequest := func(providerID, payload string) (*http.Response, []byte) {
		t.Helper()
		request, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			server.URL+"/api/v1/accounts/oauth/"+providerID+"/start",
			strings.NewReader(payload),
		)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set(NoLoopbackOAuthCallbackHeader, "1")
		request.Header.Set("Content-Type", "application/json")
		setUserSession(request, userToken)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		responseBody, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		return response, responseBody
	}

	response, body := startRequest("gmail", `{}`)
	var gmailStarted service.OAuthStartResult
	if err := json.Unmarshal(body, &gmailStarted); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated ||
		!gmailStarted.ManualAuthorizationCode ||
		gmailStarted.FlowID == "" ||
		gmailStarted.UserCode != "" ||
		gmailStarted.PollIntervalSeconds != 0 ||
		deviceRequests.Load() != 0 {
		t.Fatalf("Gmail manual-code start = %d %s", response.StatusCode, body)
	}
	gmailAuthorizationURL, err := url.Parse(gmailStarted.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	gmailQuery := gmailAuthorizationURL.Query()
	if gmailAuthorizationURL.Hostname() != "accounts.google.com" ||
		gmailQuery.Get("redirect_uri") != mailoauth.GmailManualAuthorizationCodeRedirectURI ||
		gmailQuery.Get("state") != gmailStarted.FlowID ||
		gmailQuery.Get("code_challenge") == "" ||
		gmailQuery.Get("code_challenge_method") != "S256" ||
		gmailQuery.Get("nonce") == "" {
		t.Fatalf("Gmail manual-code authorization URL = %s", gmailStarted.AuthorizationURL)
	}

	response, body = startRequest("microsoft", `{"authorizationMode":"authorization_code"}`)
	var microsoftManual service.OAuthStartResult
	if err := json.Unmarshal(body, &microsoftManual); err != nil {
		t.Fatal(err)
	}
	microsoftAuthorization, err := url.Parse(microsoftManual.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	microsoftQuery := microsoftAuthorization.Query()
	if response.StatusCode != http.StatusCreated ||
		!microsoftManual.ManualAuthorizationCode ||
		microsoftManual.UserCode != "" ||
		microsoftAuthorization.Hostname() != "login.microsoftonline.com" ||
		microsoftQuery.Get("redirect_uri") != mailoauth.ManualAuthorizationCodeRedirectURI ||
		microsoftQuery.Get("code_challenge_method") != "S256" ||
		microsoftQuery.Get("code_challenge") == "" ||
		microsoftQuery.Get("nonce") == "" ||
		deviceRequests.Load() != 0 {
		t.Fatalf("Microsoft manual-code start = %d %s", response.StatusCode, body)
	}

	response, body = startRequest("microsoft", `{}`)
	var started service.OAuthStartResult
	if err := json.Unmarshal(body, &started); err != nil {
		t.Fatal(err)
	}
	microsoftDefaultAuthorization, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated ||
		!started.ManualAuthorizationCode ||
		started.FlowID == "" ||
		started.UserCode != "" ||
		started.PollIntervalSeconds != 0 ||
		microsoftDefaultAuthorization.Hostname() != "login.microsoftonline.com" ||
		microsoftDefaultAuthorization.Query().Get("redirect_uri") != mailoauth.ManualAuthorizationCodeRedirectURI ||
		microsoftDefaultAuthorization.Query().Get("code_challenge_method") != "S256" ||
		deviceRequests.Load() != 0 {
		t.Fatalf("Microsoft authorization-code return start = %d %s", response.StatusCode, body)
	}

	response, body = startRequest("microsoft", `{"authorizationMode":"device_code"}`)
	var deviceStarted service.OAuthStartResult
	if err := json.Unmarshal(body, &deviceStarted); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated ||
		deviceStarted.ManualAuthorizationCode ||
		deviceStarted.FlowID == "" ||
		deviceStarted.UserCode != "ABCD-EFGH" ||
		deviceStarted.PollIntervalSeconds != 5 ||
		deviceStarted.AuthorizationURL != "https://microsoft.com/devicelogin" ||
		deviceRequests.Load() != 1 {
		t.Fatalf("Microsoft device-code start = %d %s", response.StatusCode, body)
	}

	completeRequest, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/accounts/oauth/flows/"+url.PathEscape(gmailStarted.FlowID)+"/authorization-code",
		strings.NewReader(`{}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	completeRequest.Header.Set("Content-Type", "application/json")
	setUserSession(completeRequest, userToken)
	completeResponse, err := http.DefaultClient.Do(completeRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer completeResponse.Body.Close()
	var required struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(completeResponse.Body).Decode(&required); err != nil {
		t.Fatal(err)
	}
	if completeResponse.StatusCode != http.StatusUnprocessableEntity ||
		required.Error.Code != "OAUTH_AUTHORIZATION_CODE_REQUIRED" {
		t.Fatalf("manual authorization code validation = %d %+v", completeResponse.StatusCode, required.Error)
	}
}

func TestMicrosoftSupportsAuthorizationCodeAndExplicitDeviceCodeModes(t *testing.T) {
	var deviceRequests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/devicecode" {
			http.NotFound(w, r)
			return
		}
		deviceRequests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code":      "device-code",
			"user_code":        "ABCD-EFGH",
			"verification_uri": "https://microsoft.com/devicelogin",
			"expires_in":       900,
			"interval":         5,
		})
	}))
	defer provider.Close()
	app, _, server := newHTTPTestServerWithStoreAndOAuth(t, nil, mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID: "microsoft-client",
			Endpoints: mailoauth.ProviderEndpoints{
				DeviceCodeURL: provider.URL + "/devicecode",
			},
		},
	})
	_, userToken := registerHTTPAdmin(t, app)
	start := func(mode string) (*http.Response, []byte) {
		t.Helper()
		request, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			server.URL+"/api/v1/accounts/oauth/microsoft/start",
			strings.NewReader(`{"authorizationMode":"`+mode+`"}`),
		)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		setUserSession(request, userToken)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		return response, body
	}

	response, body := start("authorization_code")
	var authorizationStarted service.OAuthStartResult
	if err := json.Unmarshal(body, &authorizationStarted); err != nil {
		t.Fatal(err)
	}
	authorization, err := url.Parse(authorizationStarted.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated ||
		authorization.Hostname() != "login.microsoftonline.com" ||
		authorization.Query().Get("response_type") != "code" ||
		authorization.Query().Get("code_challenge_method") != "S256" ||
		authorizationStarted.UserCode != "" ||
		deviceRequests.Load() != 0 {
		t.Fatalf("Microsoft authorization-code start = %d %s", response.StatusCode, body)
	}

	response, body = start("device_code")
	var started service.OAuthStartResult
	if err := json.Unmarshal(body, &started); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated ||
		started.UserCode != "ABCD-EFGH" ||
		started.AuthorizationURL != "https://microsoft.com/devicelogin" ||
		started.PollIntervalSeconds != 5 ||
		started.ManualAuthorizationCode ||
		started.FlowID == "" ||
		deviceRequests.Load() != 1 {
		t.Fatalf("Microsoft device-code start = %d %s", response.StatusCode, body)
	}
}

func TestOAuthRejectsForcedDeviceAuthorizationWhenMicrosoftIsNotConfigured(t *testing.T) {
	app, _, server := newHTTPTestServerWithStoreAndOAuth(t, nil, mailoauth.Config{})
	_, userToken := registerHTTPAdmin(t, app)
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/accounts/oauth/microsoft/start",
		strings.NewReader(`{"authorizationMode":"device_code"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var failure struct {
		Error struct {
			Code    string            `json:"code"`
			Details map[string]string `json:"details"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&failure); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusConflict ||
		failure.Error.Code != "OAUTH_NOT_CONFIGURED" ||
		failure.Error.Details["provider"] != mailoauth.Microsoft {
		t.Fatalf("unconfigured forced device-code flow = %d %+v", response.StatusCode, failure.Error)
	}
}

func TestOAuthProviderStatusReportsAuthorizationCodeCallbackAvailability(t *testing.T) {
	fnosCapabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	tests := []struct {
		name          string
		capabilities  *platformcaps.Registry
		callbackURL   string
		noLoopback    bool
		wantGmail     bool
		wantMicrosoft bool
	}{
		{name: "loopback", wantGmail: true, wantMicrosoft: false},
		{
			name:          "fnos without public callback",
			capabilities:  fnosCapabilities,
			noLoopback:    true,
			wantGmail:     false,
			wantMicrosoft: false,
		},
		{
			name:          "fnos with public callback",
			capabilities:  fnosCapabilities,
			callbackURL:   "https://mail.example.test/oauth/callback",
			noLoopback:    true,
			wantGmail:     true,
			wantMicrosoft: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app, _, server := newHTTPTestServerWithStoreAndOAuth(t, test.capabilities, mailoauth.Config{
				Gmail:       mailoauth.ProviderConfig{ClientID: "gmail-client"},
				Microsoft:   mailoauth.ProviderConfig{ClientID: "microsoft-client"},
				CallbackURL: test.callbackURL,
			})
			_, userToken := registerHTTPAdmin(t, app)
			request, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				server.URL+"/api/v1/accounts/oauth/providers",
				nil,
			)
			if err != nil {
				t.Fatal(err)
			}
			if test.noLoopback {
				request.Header.Set(NoLoopbackOAuthCallbackHeader, "1")
			}
			setUserSession(request, userToken)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK {
				t.Fatalf("provider status = %d, want 200", response.StatusCode)
			}
			var payload struct {
				Items []mailoauth.ProviderStatus `json:"items"`
			}
			if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			seen := make(map[string]bool, len(payload.Items))
			for _, item := range payload.Items {
				seen[item.ID] = true
				if !item.Configured {
					t.Fatalf("%s status = %+v, want configured provider", item.ID, item)
				}
				switch item.ID {
				case mailoauth.Gmail:
					if !item.AuthorizationCodeAvailable || len(item.AuthorizationModes) != 1 ||
						item.AuthorizationModes[0] != "authorization_code" {
						t.Fatalf("%s status = %+v, want authorization-code mode", item.ID, item)
					}
				case mailoauth.Microsoft:
					if !item.AuthorizationCodeAvailable || len(item.AuthorizationModes) != 2 ||
						item.AuthorizationModes[0] != "authorization_code" ||
						item.AuthorizationModes[1] != "device_code" {
						t.Fatalf("%s status = %+v, want authorization-code and device-code modes", item.ID, item)
					}
				}
			}
			if !seen[mailoauth.Gmail] || !seen[mailoauth.Microsoft] {
				t.Fatalf("provider statuses = %+v", payload.Items)
			}
		})
	}
}

func TestConfiguredPublicOAuthCallbackIsUsedForBrowserStart(t *testing.T) {
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	const callbackURL = "https://mail.example.test:443/openmailx/oauth/callback"
	app, _, server := newHTTPTestServerWithStoreAndOAuth(t, capabilities, mailoauth.Config{
		CallbackURL: callbackURL,
		Gmail:       mailoauth.ProviderConfig{ClientID: "gmail-client"},
	})
	_, userToken := registerHTTPAdmin(t, app)
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL+"/api/v1/accounts/oauth/gmail/start",
		strings.NewReader(`{}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set(NoLoopbackOAuthCallbackHeader, "1")
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var started service.OAuthStartResult
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	authorizationURL, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated ||
		authorizationURL.Query().Get("redirect_uri") != callbackURL ||
		authorizationURL.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("public-callback OAuth start = %d %+v", response.StatusCode, started)
	}

	callbackRequest, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+"/oauth/callback?state=invalid&code=unused",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	callbackRequest.Host = "mail.example.test"
	callbackResponse, err := http.DefaultClient.Do(callbackRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer callbackResponse.Body.Close()
	if callbackResponse.StatusCode != http.StatusBadRequest {
		t.Fatalf("configured public callback host status = %d, want 400", callbackResponse.StatusCode)
	}
}

func TestMailOAuthCallbackRejectsInvalidStateWithLockedDownPage(t *testing.T) {
	_, server := newHTTPTestServer(t)
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+"/oauth/callback?state=missing&code=unused",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	const closeScript = "<script>window.close()</script>"
	scriptHash := sha256.Sum256([]byte("window.close()"))
	scriptPolicy := "script-src 'sha256-" + base64.StdEncoding.EncodeToString(scriptHash[:]) + "'"
	if response.StatusCode != http.StatusBadRequest ||
		!strings.Contains(response.Header.Get("Content-Type"), "text/html") ||
		!strings.Contains(response.Header.Get("Content-Security-Policy"), "default-src 'none'") ||
		!strings.Contains(response.Header.Get("Content-Security-Policy"), scriptPolicy) ||
		response.Header.Get("Referrer-Policy") != "no-referrer" ||
		response.Header.Get("X-Frame-Options") != "DENY" ||
		!bytes.Contains(body, []byte("authorization")) ||
		!bytes.Contains(body, []byte(closeScript)) {
		t.Fatalf("invalid callback response = %d %v %s", response.StatusCode, response.Header, body)
	}
}

func TestOAuthCallbackURLRequiresExplicitLoopbackPort(t *testing.T) {
	for _, test := range []struct {
		host string
		want string
	}{
		{"127.0.0.1:8787", "http://127.0.0.1:8787/oauth/callback"},
		{"localhost:8787", "http://localhost:8787/oauth/callback"},
		{"[::1]:8787", "http://[::1]:8787/oauth/callback"},
	} {
		valid, err := oauthCallbackURL(test.host)
		if err != nil || valid != test.want {
			t.Fatalf("loopback callback URL for %q = %q, %v; want %q", test.host, valid, err, test.want)
		}
	}
	for _, host := range []string{"localhost", "example.com:8787", "127.0.0.1:not-a-port", "127.0.0.1:70000", "[::1]:70000"} {
		if _, err := oauthCallbackURL(host); err == nil {
			t.Fatalf("invalid callback host %q was accepted", host)
		}
	}
}

func TestConnectionResponseNeverReturnsCredentials(t *testing.T) {
	app, database, server := newHTTPTestServerWithStore(t)
	principal, userToken := registerHTTPAdmin(t, app)
	account, err := app.CreateAccount(t.Context(), principal, model.Account{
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
	app, server := newHTTPTestServer(t)
	principal, userToken := registerHTTPAdmin(t, app)
	account, err := app.CreateAccount(t.Context(), principal, model.Account{
		Provider: "local",
		Name:     "Local",
		Email:    "local@example.com",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	content := []byte("attachment contract")
	item, err := app.Send(t.Context(), principal, service.SendInput{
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

func TestOAuthReturnOriginPreservesLoopbackAppOrigin(t *testing.T) {
	tests := map[string]string{
		"127.0.0.1:5173": "http://127.0.0.1:5173",
		"localhost:8787": "http://localhost:8787",
		"[::1]:8787":     "http://[::1]:8787",
	}
	for host, want := range tests {
		got, err := oauthReturnOrigin(host)
		if err != nil || got != want {
			t.Fatalf("oauthReturnOrigin(%q) = %q, %v; want %q", host, got, err, want)
		}
	}
	for _, host := range []string{"", "localhost", "example.test:8787", "127.0.0.1:99999", "user@localhost:8787"} {
		if got, err := oauthReturnOrigin(host); err == nil {
			t.Fatalf("oauthReturnOrigin(%q) = %q, want error", host, got)
		}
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
			OAuthProvider string `json:"oauthProvider"`
			AuthType      string `json:"authType"`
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
		if preset.ID == "gmail" && preset.OAuthProvider == "gmail" && preset.AuthType == "oauth" {
			foundGmail = true
		}
		if preset.ID == "microsoft" && preset.OAuthProvider == "microsoft" && preset.AuthType == "oauth" {
			foundMicrosoft = true
		}
	}
	if !foundGmail || !foundMicrosoft {
		t.Fatalf("mail presets missing OAuth providers: %+v", presets.Items)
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
		OAuthProvider string `json:"oauthProvider"`
		AuthType      string `json:"authType"`
		Source        string `json:"source"`
		IMAPHost      string `json:"imapHost"`
		SMTPHost      string `json:"smtpHost"`
	}
	if err := json.NewDecoder(response.Body).Decode(&discovered); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK ||
		discovered.ProviderID != "microsoft" ||
		discovered.OAuthProvider != "microsoft" ||
		discovered.AuthType != "oauth" ||
		discovered.Source != "known" ||
		discovered.IMAPHost != "outlook.office365.com" ||
		discovered.SMTPHost != "smtp.office365.com" {
		t.Fatalf("mailbox discovery = %d %+v", response.StatusCode, discovered)
	}
}

func TestAttachmentCollectionAPIContract(t *testing.T) {
	app, server := newHTTPTestServer(t)
	principal, userToken := registerHTTPAdmin(t, app)
	if err := app.SeedDemoFor(t.Context(), principal); err != nil {
		t.Fatal(err)
	}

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
	oauthConfig mailoauth.Config,
	capabilities *platformcaps.Registry,
) (*service.Service, *httptest.Server) {
	t.Helper()
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x73}, 32))
	if err != nil {
		t.Fatalf("open encrypted store: %v", err)
	}
	app := service.NewWithOptions(database, service.Options{
		OAuth:         oauthConfig,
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

type httpOAuthTokenServer struct {
	*httptest.Server
	nonce string
}

func newHTTPOAuthTokenServer(t *testing.T) (*httpOAuthTokenServer, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	const keyID = "http-oauth-test-key"
	jwks, err := httpTestJSONWebKeySet(key, keyID)
	if err != nil {
		return nil, err
	}
	token := &httpOAuthTokenServer{}
	token.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/keys":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(jwks)
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_ = r.ParseForm()
			if r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("code") != "http-oauth-code" {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			idToken, err := httpTestSignedIDToken(key, keyID, "https://accounts.google.com", "http-oauth-test-client", "gmail-oauth-subject", token.nonce, time.Now())
			if err != nil {
				http.Error(w, `{"error":"server_error"}`, http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "http-oauth-access-token",
				"refresh_token": "http-oauth-refresh-token",
				"id_token":      idToken,
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(token.Server.Close)
	return token, nil
}

func httpTestSignedIDToken(
	key *rsa.PrivateKey,
	keyID,
	issuer,
	clientID,
	subject,
	nonce string,
	now time.Time,
) (string, error) {
	headerJSON, err := json.Marshal(map[string]any{"alg": "RS256", "kid": keyID, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	claimsJSON, err := json.Marshal(map[string]any{
		"iss": issuer, "aud": clientID, "sub": subject, "nonce": nonce,
		"email": "hello@example.test", "email_verified": true,
		"preferred_username": "hello@example.test", "name": "HTTP OAuth Mail",
		"exp": now.Add(time.Hour).Unix(),
	})
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func httpTestJSONWebKeySet(key *rsa.PrivateKey, keyID string) ([]byte, error) {
	exponent := big.NewInt(int64(key.PublicKey.E)).Bytes()
	return json.Marshal(map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA", "kid": keyID, "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(exponent),
		}},
	})
}

func startHTTPOAuthGmail(t *testing.T, apiServer *httptest.Server, userToken string) service.OAuthStartResult {
	t.Helper()
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		apiServer.URL+"/api/v1/accounts/oauth/gmail/start",
		strings.NewReader(`{"name":"HTTP OAuth","email":"hello@example.test","accent":"#2563d9"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("Gmail OAuth start = %d %s", response.StatusCode, body)
	}
	var started service.OAuthStartResult
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	return started
}

func TestHTTPMailOAuthCallbackCompletesAndSavesGmailAccount(t *testing.T) {
	transport := &recordingMailTransport{}
	oauthServer, err := newHTTPOAuthTokenServer(t)
	if err != nil {
		t.Fatal(err)
	}
	app, apiServer := newHTTPTestServerWithMailTransport(t, transport, mailoauth.Config{
		Gmail: mailoauth.ProviderConfig{
			ClientID: "http-oauth-test-client",
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: oauthServer.URL + "/authorize",
				TokenURL:         oauthServer.URL + "/token",
				JWKSURL:          oauthServer.URL + "/keys",
			},
		},
	}, nil)
	principal, userToken := registerHTTPAdmin(t, app)

	started := startHTTPOAuthGmail(t, apiServer, userToken)
	authorizationURL, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	if query := authorizationURL.Query(); query.Get("redirect_uri") != apiServer.URL+"/oauth/callback" ||
		query.Get("nonce") == "" || query.Get("code_challenge") == "" {
		t.Fatalf("Gmail authorization URL = %s", started.AuthorizationURL)
	}
	oauthServer.nonce = authorizationURL.Query().Get("nonce")

	callbackURL := apiServer.URL + "/oauth/callback?state=" + url.QueryEscape(started.FlowID) + "&code=http-oauth-code"
	callbackResponse, err := http.DefaultClient.Get(callbackURL)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(callbackResponse.Body)
	_ = callbackResponse.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if callbackResponse.StatusCode != http.StatusOK ||
		!strings.Contains(string(body), "Authorization completed") {
		t.Fatalf("OAuth callback success = %d %s", callbackResponse.StatusCode, body)
	}
	if transport.verifyCalls.Load() != 1 || transport.imapUser != "hello@example.test" {
		t.Fatalf("mail verification = %d calls, user %q", transport.verifyCalls.Load(), transport.imapUser)
	}

	accounts, err := app.ListAccounts(t.Context(), principal)
	if err != nil {
		t.Fatal(err)
	}
	var created *model.Account
	for _, account := range accounts {
		if account.Provider == mailoauth.Gmail && account.Email == "hello@example.test" {
			created = &account
		}
	}
	if created == nil || created.Status != "connected" {
		t.Fatalf("Gmail account after callback = %+v", accounts)
	}

	statusRequest, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		apiServer.URL+"/api/v1/accounts/oauth/flows/"+url.PathEscape(started.FlowID),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(statusRequest, userToken)
	statusResponse, err := http.DefaultClient.Do(statusRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer statusResponse.Body.Close()
	var status service.OAuthFlowStatus
	if err := json.NewDecoder(statusResponse.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if status.Status != "completed" || status.AccountID != created.ID {
		t.Fatalf("OAuth flow status = %+v", status)
	}

	duplicateResponse, err := http.DefaultClient.Get(callbackURL)
	if err != nil {
		t.Fatal(err)
	}
	defer duplicateResponse.Body.Close()
	if duplicateResponse.StatusCode == http.StatusOK {
		t.Fatal("duplicate OAuth callback accepted a completed flow")
	}
}

func TestHTTPMailOAuthCallbackReturnsVerificationFailure(t *testing.T) {
	transport := &recordingMailTransport{verifyErr: errors.New("imap connection failed")}
	oauthServer, err := newHTTPOAuthTokenServer(t)
	if err != nil {
		t.Fatal(err)
	}
	app, apiServer := newHTTPTestServerWithMailTransport(t, transport, mailoauth.Config{
		Gmail: mailoauth.ProviderConfig{
			ClientID: "http-oauth-test-client",
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: oauthServer.URL + "/authorize",
				TokenURL:         oauthServer.URL + "/token",
				JWKSURL:          oauthServer.URL + "/keys",
			},
		},
	}, nil)
	principal, userToken := registerHTTPAdmin(t, app)
	started := startHTTPOAuthGmail(t, apiServer, userToken)
	authorizationURL, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	oauthServer.nonce = authorizationURL.Query().Get("nonce")

	callbackURL := apiServer.URL + "/oauth/callback?state=" + url.QueryEscape(started.FlowID) + "&code=http-oauth-code"
	callbackResponse, err := http.DefaultClient.Get(callbackURL)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(callbackResponse.Body)
	_ = callbackResponse.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if callbackResponse.StatusCode == http.StatusOK {
		t.Fatalf("callback with IMAP verification failure returned success: %s", body)
	}
	if !strings.Contains(string(body), "邮箱授权未完成") {
		t.Fatalf("failure callback page = %s", body)
	}
	accounts, err := app.ListAccounts(t.Context(), principal)
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range accounts {
		if account.Provider == mailoauth.Gmail {
			t.Fatalf("failed OAuth callback created account %+v", account)
		}
	}
}

func TestHTTPMailOAuthCallbackCurrentTabRedirect(t *testing.T) {
	transport := &recordingMailTransport{}
	oauthServer, err := newHTTPOAuthTokenServer(t)
	if err != nil {
		t.Fatal(err)
	}
	app, apiServer := newHTTPTestServerWithMailTransport(t, transport, mailoauth.Config{
		Gmail: mailoauth.ProviderConfig{
			ClientID: "http-oauth-test-client",
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: oauthServer.URL + "/authorize",
				TokenURL:         oauthServer.URL + "/token",
				JWKSURL:          oauthServer.URL + "/keys",
			},
		},
	}, nil)
	principal, userToken := registerHTTPAdmin(t, app)
	started := startHTTPOAuthGmail(t, apiServer, userToken)
	returnOrigin := apiServer.URL

	markRequest, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		apiServer.URL+"/api/v1/accounts/oauth/flows/"+url.PathEscape(started.FlowID)+"/current-tab",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(markRequest, userToken)
	markResponse, err := http.DefaultClient.Do(markRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer markResponse.Body.Close()
	if markResponse.StatusCode != http.StatusNoContent {
		t.Fatalf("current-tab mark = %d", markResponse.StatusCode)
	}

	authorizationURL, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	oauthServer.nonce = authorizationURL.Query().Get("nonce")
	callbackURL := apiServer.URL + "/oauth/callback?state=" + url.QueryEscape(started.FlowID) + "&code=http-oauth-code"
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	callbackResponse, err := client.Get(callbackURL)
	if err != nil {
		t.Fatal(err)
	}
	defer callbackResponse.Body.Close()
	if callbackResponse.StatusCode != http.StatusSeeOther ||
		callbackResponse.Header.Get("Location") != returnOrigin+"/?oauth=completed" {
		t.Fatalf("current-tab callback = %d %q", callbackResponse.StatusCode, callbackResponse.Header.Get("Location"))
	}
	accounts, err := app.ListAccounts(t.Context(), principal)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, account := range accounts {
		if account.Provider == mailoauth.Gmail {
			found = true
		}
	}
	if !found {
		t.Fatal("current-tab callback did not save the Gmail account")
	}
}
