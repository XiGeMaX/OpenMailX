package mailoauth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testClientID = "microsoft-client-id"
	testTenantID = "11111111-1111-1111-1111-111111111111"
	testRedirect = "http://localhost:8787/oauth/callback"
	testVerifier = "pkce_verifier_abcdefghijklmnopqrstuvwxyz0123456789"
	testNonce    = "test-nonce-value"
)

var testNow = time.Date(2026, time.December, 18, 8, 0, 0, 0, time.UTC)

func TestAuthorizationURLUsesMicrosoftAuthorizationCodePKCE(t *testing.T) {
	manager := New(Config{
		Microsoft: ProviderConfig{ClientID: testClientID, ClientSecret: "client-secret"},
		Clock:     func() time.Time { return testNow },
	})
	verifier, challenge, err := NewPKCE()
	requireNoError(t, err)
	if len(verifier) < 43 || len(verifier) > 128 {
		t.Fatalf("PKCE verifier length = %d", len(verifier))
	}
	sum := sha256.Sum256([]byte(verifier))
	if challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatal("PKCE challenge is not the S256 transformation of its verifier")
	}
	authorizationURL, err := manager.AuthorizationURL(
		"random-state", verifier, "random-nonce", testRedirect, "person@contoso.com",
	)
	requireNoError(t, err)
	if strings.Contains(authorizationURL, verifier) || strings.Contains(authorizationURL, "client-secret") {
		t.Fatal("authorization URL contains a PKCE verifier or client secret")
	}
	parsed, err := url.Parse(authorizationURL)
	requireNoError(t, err)
	query := parsed.Query()
	if query.Get("response_type") != "code" ||
		query.Get("client_id") != testClientID ||
		query.Get("redirect_uri") != testRedirect ||
		query.Get("state") != "random-state" ||
		query.Get("nonce") != "random-nonce" ||
		query.Get("code_challenge") != challenge ||
		query.Get("code_challenge_method") != "S256" ||
		query.Get("prompt") != "select_account" ||
		query.Get("login_hint") != "person@contoso.com" ||
		!strings.Contains(query.Get("scope"), "offline_access") ||
		!strings.Contains(query.Get("scope"), "https://outlook.office.com/IMAP.AccessAsUser.All") ||
		!strings.Contains(query.Get("scope"), "https://outlook.office.com/SMTP.Send") ||
		strings.Contains(query.Get("scope"), "google") {
		t.Fatalf("unexpected authorization query: %v", query)
	}
	if _, err := manager.AuthorizationURL(
		"state", verifier, "nonce", "http://attacker.example/oauth/callback", "",
	); err == nil {
		t.Fatal("non-loopback plain HTTP redirect was accepted")
	}
}

func TestExchangeAndRefreshValidateMicrosoftToken(t *testing.T) {
	const (
		clientSecret = "client-secret"
		refreshToken = "offline-refresh-token"
	)
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireNoError(t, err)
	const keyID = "test-key"
	idToken := signedTestIDToken(t, signingKey, keyID, map[string]any{
		"iss":                "https://login.microsoftonline.com/" + testTenantID + "/v2.0",
		"sub":                "subject-42",
		"aud":                testClientID,
		"tid":                testTenantID,
		"exp":                testNow.Add(time.Hour).Unix(),
		"nbf":                testNow.Add(-time.Minute).Unix(),
		"nonce":              testNonce,
		"email":              "person@contoso.com",
		"preferred_username": "person@contoso.com",
		"name":               "Person Example",
	})
	jwks := testJSONWebKeySet(t, signingKey, keyID)

	var mu sync.Mutex
	var requests []url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/keys" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(jwks)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, cloneValues(r.PostForm))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			if r.PostForm.Get("code") != "authorization-code" ||
				r.PostForm.Get("redirect_uri") != testRedirect ||
				r.PostForm.Get("code_verifier") != testVerifier ||
				r.PostForm.Get("client_id") != testClientID ||
				r.PostForm.Get("client_secret") != clientSecret {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "initial-access-token",
				"refresh_token": refreshToken,
				"id_token":      idToken,
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		case "refresh_token":
			if r.PostForm.Get("refresh_token") != refreshToken ||
				r.PostForm.Get("client_secret") != clientSecret {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "refreshed-access-token",
				"token_type":   "Bearer",
				"expires_in":   7200,
			})
		default:
			http.Error(w, `{"error":"unsupported_grant_type"}`, http.StatusBadRequest)
		}
	}))
	defer server.Close()

	manager := New(Config{
		Microsoft: ProviderConfig{
			ClientID: testClientID, ClientSecret: clientSecret, Tenant: testTenantID,
			Endpoints: ProviderEndpoints{TokenURL: server.URL + "/token", JWKSURL: server.URL + "/keys"},
		},
		Clock: func() time.Time { return testNow },
	})
	token, err := manager.Exchange(t.Context(), "authorization-code", testRedirect, testVerifier, testNonce)
	requireNoError(t, err)
	if token.AccessToken != "initial-access-token" ||
		token.RefreshToken != refreshToken ||
		token.Identity.Subject != "subject-42" ||
		token.Identity.Email != "person@contoso.com" ||
		token.Identity.Username != "person@contoso.com" ||
		token.Identity.Name != "Person Example" ||
		!token.ExpiresAt.Equal(testNow.Add(time.Hour)) {
		t.Fatalf("unexpected exchanged token: %+v", token)
	}
	refreshed, err := manager.Refresh(t.Context(), token.RefreshToken)
	requireNoError(t, err)
	if refreshed.AccessToken != "refreshed-access-token" ||
		refreshed.RefreshToken != refreshToken ||
		!refreshed.ExpiresAt.Equal(testNow.Add(2*time.Hour)) {
		t.Fatalf("unexpected refreshed token: %+v", refreshed)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 ||
		requests[0].Get("code_verifier") != testVerifier ||
		requests[1].Get("grant_type") != "refresh_token" ||
		requests[1].Get("scope") != "" {
		t.Fatalf("unexpected token requests: %+v", requests)
	}
}

func TestDeviceCodeFlowStartsAndPollsMicrosoft(t *testing.T) {
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireNoError(t, err)
	const keyID = "device-code-key"
	jwks := testJSONWebKeySet(t, signingKey, keyID)
	// Microsoft never returns a nonce for the device code flow: there is no
	// authorize request that could carry one.
	idToken := signedTestIDToken(t, signingKey, keyID, map[string]any{
		"iss":                "https://login.microsoftonline.com/" + testTenantID + "/v2.0",
		"sub":                "subject-42",
		"aud":                testClientID,
		"tid":                testTenantID,
		"exp":                testNow.Add(time.Hour).Unix(),
		"nbf":                testNow.Add(-time.Minute).Unix(),
		"email":              "person@contoso.com",
		"preferred_username": "person@contoso.com",
		"name":               "Person Example",
	})

	var mu sync.Mutex
	var deviceRequests []url.Values
	var tokenRequests []url.Values
	polls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/keys":
			_, _ = w.Write(jwks)
		case "/devicecode":
			mu.Lock()
			deviceRequests = append(deviceRequests, cloneValues(r.PostForm))
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":      "device-code-secret",
				"user_code":        "ABCD-EFGH",
				"verification_uri": "https://microsoft.com/devicelogin",
				"expires_in":       900,
				"interval":         5,
				"message":          "Enter ABCD-EFGH at https://microsoft.com/devicelogin",
			})
		case "/token":
			mu.Lock()
			tokenRequests = append(tokenRequests, cloneValues(r.PostForm))
			polls++
			poll := polls
			mu.Unlock()
			if r.PostForm.Get("grant_type") != microsoftDeviceCodeGrantType ||
				r.PostForm.Get("device_code") != "device-code-secret" ||
				r.PostForm.Get("client_id") != testClientID {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			switch poll {
			case 1:
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "authorization_pending"})
			case 2:
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "slow_down"})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "device-access-token",
					"refresh_token": "device-refresh-token",
					"id_token":      idToken,
					"token_type":    "Bearer",
					"expires_in":    3600,
				})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	manager := New(Config{
		Microsoft: ProviderConfig{
			ClientID: testClientID, ClientSecret: "client-secret", Tenant: testTenantID,
			Endpoints: ProviderEndpoints{
				TokenURL:      server.URL + "/token",
				DeviceCodeURL: server.URL + "/devicecode",
				JWKSURL:       server.URL + "/keys",
			},
		},
		HTTPClient: server.Client(),
		Clock:      func() time.Time { return testNow },
	})

	pending, err := manager.StartDeviceCode(t.Context())
	requireNoError(t, err)
	if pending.DeviceCode != "device-code-secret" ||
		pending.UserCode != "ABCD-EFGH" ||
		pending.VerificationURL != "https://microsoft.com/devicelogin" ||
		pending.ExpiresIn != 900 || pending.Interval != 5 {
		t.Fatalf("unexpected device code: %+v", pending)
	}

	if _, err := manager.PollDeviceCode(t.Context(), pending.DeviceCode); !errors.Is(err, ErrAuthorizationPending) {
		t.Fatalf("first poll error = %v, want ErrAuthorizationPending", err)
	}
	if _, err := manager.PollDeviceCode(t.Context(), pending.DeviceCode); !errors.Is(err, ErrSlowDown) {
		t.Fatalf("second poll error = %v, want ErrSlowDown", err)
	}
	token, err := manager.PollDeviceCode(t.Context(), pending.DeviceCode)
	requireNoError(t, err)
	if token.AccessToken != "device-access-token" ||
		token.RefreshToken != "device-refresh-token" ||
		token.Identity.Subject != "subject-42" ||
		token.Identity.Email != "person@contoso.com" ||
		!token.ExpiresAt.Equal(testNow.Add(time.Hour)) {
		t.Fatalf("unexpected device code token: %+v", token)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(deviceRequests) != 1 ||
		deviceRequests[0].Get("client_id") != testClientID ||
		!strings.Contains(deviceRequests[0].Get("scope"), "offline_access") ||
		!strings.Contains(deviceRequests[0].Get("scope"), "https://outlook.office.com/IMAP.AccessAsUser.All") ||
		!strings.Contains(deviceRequests[0].Get("scope"), "https://outlook.office.com/SMTP.Send") {
		t.Fatalf("unexpected device code request: %+v", deviceRequests)
	}
	if len(tokenRequests) != 3 ||
		tokenRequests[0].Get("client_secret") != "client-secret" ||
		tokenRequests[2].Get("device_code") != "device-code-secret" {
		t.Fatalf("unexpected device code token requests: %+v", tokenRequests)
	}
}

func TestIDTokenValidationRejectsInvalidClaims(t *testing.T) {
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireNoError(t, err)
	const keyID = "validation-key"
	jwks := testJSONWebKeySet(t, signingKey, keyID)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/keys" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwks)
	}))
	defer server.Close()

	manager := New(Config{
		Microsoft: ProviderConfig{
			ClientID: testClientID, Tenant: testTenantID,
			Endpoints: ProviderEndpoints{JWKSURL: server.URL + "/keys"},
		},
		Clock: func() time.Time { return testNow },
	})
	validClaims := func() map[string]any {
		return map[string]any{
			"iss":                "https://login.microsoftonline.com/" + testTenantID + "/v2.0",
			"sub":                "subject-42",
			"aud":                testClientID,
			"tid":                testTenantID,
			"exp":                testNow.Add(time.Hour).Unix(),
			"nbf":                testNow.Add(-time.Minute).Unix(),
			"nonce":              testNonce,
			"email":              "person@contoso.com",
			"preferred_username": "person@contoso.com",
			"email_verified":     true,
		}
	}
	tests := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"nonce mismatch", func(claims map[string]any) { claims["nonce"] = "another-nonce" }},
		{"email unverified", func(claims map[string]any) { claims["email_verified"] = false }},
		{"missing email", func(claims map[string]any) {
			claims["email"] = ""
			claims["preferred_username"] = "person"
			claims["upn"] = "person"
		}},
		{"wrong audience", func(claims map[string]any) { claims["aud"] = "another-client" }},
		{"multiple audiences without azp", func(claims map[string]any) { claims["aud"] = []string{testClientID, "another-client"} }},
		{"wrong azp", func(claims map[string]any) {
			claims["aud"] = []string{testClientID, "another-client"}
			claims["azp"] = "another-client"
		}},
		{"tid mismatch", func(claims map[string]any) { claims["tid"] = "22222222-2222-2222-2222-222222222222" }},
		{"expired", func(claims map[string]any) { claims["exp"] = testNow.Add(-31 * time.Second).Unix() }},
		{"not yet valid", func(claims map[string]any) { claims["nbf"] = testNow.Add(31 * time.Second).Unix() }},
		{"wrong issuer host", func(claims map[string]any) { claims["iss"] = "https://example.com/" + testTenantID + "/v2.0" }},
		{"missing subject", func(claims map[string]any) { claims["sub"] = "" }},
		{"invalid email", func(claims map[string]any) { claims["email"] = "not-an-email" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			claims := validClaims()
			test.mutate(claims)
			token := signedTestIDToken(t, signingKey, keyID, claims)
			if _, err := manager.identityFromToken(t.Context(), token, testNonce); err == nil {
				t.Fatal("invalid identity token was accepted")
			}
		})
	}

	valid := signedTestIDToken(t, signingKey, keyID, validClaims())
	if identity, err := manager.identityFromToken(t.Context(), valid, testNonce); err != nil ||
		identity.Subject != "subject-42" || identity.Email != "person@contoso.com" {
		t.Fatalf("valid identity token rejected: %+v, %v", identity, err)
	}
}

func TestIDTokenTenantPolicies(t *testing.T) {
	const otherTenant = "22222222-2222-2222-2222-222222222222"
	claimsFor := func(issuerTenant string) idTokenClaims {
		return idTokenClaims{
			Issuer:    "https://login.microsoftonline.com/" + issuerTenant + "/v2.0",
			Subject:   "subject-42",
			Audience:  stringList{testClientID},
			TenantID:  issuerTenant,
			ExpiresAt: testNow.Add(time.Hour).Unix(),
			Nonce:     testNonce,
			Email:     "person@contoso.com",
		}
	}
	tests := []struct {
		name             string
		configuredTenant string
		issuerTenant     string
		want             bool
	}{
		{"common accepts organization", "common", testTenantID, true},
		{"common accepts consumer", "common", microsoftConsumerTenantID, true},
		{"organizations accepts organization", "organizations", testTenantID, true},
		{"organizations rejects consumer", "organizations", microsoftConsumerTenantID, false},
		{"consumers accepts consumer", "consumers", microsoftConsumerTenantID, true},
		{"consumers rejects organization", "consumers", testTenantID, false},
		{"specific tenant accepts itself", testTenantID, testTenantID, true},
		{"specific tenant rejects another", testTenantID, otherTenant, false},
		{"issuer cannot be common", "common", "common", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manager := New(Config{
				Microsoft: ProviderConfig{
					ClientID: testClientID,
					Tenant:   test.configuredTenant,
				},
				Clock: func() time.Time { return testNow },
			})
			err := manager.validateIdentityClaims(claimsFor(test.issuerTenant), testNonce)
			if test.want && err != nil {
				t.Fatalf("valid tenant claims rejected: %v", err)
			}
			if !test.want && err == nil {
				t.Fatal("invalid tenant claims were accepted")
			}
		})
	}
}

func TestJWKSCacheRefreshesOnceForRotatedKey(t *testing.T) {
	firstKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireNoError(t, err)
	secondKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireNoError(t, err)
	var requests atomic.Int32
	var mu sync.Mutex
	currentJWKS := testJSONWebKeySet(t, firstKey, "first-key")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/keys" {
			http.NotFound(w, r)
			return
		}
		requests.Add(1)
		mu.Lock()
		body := currentJWKS
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()

	manager := New(Config{
		Microsoft: ProviderConfig{
			ClientID: testClientID, Tenant: testTenantID,
			Endpoints: ProviderEndpoints{JWKSURL: server.URL + "/keys"},
		},
		Clock: func() time.Time { return testNow },
	})
	claims := map[string]any{
		"iss": "https://login.microsoftonline.com/" + testTenantID + "/v2.0",
		"sub": "subject-42", "aud": testClientID, "tid": testTenantID,
		"exp": testNow.Add(time.Hour).Unix(), "nonce": testNonce,
		"email": "person@contoso.com",
	}
	first := signedTestIDToken(t, firstKey, "first-key", claims)
	if _, err := manager.identityFromToken(t.Context(), first, testNonce); err != nil {
		t.Fatalf("first token: %v", err)
	}
	if _, err := manager.identityFromToken(t.Context(), first, testNonce); err != nil {
		t.Fatalf("cached token: %v", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("JWKS requests after cached verification = %d, want 1", got)
	}

	mu.Lock()
	currentJWKS = testJSONWebKeySet(t, secondKey, "second-key")
	mu.Unlock()
	rotated := signedTestIDToken(t, secondKey, "second-key", claims)
	if _, err := manager.identityFromToken(t.Context(), rotated, testNonce); err != nil {
		t.Fatalf("rotated token: %v", err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("JWKS requests after rotation = %d, want 2", got)
	}
}

func TestLoadConfigIgnoresLegacyGmailBlockAndRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, configFilename)
	if err := os.WriteFile(path, []byte(`{
		"callbackUrl": "https://mail.example.com/oauth/callback",
		"microsoft": {
			"clientId": "client-id",
			"clientSecret": "secret",
			"tenant": "organizations"
		}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig(dir)
	requireNoError(t, err)
	if config.CallbackURL != "https://mail.example.com/oauth/callback" ||
		config.Microsoft.ClientID != "client-id" ||
		config.Microsoft.ClientSecret != "secret" ||
		config.Microsoft.Tenant != "organizations" {
		t.Fatalf("unexpected config: %+v", config)
	}
	if err := os.WriteFile(path, []byte(`{
		"gmail": {"clientId": "legacy", "clientSecret": "legacy-secret"},
		"microsoft": {"clientId": "client-id", "tenant": "common"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err = LoadConfig(dir)
	requireNoError(t, err)
	if config.Microsoft.ClientID != "client-id" || config.Microsoft.Tenant != "common" ||
		config.CallbackURL != "" {
		t.Fatalf("legacy Gmail block changed the Microsoft configuration: %+v", config)
	}
	if err := os.WriteFile(path, []byte(`{
		"microsoft": {"clientId": "client-id"},
		"unexpected": true
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(dir); err == nil {
		t.Fatal("unknown OAuth configuration field was accepted")
	}
}

func TestStatusesExposeMicrosoftAuthorizationModes(t *testing.T) {
	statuses := New(Config{}).Statuses()
	if len(statuses) != 1 {
		t.Fatalf("statuses = %+v", statuses)
	}
	status := statuses[0]
	if status.ID != Microsoft || status.Configured ||
		!status.AuthorizationCodeAvailable ||
		len(status.AuthorizationModes) != 2 ||
		status.AuthorizationModes[0] != "authorization_code" ||
		status.AuthorizationModes[1] != "device_code" {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestDefaultConfigUsesEnvironmentAndBundledValuesWithoutOAuthFile(t *testing.T) {
	previousClientID, previousTenant := bundledMicrosoftClientID, bundledMicrosoftTenant
	t.Cleanup(func() {
		bundledMicrosoftClientID, bundledMicrosoftTenant = previousClientID, previousTenant
	})
	bundledMicrosoftClientID = "bundled-client"
	bundledMicrosoftTenant = "consumers"
	t.Setenv("OPENMAILX_MICROSOFT_CLIENT_ID", "")
	t.Setenv("OPENMAILX_MICROSOFT_TENANT", "")

	config := DefaultConfig()
	if config.Microsoft.ClientID != "bundled-client" || config.Microsoft.Tenant != "consumers" {
		t.Fatalf("bundled default config = %+v", config)
	}

	t.Setenv("OPENMAILX_MICROSOFT_CLIENT_ID", "env-client")
	t.Setenv("OPENMAILX_MICROSOFT_TENANT", "organizations")
	config = DefaultConfig()
	if config.Microsoft.ClientID != "env-client" || config.Microsoft.Tenant != "organizations" {
		t.Fatalf("environment default config = %+v", config)
	}
}

func TestIsReauthenticationRequired(t *testing.T) {
	if !IsReauthenticationRequired(ErrReauthenticationRequired) {
		t.Fatal("ErrReauthenticationRequired was not recognized")
	}
	for _, code := range []string{"invalid_grant", "interaction_required", "consent_required", "login_required"} {
		if !IsReauthenticationRequired(&Error{Code: code, Provider: Microsoft}) {
			t.Fatalf("%s was not treated as reauthentication required", code)
		}
	}
	if IsReauthenticationRequired(errors.New("network error")) {
		t.Fatal("generic error was treated as reauthentication required")
	}
}

func signedTestIDToken(t *testing.T, key *rsa.PrivateKey, keyID string, claims map[string]any) string {
	t.Helper()
	headerJSON, err := json.Marshal(map[string]any{"alg": "RS256", "kid": keyID, "typ": "JWT"})
	requireNoError(t, err)
	payloadJSON, err := json.Marshal(claims)
	requireNoError(t, err)
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(payloadJSON)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	requireNoError(t, err)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func testJSONWebKeySet(t *testing.T, key *rsa.PrivateKey, keyID string) []byte {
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

func cloneValues(values url.Values) url.Values {
	result := make(url.Values, len(values))
	for key, items := range values {
		result[key] = append([]string(nil), items...)
	}
	return result
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
