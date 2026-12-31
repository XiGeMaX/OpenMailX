package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
)

func newOAuthHTTPTestServer(
	t *testing.T,
	config mailoauth.Config,
) (*service.Service, *httptest.Server, string) {
	t.Helper()
	database, err := store.Open(
		t.Context(),
		filepath.Join(t.TempDir(), "openmailx.db"),
		bytes.Repeat([]byte{0x6f}, 32),
	)
	if err != nil {
		t.Fatalf("open encrypted store: %v", err)
	}
	app := service.NewWithOAuth(database, config)
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(New(app, testSessionToken, logger).Handler())
	t.Cleanup(server.Close)
	_, userToken := registerHTTPAdmin(t, app)
	return app, server, userToken
}

func oauthHTTPRequest(
	t *testing.T,
	server *httptest.Server,
	userToken, method, path, body string,
	headers map[string]string,
) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(
		t.Context(),
		method,
		server.URL+path,
		strings.NewReader(body),
	)
	if err != nil {
		t.Fatal(err)
	}
	setUserSession(request, userToken)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

func decodeOAuthHTTPResponse[T any](t *testing.T, response *http.Response) T {
	t.Helper()
	var result T
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return result
}

func TestMailOAuthProvidersExposeOnlyConfiguredMicrosoft(t *testing.T) {
	_, server, userToken := newOAuthHTTPTestServer(t, mailoauth.Config{})
	response := oauthHTTPRequest(
		t, server, userToken, http.MethodGet, "/api/v1/accounts/oauth/providers", "", nil,
	)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("providers status = %d", response.StatusCode)
	}
	payload := decodeOAuthHTTPResponse[struct {
		Items []mailoauth.ProviderStatus `json:"items"`
	}](t, response)
	if len(payload.Items) != 1 ||
		payload.Items[0].ID != mailoauth.Microsoft ||
		payload.Items[0].Configured {
		t.Fatalf("providers = %+v", payload.Items)
	}

	response = oauthHTTPRequest(
		t, server, userToken, http.MethodPost,
		"/api/v1/accounts/oauth/microsoft/start", `{}`, nil,
	)
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("unconfigured start status = %d, want 409", response.StatusCode)
	}
	errorPayload := decodeOAuthHTTPResponse[struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}](t, response)
	if errorPayload.Error.Code != "OAUTH_NOT_CONFIGURED" {
		t.Fatalf("unconfigured start error = %+v", errorPayload.Error)
	}
}

func TestMailOAuthStartRejectsDeviceCodeWithoutProviderRequest(t *testing.T) {
	var tokenRequests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenRequests.Add(1)
		http.Error(w, "unexpected provider request", http.StatusInternalServerError)
	}))
	t.Cleanup(provider.Close)
	config := mailoauth.Config{Microsoft: mailoauth.ProviderConfig{
		ClientID: "microsoft-test-client",
		Tenant:   "common",
		Endpoints: mailoauth.ProviderEndpoints{
			AuthorizationURL: provider.URL + "/authorize",
			TokenURL:         provider.URL + "/token",
			JWKSURL:          provider.URL + "/keys",
		},
	}}
	_, server, userToken := newOAuthHTTPTestServer(t, config)
	response := oauthHTTPRequest(
		t, server, userToken, http.MethodPost,
		"/api/v1/accounts/oauth/microsoft/start",
		`{"authorizationMode":"device_code","name":"Work","email":"person@contoso.com"}`,
		nil,
	)
	if response.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("device_code start status = %d, want 422", response.StatusCode)
	}
	errorPayload := decodeOAuthHTTPResponse[struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}](t, response)
	if errorPayload.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("device_code start error = %+v", errorPayload.Error)
	}
	if tokenRequests.Load() != 0 {
		t.Fatalf("provider requests = %d, want 0", tokenRequests.Load())
	}
}

func TestMailOAuthStartUsesLoopbackOrManualAuthorizationCodeRedirect(t *testing.T) {
	config := mailoauth.Config{Microsoft: mailoauth.ProviderConfig{
		ClientID: "microsoft-test-client",
		Tenant:   "common",
	}}
	_, server, userToken := newOAuthHTTPTestServer(t, config)

	response := oauthHTTPRequest(
		t, server, userToken, http.MethodPost,
		"/api/v1/accounts/oauth/microsoft/start",
		`{"name":"Work","email":"person@contoso.com"}`,
		map[string]string{NoLoopbackOAuthCallbackHeader: "1"},
	)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("manual start status = %d", response.StatusCode)
	}
	manual := decodeOAuthHTTPResponse[service.OAuthStartResult](t, response)
	if manual.FlowID == "" || !manual.ManualAuthorizationCode {
		t.Fatalf("manual start = %+v", manual)
	}
	authorizationURL, err := url.Parse(manual.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	query := authorizationURL.Query()
	if query.Get("code_challenge_method") != "S256" ||
		query.Get("redirect_uri") != mailoauth.ManualAuthorizationCodeRedirectURI ||
		query.Get("state") == "" ||
		query.Get("nonce") == "" {
		t.Fatalf("manual authorization URL = %s", manual.AuthorizationURL)
	}

	response = oauthHTTPRequest(
		t, server, userToken, http.MethodPost,
		"/api/v1/accounts/oauth/microsoft/start",
		`{"name":"Work","email":"person@contoso.com"}`,
		nil,
	)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("loopback start status = %d", response.StatusCode)
	}
	loopback := decodeOAuthHTTPResponse[service.OAuthStartResult](t, response)
	if loopback.ManualAuthorizationCode {
		t.Fatalf("loopback start unexpectedly used manual mode: %+v", loopback)
	}
	authorizationURL, err = url.Parse(loopback.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	redirectURI, err := url.Parse(authorizationURL.Query().Get("redirect_uri"))
	if err != nil {
		t.Fatal(err)
	}
	if redirectURI.Scheme != "http" ||
		redirectURI.Hostname() != "localhost" ||
		redirectURI.Path != "/oauth/callback" {
		t.Fatalf("loopback redirect_uri = %s", redirectURI)
	}
}

func TestOAuthCallbackURLUsesLocalhostForEveryLoopbackHost(t *testing.T) {
	for _, hostHeader := range []string{
		"127.0.0.1:60104",
		"localhost:60104",
		"[::1]:60104",
		"LOCALHOST.:8787",
	} {
		got, err := oauthCallbackURL(hostHeader)
		if err != nil {
			t.Fatalf("oauthCallbackURL(%q) error: %v", hostHeader, err)
		}
		if got != "http://localhost:60104/oauth/callback" && got != "http://localhost:8787/oauth/callback" {
			t.Fatalf("oauthCallbackURL(%q) = %q", hostHeader, got)
		}
	}
	for _, hostHeader := range []string{"example.com:60104", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:99999"} {
		if got, err := oauthCallbackURL(hostHeader); err == nil {
			t.Fatalf("oauthCallbackURL(%q) = %q, want error", hostHeader, got)
		}
	}
}

func TestConfiguredOAuthCallbackHostBypassesLoopbackGuard(t *testing.T) {
	config := mailoauth.Config{
		CallbackURL: "https://mail.example.test/oauth/callback",
		Microsoft: mailoauth.ProviderConfig{
			ClientID: "microsoft-test-client",
			Tenant:   "common",
		},
	}
	_, server, _ := newOAuthHTTPTestServer(t, config)
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+"/oauth/callback?state=unknown",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "mail.example.test"
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusForbidden {
		t.Fatal("configured OAuth callback host was rejected by the local host guard")
	}
	if got := response.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("callback Cache-Control = %q, want no-store", got)
	}
}

func TestMailOAuthEndpointsRejectAPITokens(t *testing.T) {
	app, server, _ := newOAuthHTTPTestServer(t, mailoauth.Config{})
	secret, err := app.CreateApiToken(t.Context(), app.UserPrincipal(), service.CreateApiTokenInput{
		Name: "automation", Scopes: []string{"mail.read"},
	})
	if err != nil {
		t.Fatalf("create API token: %v", err)
	}
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+"/api/v1/accounts/oauth/providers",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-OpenMailX-Session", testSessionToken)
	request.Header.Set("Authorization", "Bearer "+secret.Value)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("API token OAuth status = %d, want 403", response.StatusCode)
	}
}

func TestMailOAuthStartAuthorizationCodeModeSkipsLoopbackCallback(t *testing.T) {
	config := mailoauth.Config{Microsoft: mailoauth.ProviderConfig{
		ClientID: "microsoft-test-client",
		Tenant:   "common",
	}}
	_, server, userToken := newOAuthHTTPTestServer(t, config)

	response := oauthHTTPRequest(
		t, server, userToken, http.MethodPost,
		"/api/v1/accounts/oauth/microsoft/start",
		`{"authorizationMode":"authorization_code","name":"Work","email":"person@contoso.com"}`,
		nil,
	)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("authorization_code start status = %d", response.StatusCode)
	}
	result := decodeOAuthHTTPResponse[service.OAuthStartResult](t, response)
	if result.FlowID == "" || !result.ManualAuthorizationCode {
		t.Fatalf("authorization_code start = %+v", result)
	}
	authorizationURL, err := url.Parse(result.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	query := authorizationURL.Query()
	if query.Get("redirect_uri") != mailoauth.ManualAuthorizationCodeRedirectURI ||
		query.Get("code_challenge_method") != "S256" {
		t.Fatalf("authorization_code URL = %s", result.AuthorizationURL)
	}
}
