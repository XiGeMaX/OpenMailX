package service

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/store"
)

const (
	oauthTestClientID     = "microsoft-test-client"
	oauthTestClientSecret = "microsoft-test-secret"
	oauthTestTenant       = "11111111-1111-1111-1111-111111111111"
	oauthTestRefreshToken = "offline-refresh-token"
)

type oauthTestTransport struct {
	*mailclient.Backend
	mu              sync.Mutex
	verifyCalls     int
	lastConfig      mailclient.Config
	lastCredentials mailclient.Credentials
}

func (t *oauthTestTransport) Verify(
	_ context.Context,
	config mailclient.Config,
	credentials mailclient.Credentials,
) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.verifyCalls++
	t.lastConfig = config
	t.lastCredentials = credentials
	return nil
}

func (t *oauthTestTransport) snapshot() (int, mailclient.Config, mailclient.Credentials) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.verifyCalls, t.lastConfig, t.lastCredentials
}

type oauthProviderFixture struct {
	t             *testing.T
	now           *time.Time
	key           *rsa.PrivateKey
	keyID         string
	server        *httptest.Server
	mu            sync.Mutex
	nonce         string
	subject       string
	email         string
	accessToken   string
	expiresIn     int64
	tokenError    string
	tokenStatus   int
	rotateRefresh bool
	requests      []url.Values
	jwksRequests  int
	refreshCalls  int
	deviceStarts  int
	devicePending int
	deviceDenied  bool
}

func newOAuthProviderFixture(t *testing.T, now *time.Time) *oauthProviderFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	requireNoError(t, err)
	fixture := &oauthProviderFixture{
		t: t, now: now, key: key, keyID: "oauth-test-key",
		subject: "subject-a", email: "person@contoso.com",
		accessToken: "initial-access-token", expiresIn: 3600,
	}
	jwks := oauthTestJWKS(t, key, fixture.keyID)
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/keys":
			fixture.mu.Lock()
			fixture.jwksRequests++
			fixture.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(jwks)
		case "/token":
			fixture.handleToken(w, r)
		case "/devicecode":
			fixture.handleDeviceCode(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (f *oauthProviderFixture) handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.requests = append(f.requests, cloneOAuthValues(r.PostForm))
	tokenError := f.tokenError
	tokenStatus := f.tokenStatus
	nonce := f.nonce
	subject := f.subject
	email := f.email
	accessToken := f.accessToken
	expiresIn := f.expiresIn
	rotateRefresh := f.rotateRefresh
	grantType := r.PostForm.Get("grant_type")
	if grantType == "refresh_token" {
		f.refreshCalls++
	}
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if tokenError != "" {
		status := tokenStatus
		if status == 0 {
			status = http.StatusBadRequest
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":             tokenError,
			"error_description": "test provider error",
		})
		return
	}
	switch grantType {
	case "authorization_code":
		if r.PostForm.Get("code") != "authorization-code" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
			return
		}
		idToken := oauthTestIDToken(f.t, f.key, f.keyID, map[string]any{
			"iss":                "https://login.microsoftonline.com/" + oauthTestTenant + "/v2.0",
			"sub":                subject,
			"aud":                oauthTestClientID,
			"tid":                oauthTestTenant,
			"exp":                f.now.Add(time.Hour).Unix(),
			"nbf":                f.now.Add(-time.Minute).Unix(),
			"nonce":              nonce,
			"email":              email,
			"preferred_username": email,
			"name":               "Microsoft User",
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  accessToken,
			"refresh_token": oauthTestRefreshToken,
			"id_token":      idToken,
			"token_type":    "Bearer",
			"expires_in":    expiresIn,
		})
	case "refresh_token":
		payload := map[string]any{
			"access_token": "refreshed-access-token",
			"token_type":   "Bearer",
			"expires_in":   7200,
		}
		if rotateRefresh {
			payload["refresh_token"] = "rotated-refresh-token"
		}
		_ = json.NewEncoder(w).Encode(payload)
	case "urn:ietf:params:oauth:grant-type:device_code":
		f.handleDeviceCodeToken(w, r)
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "unsupported_grant_type"})
	}
}

func (f *oauthProviderFixture) handleDeviceCode(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	f.deviceStarts++
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"device_code":      "device-code-secret",
		"user_code":        "ABCD-EFGH",
		"verification_uri": "https://microsoft.com/devicelogin",
		"expires_in":       900,
		"interval":         5,
		"message":          "Enter ABCD-EFGH at https://microsoft.com/devicelogin",
	})
}

func (f *oauthProviderFixture) handleDeviceCodeToken(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	if r.PostForm.Get("device_code") != "device-code-secret" {
		f.mu.Unlock()
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
		return
	}
	pending := f.devicePending
	if pending > 0 {
		f.devicePending--
	}
	denied := f.deviceDenied
	subject, email := f.subject, f.email
	accessToken, expiresIn := f.accessToken, f.expiresIn
	now := *f.now
	f.mu.Unlock()
	switch {
	case denied:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "access_denied"})
	case pending > 0:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "authorization_pending"})
	default:
		// Device code ID tokens carry no nonce: Microsoft never receives one
		// for this flow.
		idToken := oauthTestIDToken(f.t, f.key, f.keyID, map[string]any{
			"iss":                "https://login.microsoftonline.com/" + oauthTestTenant + "/v2.0",
			"sub":                subject,
			"aud":                oauthTestClientID,
			"tid":                oauthTestTenant,
			"exp":                now.Add(time.Hour).Unix(),
			"nbf":                now.Add(-time.Minute).Unix(),
			"email":              email,
			"preferred_username": email,
			"name":               "Microsoft User",
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  accessToken,
			"refresh_token": oauthTestRefreshToken,
			"id_token":      idToken,
			"token_type":    "Bearer",
			"expires_in":    expiresIn,
		})
	}
}

func (f *oauthProviderFixture) config() mailoauth.Config {
	return mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID:     oauthTestClientID,
			ClientSecret: oauthTestClientSecret,
			Tenant:       oauthTestTenant,
			Endpoints: mailoauth.ProviderEndpoints{
				TokenURL:      f.server.URL + "/token",
				DeviceCodeURL: f.server.URL + "/devicecode",
				JWKSURL:       f.server.URL + "/keys",
			},
		},
		HTTPClient: f.server.Client(),
		Clock:      func() time.Time { return *f.now },
	}
}

func (f *oauthProviderFixture) setTokenError(code string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokenError = code
	f.tokenStatus = status
}

func (f *oauthProviderFixture) setIdentity(subject, email, nonce string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subject = subject
	f.email = email
	f.nonce = nonce
}

func (f *oauthProviderFixture) setExpiresIn(seconds int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.expiresIn = seconds
}

func (f *oauthProviderFixture) setRotateRefresh(rotate bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rotateRefresh = rotate
}

func (f *oauthProviderFixture) setDeviceCodePending(pending int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.devicePending = pending
}

func (f *oauthProviderFixture) setDeviceCodeDenied(denied bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deviceDenied = denied
}

func (f *oauthProviderFixture) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func newOAuthTestService(
	t *testing.T,
	fixture *oauthProviderFixture,
	transport *oauthTestTransport,
) *Service {
	t.Helper()
	key := bytes.Repeat([]byte{0x6b}, 32)
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), key)
	requireNoError(t, err)
	if transport == nil {
		transport = &oauthTestTransport{Backend: mailclient.NewBackend()}
	}
	app := NewWithOptions(database, Options{
		OAuth:         fixture.config(),
		MailTransport: transport,
	})
	app.clock = func() time.Time { return *fixture.now }
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close test service: %v", err)
		}
	})
	return app
}

func flowNonce(t *testing.T, app *Service, flowID string) (string, string) {
	t.Helper()
	app.oauthMu.Lock()
	defer app.oauthMu.Unlock()
	flow := app.oauthFlows[flowID]
	if flow == nil {
		t.Fatalf("OAuth flow %q not found", flowID)
	}
	return flow.Nonce, flow.Verifier
}

func startManualFlow(
	t *testing.T,
	app *Service,
	principal model.Principal,
	accountID string,
	input OAuthAccountInput,
) OAuthStartResult {
	t.Helper()
	result, err := app.StartMailOAuthManual(
		t.Context(),
		principal,
		mailoauth.Microsoft,
		accountID,
		input,
		mailoauth.ManualAuthorizationCodeRedirectURI,
	)
	requireNoError(t, err)
	if !result.ManualAuthorizationCode || result.FlowID == "" || result.AuthorizationURL == "" {
		t.Fatalf("unexpected manual OAuth start: %+v", result)
	}
	return result
}

func completeManualFlow(
	t *testing.T,
	app *Service,
	principal model.Principal,
	fixture *oauthProviderFixture,
	start OAuthStartResult,
	code string,
) (OAuthFlowStatus, error) {
	t.Helper()
	nonce, _ := flowNonce(t, app, start.FlowID)
	fixture.setIdentity(fixture.subjectValue(), fixture.emailValue(), nonce)
	callback := mailoauth.ManualAuthorizationCodeRedirectURI + "?code=" +
		url.QueryEscape(code) + "&state=" + url.QueryEscape(start.FlowID)
	return app.CompleteMailOAuthAuthorizationCode(
		t.Context(),
		principal,
		start.FlowID,
		CompleteOAuthAuthorizationCodeInput{Code: callback},
	)
}

func (f *oauthProviderFixture) subjectValue() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.subject
}

func (f *oauthProviderFixture) emailValue() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.email
}

func TestMicrosoftOAuthManualFlowVerifiesAndPersistsEncryptedAccount(t *testing.T) {
	now := testEpoch
	fixture := newOAuthProviderFixture(t, &now)
	transport := &oauthTestTransport{Backend: mailclient.NewBackend()}
	app := newOAuthTestService(t, fixture, transport)
	principal := app.UserPrincipal()

	start := startManualFlow(t, app, principal, "", OAuthAccountInput{
		Name: "Work Mail", Email: "hint@contoso.com", Accent: "#2563d9",
		SyncIntervalMinutes: 5, SyncMessageLimit: 50,
	})
	authorizationURL, err := url.Parse(start.AuthorizationURL)
	requireNoError(t, err)
	if !oauthTestScopes(authorizationURL.Query().Get("scope")) {
		t.Fatalf("authorization URL scopes = %q", authorizationURL.Query().Get("scope"))
	}
	nonce, verifier := flowNonce(t, app, start.FlowID)
	fixture.setIdentity("subject-a", "person@contoso.com", nonce)
	status, err := app.CompleteMailOAuthAuthorizationCode(
		t.Context(),
		principal,
		start.FlowID,
		CompleteOAuthAuthorizationCodeInput{Code: "authorization-code"},
	)
	requireNoError(t, err)
	if status.Status != "completed" || status.AccountID == "" {
		t.Fatalf("completed status = %+v", status)
	}
	verifyCalls, config, credentials := transport.snapshot()
	if verifyCalls != 1 ||
		config.IMAP.Host != "outlook.office365.com" ||
		config.SMTP.Host != "smtp.office365.com" ||
		credentials.OAuth == nil ||
		credentials.OAuth.AccessToken != "initial-access-token" ||
		credentials.OAuth.RefreshToken != oauthTestRefreshToken ||
		credentials.OAuth.Subject != "subject-a" {
		t.Fatalf("unexpected verification: calls=%d config=%+v credentials=%+v", verifyCalls, config, credentials)
	}
	accounts, err := app.ListAccounts(t.Context(), principal)
	requireNoError(t, err)
	if len(accounts) != 1 || accounts[0].Provider != "microsoft" ||
		accounts[0].Email != "person@contoso.com" || accounts[0].Name != "Work Mail" {
		t.Fatalf("accounts = %+v", accounts)
	}
	connection, err := app.GetIMAPConnection(t.Context(), principal, status.AccountID)
	requireNoError(t, err)
	if connection.AuthType != "oauth2" || connection.OAuthProvider != "microsoft" ||
		connection.OAuthExpiresAt == nil ||
		connection.SyncIntervalMinutes != 5 || connection.SyncMessageLimit != 50 {
		t.Fatalf("connection = %+v", connection)
	}
	stored, err := app.openStoredCredentials(t.Context(), status.AccountID)
	requireNoError(t, err)
	if stored.OAuth == nil || stored.OAuth.RefreshToken != oauthTestRefreshToken {
		t.Fatalf("stored credentials = %+v", stored)
	}
	var sealed []byte
	if err := app.store.DB().QueryRowContext(
		t.Context(),
		"SELECT credential_cipher FROM account_connections WHERE account_id = ?",
		status.AccountID,
	).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if len(sealed) == 0 || bytes.Contains(sealed, []byte(oauthTestRefreshToken)) {
		t.Fatal("OAuth credentials were not stored encrypted")
	}
	fixture.mu.Lock()
	requests := append([]url.Values(nil), fixture.requests...)
	fixture.mu.Unlock()
	if len(requests) != 1 ||
		requests[0].Get("code_verifier") != verifier ||
		requests[0].Get("redirect_uri") != mailoauth.ManualAuthorizationCodeRedirectURI ||
		requests[0].Get("client_secret") != oauthTestClientSecret {
		t.Fatalf("unexpected token request: %+v", requests)
	}
}

func TestMicrosoftOAuthDeviceCodeFlowPollsAndPersistsEncryptedAccount(t *testing.T) {
	now := testEpoch
	fixture := newOAuthProviderFixture(t, &now)
	transport := &oauthTestTransport{Backend: mailclient.NewBackend()}
	app := newOAuthTestService(t, fixture, transport)
	principal := app.UserPrincipal()

	start, err := app.StartMailOAuthDeviceCode(t.Context(), principal, mailoauth.Microsoft, "", OAuthAccountInput{
		Name: "Work Mail", Email: "hint@contoso.com", Accent: "#2563d9",
		SyncIntervalMinutes: 5, SyncMessageLimit: 50, AuthorizationMode: "device_code",
	})
	requireNoError(t, err)
	if start.FlowID == "" || start.ManualAuthorizationCode || start.DeviceCode == nil ||
		start.DeviceCode.UserCode != "ABCD-EFGH" ||
		start.DeviceCode.IntervalSeconds != 5 ||
		start.AuthorizationURL != "https://microsoft.com/devicelogin" ||
		!start.ExpiresAt.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("unexpected device code start: %+v", start)
	}

	// A device code flow cannot be completed with a pasted authorization code.
	if _, err := app.CompleteMailOAuthAuthorizationCode(
		t.Context(), principal, start.FlowID, CompleteOAuthAuthorizationCodeInput{Code: "authorization-code"},
	); err == nil {
		t.Fatal("a device code flow accepted a manual authorization code")
	} else {
		requireErrorCode(t, err, "OAUTH_STATE_INVALID")
	}

	status, err := app.GetMailOAuthStatus(t.Context(), principal, start.FlowID)
	requireNoError(t, err)
	if status.Status != "pending" || fixture.requestCount() != 0 {
		t.Fatalf("status before the first poll = %+v (requests %d)", status, fixture.requestCount())
	}

	fixture.setDeviceCodePending(1)
	now = now.Add(5 * time.Second)
	status, err = app.GetMailOAuthStatus(t.Context(), principal, start.FlowID)
	requireNoError(t, err)
	if status.Status != "pending" || fixture.requestCount() != 1 {
		t.Fatalf("status after authorization_pending = %+v (requests %d)", status, fixture.requestCount())
	}
	// Polling is throttled: an immediate second status read does not reach the
	// token endpoint again.
	status, err = app.GetMailOAuthStatus(t.Context(), principal, start.FlowID)
	requireNoError(t, err)
	if status.Status != "pending" || fixture.requestCount() != 1 {
		t.Fatalf("throttled poll status = %+v (requests %d)", status, fixture.requestCount())
	}

	now = now.Add(5 * time.Second)
	completed, err := app.GetMailOAuthStatus(t.Context(), principal, start.FlowID)
	requireNoError(t, err)
	if completed.Status != "completed" || completed.AccountID == "" {
		t.Fatalf("completed device code status = %+v", completed)
	}
	verifyCalls, config, credentials := transport.snapshot()
	if verifyCalls != 1 ||
		config.IMAP.Host != "outlook.office365.com" ||
		config.SMTP.Host != "smtp.office365.com" ||
		credentials.OAuth == nil ||
		credentials.OAuth.AccessToken != "initial-access-token" ||
		credentials.OAuth.RefreshToken != oauthTestRefreshToken ||
		credentials.OAuth.Subject != "subject-a" {
		t.Fatalf("unexpected verification: calls=%d config=%+v credentials=%+v", verifyCalls, config, credentials)
	}
	accounts, err := app.ListAccounts(t.Context(), principal)
	requireNoError(t, err)
	if len(accounts) != 1 || accounts[0].Provider != "microsoft" ||
		accounts[0].Email != "person@contoso.com" || accounts[0].Name != "Work Mail" {
		t.Fatalf("accounts = %+v", accounts)
	}
	connection, err := app.GetIMAPConnection(t.Context(), principal, completed.AccountID)
	requireNoError(t, err)
	if connection.AuthType != "oauth2" || connection.OAuthProvider != "microsoft" ||
		connection.SyncIntervalMinutes != 5 || connection.SyncMessageLimit != 50 {
		t.Fatalf("connection = %+v", connection)
	}
	fixture.mu.Lock()
	requests := append([]url.Values(nil), fixture.requests...)
	deviceStarts := fixture.deviceStarts
	fixture.mu.Unlock()
	if deviceStarts != 1 {
		t.Fatalf("device code starts = %d, want 1", deviceStarts)
	}
	if len(requests) != 2 ||
		requests[0].Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" ||
		requests[0].Get("device_code") != "device-code-secret" ||
		requests[0].Get("client_id") != oauthTestClientID ||
		requests[0].Get("client_secret") != oauthTestClientSecret {
		t.Fatalf("unexpected device code token requests: %+v", requests)
	}
}

func TestMicrosoftOAuthDeviceCodeFlowReportsDeniedAndExpiredRequests(t *testing.T) {
	now := testEpoch
	fixture := newOAuthProviderFixture(t, &now)
	app := newOAuthTestService(t, fixture, nil)
	principal := app.UserPrincipal()

	denied, err := app.StartMailOAuthDeviceCode(t.Context(), principal, mailoauth.Microsoft, "", OAuthAccountInput{})
	requireNoError(t, err)
	fixture.setDeviceCodeDenied(true)
	now = now.Add(5 * time.Second)
	status, err := app.GetMailOAuthStatus(t.Context(), principal, denied.FlowID)
	requireNoError(t, err)
	if status.Status != "failed" || status.ErrorCode != "OAUTH_DENIED" {
		t.Fatalf("denied device code status = %+v", status)
	}

	expired, err := app.StartMailOAuthDeviceCode(t.Context(), principal, mailoauth.Microsoft, "", OAuthAccountInput{})
	requireNoError(t, err)
	now = now.Add(15*time.Minute + time.Second)
	status, err = app.GetMailOAuthStatus(t.Context(), principal, expired.FlowID)
	requireNoError(t, err)
	if status.Status != "failed" || status.ErrorCode != "OAUTH_STATE_INVALID" {
		t.Fatalf("expired device code status = %+v", status)
	}
}

func TestMicrosoftOAuthFlowLifecycleAndStateProtection(t *testing.T) {
	now := testEpoch
	fixture := newOAuthProviderFixture(t, &now)
	app := newOAuthTestService(t, fixture, nil)
	principal := app.UserPrincipal()

	first := startManualFlow(t, app, principal, "", OAuthAccountInput{})
	other := model.Principal{Kind: "user", ID: "other", OwnerID: "other", Role: model.RoleAdmin}
	if _, err := app.GetMailOAuthStatus(t.Context(), other, first.FlowID); err == nil {
		t.Fatal("another user could read the OAuth flow")
	} else {
		requireErrorCode(t, err, "NOT_FOUND")
	}
	second := startManualFlow(t, app, principal, "", OAuthAccountInput{})
	firstStatus, err := app.GetMailOAuthStatus(t.Context(), principal, first.FlowID)
	requireNoError(t, err)
	if firstStatus.Status != "cancelled" {
		t.Fatalf("replaced flow status = %+v", firstStatus)
	}

	app.oauthMu.Lock()
	app.oauthFlows[second.FlowID].Completing = true
	app.oauthMu.Unlock()
	if _, err := app.StartMailOAuthManual(
		t.Context(), principal, mailoauth.Microsoft, "", OAuthAccountInput{},
		mailoauth.ManualAuthorizationCodeRedirectURI,
	); err == nil {
		t.Fatal("a completing flow was overwritten")
	} else {
		requireErrorCode(t, err, "OAUTH_FLOW_IN_PROGRESS")
	}
	app.oauthMu.Lock()
	app.oauthFlows[second.FlowID].Completing = false
	app.oauthMu.Unlock()

	badCallback := mailoauth.ManualAuthorizationCodeRedirectURI +
		"?code=authorization-code&state=wrong-state"
	if _, err := app.CompleteMailOAuthAuthorizationCode(
		t.Context(), principal, second.FlowID, CompleteOAuthAuthorizationCodeInput{Code: badCallback},
	); err == nil {
		t.Fatal("callback state mismatch was accepted")
	} else {
		requireErrorCode(t, err, "OAUTH_STATE_MISMATCH")
	}
	pending, err := app.GetMailOAuthStatus(t.Context(), principal, second.FlowID)
	requireNoError(t, err)
	if pending.Status != "pending" {
		t.Fatalf("flow status after state mismatch = %+v", pending)
	}

	if _, err := app.StartMailOAuth(
		t.Context(), principal, mailoauth.Microsoft, "", OAuthAccountInput{AuthorizationMode: "implicit"},
		mailoauth.ManualAuthorizationCodeRedirectURI,
	); err == nil {
		t.Fatal("an unknown authorization mode was accepted")
	} else {
		requireErrorCode(t, err, "VALIDATION_ERROR")
	}
	if fixture.requestCount() != 0 {
		t.Fatal("rejecting an unknown authorization mode contacted the provider")
	}
	requireNoError(t, app.CancelMailOAuth(t.Context(), principal, second.FlowID))
	requireNoError(t, app.CancelMailOAuth(t.Context(), principal, second.FlowID))

	third := startManualFlow(t, app, principal, "", OAuthAccountInput{})
	now = now.Add(oauthFlowLifetime + time.Second)
	expired, err := app.GetMailOAuthStatus(t.Context(), principal, third.FlowID)
	requireNoError(t, err)
	if expired.Status != "failed" || expired.ErrorCode != "OAUTH_STATE_INVALID" {
		t.Fatalf("expired flow = %+v", expired)
	}
}

func TestMicrosoftOAuthReauthorizationRequiresSameSubject(t *testing.T) {
	now := testEpoch
	fixture := newOAuthProviderFixture(t, &now)
	transport := &oauthTestTransport{Backend: mailclient.NewBackend()}
	app := newOAuthTestService(t, fixture, transport)
	principal := app.UserPrincipal()

	first := startManualFlow(t, app, principal, "", OAuthAccountInput{Name: "Mail"})
	nonce, _ := flowNonce(t, app, first.FlowID)
	fixture.setIdentity("subject-a", "person@contoso.com", nonce)
	status, err := app.CompleteMailOAuthAuthorizationCode(
		t.Context(), principal, first.FlowID, CompleteOAuthAuthorizationCodeInput{Code: "authorization-code"},
	)
	requireNoError(t, err)
	accountID := status.AccountID

	reauth := startManualFlow(t, app, principal, accountID, OAuthAccountInput{})
	nonce, _ = flowNonce(t, app, reauth.FlowID)
	fixture.setIdentity("subject-b", "other@contoso.com", nonce)
	_, err = app.CompleteMailOAuthAuthorizationCode(
		t.Context(), principal, reauth.FlowID, CompleteOAuthAuthorizationCodeInput{Code: "authorization-code"},
	)
	if err == nil {
		t.Fatal("reauthorization with another subject was accepted")
	}
	requireErrorCode(t, err, "OAUTH_ACCOUNT_MISMATCH")
	account, err := app.accountByID(t.Context(), accountID)
	requireNoError(t, err)
	if account.Email != "person@contoso.com" {
		t.Fatalf("account changed after rejected reauthorization: %+v", account)
	}
	reauthStatus, err := app.GetMailOAuthStatus(t.Context(), principal, reauth.FlowID)
	requireNoError(t, err)
	if reauthStatus.Status != "failed" || reauthStatus.ErrorCode != "OAUTH_ACCOUNT_MISMATCH" {
		t.Fatalf("reauthorization status = %+v", reauthStatus)
	}

	reauth = startManualFlow(t, app, principal, accountID, OAuthAccountInput{})
	nonce, _ = flowNonce(t, app, reauth.FlowID)
	fixture.setIdentity("subject-a", "person@contoso.com", nonce)
	completed, err := app.CompleteMailOAuthAuthorizationCode(
		t.Context(), principal, reauth.FlowID, CompleteOAuthAuthorizationCodeInput{Code: "authorization-code"},
	)
	requireNoError(t, err)
	if completed.Status != "completed" || completed.AccountID != accountID {
		t.Fatalf("reauthorization status = %+v", completed)
	}
}

func TestMicrosoftOAuthRefreshesNearExpiryAndMarksReauthenticationRequired(t *testing.T) {
	now := testEpoch
	fixture := newOAuthProviderFixture(t, &now)
	transport := &oauthTestTransport{Backend: mailclient.NewBackend()}
	app := newOAuthTestService(t, fixture, transport)
	principal := app.UserPrincipal()
	fixture.setExpiresIn(60)

	start := startManualFlow(t, app, principal, "", OAuthAccountInput{Name: "Mail"})
	nonce, _ := flowNonce(t, app, start.FlowID)
	fixture.setIdentity("subject-a", "person@contoso.com", nonce)
	status, err := app.CompleteMailOAuthAuthorizationCode(
		t.Context(), principal, start.FlowID, CompleteOAuthAuthorizationCodeInput{Code: "authorization-code"},
	)
	requireNoError(t, err)

	fixture.setRotateRefresh(true)
	credentials, err := app.openConnectionCredentials(t.Context(), status.AccountID)
	requireNoError(t, err)
	if credentials.OAuth == nil ||
		credentials.OAuth.AccessToken != "refreshed-access-token" ||
		credentials.OAuth.RefreshToken != "rotated-refresh-token" {
		t.Fatalf("refreshed credentials = %+v", credentials.OAuth)
	}
	fixture.mu.Lock()
	if fixture.refreshCalls != 1 {
		fixture.mu.Unlock()
		t.Fatalf("refresh calls = %d, want 1", fixture.refreshCalls)
	}
	fixture.mu.Unlock()

	now = now.Add(3 * time.Hour)
	fixture.setTokenError("invalid_grant", http.StatusBadRequest)
	if _, err := app.openConnectionCredentials(t.Context(), status.AccountID); err == nil {
		t.Fatal("expired refresh token was accepted")
	} else {
		requireErrorCode(t, err, "OAUTH_REAUTH_REQUIRED")
	}
	account, err := app.accountByID(t.Context(), status.AccountID)
	requireNoError(t, err)
	if account.Status != "error" {
		t.Fatalf("account status = %q, want error", account.Status)
	}
	connection, err := app.accountConnection(t.Context(), status.AccountID)
	requireNoError(t, err)
	if connection.SyncState != "error" || connection.LastSyncError == "" {
		t.Fatalf("connection state = %+v", connection)
	}
}

func TestMicrosoftPasswordConnectionIsRejected(t *testing.T) {
	now := testEpoch
	fixture := newOAuthProviderFixture(t, &now)
	transport := &oauthTestTransport{Backend: mailclient.NewBackend()}
	app := newOAuthTestService(t, fixture, transport)
	principal := app.UserPrincipal()
	_, _, err := app.CreateIMAPAccount(t.Context(), principal, IMAPConnectionInput{
		Name: "Password Mail", Email: "person@outlook.com",
		SyncIntervalMinutes: 5, SyncMessageLimit: 50,
		IMAPHost: "outlook.office365.com", IMAPPort: 993, IMAPSecurity: "tls",
		IMAPUsername: "person@outlook.com", IMAPPassword: "not-allowed",
		SMTPHost: "smtp.office365.com", SMTPPort: 587, SMTPSecurity: "starttls",
		SMTPUsername: "person@outlook.com", SMTPPassword: "not-allowed",
	})
	if err == nil {
		t.Fatal("Microsoft password connection was accepted")
	}
	requireErrorCode(t, err, "MICROSOFT_OAUTH_REQUIRED")
	if calls, _, _ := transport.snapshot(); calls != 0 {
		t.Fatalf("Microsoft password connection contacted mail servers %d times", calls)
	}
}

func oauthTestIDToken(t *testing.T, key *rsa.PrivateKey, keyID string, claims map[string]any) string {
	t.Helper()
	header, err := json.Marshal(map[string]any{"alg": "RS256", "kid": keyID, "typ": "JWT"})
	requireNoError(t, err)
	payload, err := json.Marshal(claims)
	requireNoError(t, err)
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	requireNoError(t, err)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func oauthTestJWKS(t *testing.T, key *rsa.PrivateKey, keyID string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA",
			"kid": keyID,
			"use": "sig",
			"alg": "RS256",
			"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
		}},
	})
	requireNoError(t, err)
	return body
}

func cloneOAuthValues(values url.Values) url.Values {
	result := make(url.Values, len(values))
	for key, items := range values {
		result[key] = append([]string(nil), items...)
	}
	return result
}

func oauthTestScopes(value string) bool {
	return strings.Contains(value, "offline_access") &&
		strings.Contains(value, "IMAP.AccessAsUser.All") &&
		strings.Contains(value, "SMTP.Send")
}
