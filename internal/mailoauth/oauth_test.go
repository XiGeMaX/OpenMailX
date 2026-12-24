package mailoauth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var oauthTestNow = time.Date(2026, time.December, 18, 8, 0, 0, 0, time.UTC)

func TestAuthorizationURLUsesPKCEStateNonceAndOfflineAccess(t *testing.T) {
	manager := New(Config{
		Gmail: ProviderConfig{
			ClientID:     "desktop-client-id",
			ClientSecret: "installed-client-secret",
		},
		Clock: func() time.Time { return oauthTestNow },
	})
	verifier, challenge, err := NewPKCE()
	requireTestNoError(t, err)
	authorizationURL, err := manager.AuthorizationURL(
		Gmail, "random-state", verifier, "random-nonce",
		"http://localhost:8787/oauth/callback", "person@gmail.com",
	)
	requireTestNoError(t, err)
	if strings.Contains(authorizationURL, verifier) || strings.Contains(authorizationURL, "installed-client-secret") {
		t.Fatal("authorization URL contains a PKCE verifier or client secret")
	}
	parsed, err := url.Parse(authorizationURL)
	requireTestNoError(t, err)
	query := parsed.Query()
	if query.Get("response_type") != "code" ||
		query.Get("client_id") != "desktop-client-id" ||
		query.Get("redirect_uri") != "http://localhost:8787/oauth/callback" ||
		query.Get("state") != "random-state" ||
		query.Get("nonce") != "random-nonce" ||
		query.Get("code_challenge") != challenge ||
		query.Get("code_challenge_method") != "S256" ||
		query.Get("access_type") != "offline" ||
		!strings.Contains(query.Get("prompt"), "consent") ||
		!strings.Contains(query.Get("scope"), "https://mail.google.com/") {
		t.Fatalf("unexpected authorization query: %v", query)
	}
	sum := sha256.Sum256([]byte(verifier))
	if challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatal("PKCE challenge is not the S256 transformation of its verifier")
	}
	publicAuthorizationURL, err := manager.AuthorizationURL(
		Gmail, "state", verifier, "nonce", "https://attacker.example/oauth/callback", "person@gmail.com",
	)
	requireTestNoError(t, err)
	if !strings.Contains(publicAuthorizationURL, "https%3A%2F%2Fattacker.example%2Foauth%2Fcallback") {
		t.Fatalf("public HTTPS callback was not preserved: %s", publicAuthorizationURL)
	}
	if _, err := manager.AuthorizationURL(
		Gmail, "state", verifier, "nonce", "http://attacker.example/oauth/callback", "person@gmail.com",
	); err == nil {
		t.Fatal("non-loopback plain HTTP redirect was accepted")
	}
}

func TestExchangeAndRefreshValidateAndPreserveRefreshToken(t *testing.T) {
	const (
		clientID     = "desktop-client-id"
		clientSecret = "installed-client-secret"
		redirectURI  = "http://localhost:8787/oauth/callback"
		pkceVerifier = "pkce_verifier_abcdefghijklmnopqrstuvwxyz0123456789"
	)
	var mu sync.Mutex
	var requests []url.Values
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireTestNoError(t, err)
	const signingKeyID = "test-key"
	jwks := testJSONWebKeySet(t, signingKey, signingKeyID)
	initialIDToken := signedTestIDToken(t, signingKey, signingKeyID, Gmail, clientID, "subject-42", "oauth-nonce")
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
		form := r.PostForm
		mu.Lock()
		requests = append(requests, cloneValues(form))
		mu.Unlock()
		if form.Get("client_id") != clientID || form.Get("client_secret") != clientSecret {
			http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch form.Get("grant_type") {
		case "authorization_code":
			if form.Get("code") != "authorization-code" ||
				form.Get("redirect_uri") != redirectURI ||
				form.Get("code_verifier") != pkceVerifier {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "initial-access-token",
				"refresh_token": "offline-refresh-token",
				"id_token":      initialIDToken,
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		case "refresh_token":
			if form.Get("refresh_token") != "offline-refresh-token" {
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
		Gmail: ProviderConfig{
			ClientID: clientID, ClientSecret: clientSecret,
			Endpoints: ProviderEndpoints{TokenURL: server.URL + "/token", JWKSURL: server.URL + "/keys"},
		},
		Clock: func() time.Time { return oauthTestNow },
	})
	token, err := manager.Exchange(
		t.Context(), Gmail, "authorization-code", redirectURI,
		pkceVerifier, "oauth-nonce",
	)
	requireTestNoError(t, err)
	if token.AccessToken != "initial-access-token" ||
		token.RefreshToken != "offline-refresh-token" ||
		token.Identity.Subject != "subject-42" ||
		token.Identity.Email != "person@gmail.com" ||
		!token.ExpiresAt.Equal(oauthTestNow.Add(time.Hour)) {
		t.Fatalf("unexpected exchanged token: %+v", token)
	}

	refreshed, err := manager.Refresh(t.Context(), Gmail, token.RefreshToken)
	requireTestNoError(t, err)
	if refreshed.AccessToken != "refreshed-access-token" ||
		refreshed.RefreshToken != "offline-refresh-token" ||
		!refreshed.ExpiresAt.Equal(oauthTestNow.Add(2*time.Hour)) {
		t.Fatalf("unexpected refreshed token: %+v", refreshed)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 ||
		requests[0].Get("code_verifier") != pkceVerifier ||
		requests[1].Get("grant_type") != "refresh_token" ||
		requests[1].Get("scope") != "" {
		t.Fatalf("unexpected token requests: %+v", requests)
	}
}

func TestMicrosoftDeviceAuthorizationAndTokenPolling(t *testing.T) {
	const (
		clientID     = "microsoft-device-client"
		clientSecret = "microsoft-device-secret"
	)
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireTestNoError(t, err)
	const signingKeyID = "device-test-key"
	jwks := testJSONWebKeySet(t, signingKey, signingKeyID)
	idToken := signedTestIDToken(
		t, signingKey, signingKeyID, Microsoft, clientID, "device-subject", "",
	)

	var (
		mu            sync.Mutex
		pollAttempt   int
		deviceRequest url.Values
		tokenRequests []url.Values
	)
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
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/devicecode":
			mu.Lock()
			deviceRequest = cloneValues(r.PostForm)
			mu.Unlock()
			if r.PostForm.Get("client_id") != clientID ||
				!strings.Contains(r.PostForm.Get("scope"), "IMAP.AccessAsUser.All") ||
				!strings.Contains(r.PostForm.Get("scope"), "offline_access") {
				http.Error(w, `{"error":"invalid_request"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":      "device-code-secret",
				"user_code":        "ABCD-EFGH",
				"verification_uri": "https://microsoft.com/devicelogin",
				"expires_in":       900,
				"interval":         75,
				"message":          "Enter the code to sign in",
			})
		case "/token":
			mu.Lock()
			pollAttempt++
			attempt := pollAttempt
			tokenRequests = append(tokenRequests, cloneValues(r.PostForm))
			mu.Unlock()
			if r.PostForm.Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" ||
				r.PostForm.Get("device_code") != "device-code-secret" ||
				r.PostForm.Get("client_id") != clientID ||
				r.PostForm.Get("client_secret") != clientSecret {
				http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
				return
			}
			switch attempt {
			case 1:
				http.Error(w, `{"error":"authorization_pending"}`, http.StatusBadRequest)
			case 2:
				http.Error(w, `{"error":"temporarily_unavailable"}`, http.StatusServiceUnavailable)
			case 3:
				http.Error(w, `{"error":"slow_down"}`, http.StatusBadRequest)
			case 4:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "device-access-token",
					"refresh_token": "device-refresh-token",
					"id_token":      idToken,
					"token_type":    "Bearer",
					"expires_in":    3600,
				})
			default:
				http.Error(w, `{"error":"access_denied"}`, http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	manager := New(Config{
		Microsoft: ProviderConfig{
			ClientID: clientID, ClientSecret: clientSecret,
			Endpoints: ProviderEndpoints{
				DeviceCodeURL: server.URL + "/devicecode",
				TokenURL:      server.URL + "/token",
				JWKSURL:       server.URL + "/keys",
			},
		},
		Clock: func() time.Time { return oauthTestNow },
	})
	authorization, err := manager.StartDeviceAuthorization(
		t.Context(), Microsoft, []string{"mail", "calendar"},
	)
	requireTestNoError(t, err)
	if authorization.VerificationURL != "https://microsoft.com/devicelogin" ||
		authorization.UserCode != "ABCD-EFGH" ||
		authorization.Interval != 75*time.Second ||
		!authorization.ExpiresAt.Equal(oauthTestNow.Add(15*time.Minute)) {
		t.Fatalf("unexpected device authorization: %+v", authorization)
	}

	_, status, err := manager.PollDeviceAuthorization(t.Context(), Microsoft, authorization.DeviceCode)
	requireTestNoError(t, err)
	if status != "authorization_pending" {
		t.Fatalf("first device status = %q", status)
	}
	_, status, err = manager.PollDeviceAuthorization(t.Context(), Microsoft, authorization.DeviceCode)
	requireTestNoError(t, err)
	if status != "temporarily_unavailable" {
		t.Fatalf("transient device status = %q", status)
	}
	_, status, err = manager.PollDeviceAuthorization(t.Context(), Microsoft, authorization.DeviceCode)
	requireTestNoError(t, err)
	if status != "slow_down" {
		t.Fatalf("slow-down device status = %q", status)
	}
	token, status, err := manager.PollDeviceAuthorization(t.Context(), Microsoft, authorization.DeviceCode)
	requireTestNoError(t, err)
	if status != "authorized" ||
		token.AccessToken != "device-access-token" ||
		token.RefreshToken != "device-refresh-token" ||
		token.Identity.Subject != "device-subject" ||
		token.Identity.Email != "person@gmail.com" {
		t.Fatalf("device token = %+v, status = %q", token, status)
	}
	_, _, err = manager.PollDeviceAuthorization(t.Context(), Microsoft, authorization.DeviceCode)
	var oauthErr *Error
	if !errors.As(err, &oauthErr) || oauthErr.Code != "access_denied" {
		t.Fatalf("terminal device error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if deviceRequest.Get("client_id") != clientID ||
		deviceRequest.Get("client_secret") != "" ||
		len(tokenRequests) != 5 ||
		tokenRequests[0].Get("client_secret") != clientSecret {
		t.Fatalf("unexpected device requests: %+v %+v", deviceRequest, tokenRequests)
	}
}

func TestMicrosoftSupportsAuthorizationCodeAndDeviceLoginHint(t *testing.T) {
	const (
		clientID     = "microsoft-device-client"
		redirectURI  = "http://localhost:8787/oauth/callback"
		pkceVerifier = "pkce_verifier_abcdefghijklmnopqrstuvwxyz0123456789"
	)
	var deviceForm url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		deviceForm = cloneValues(r.PostForm)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code":      "device-code",
			"user_code":        "ABCD-EFGH",
			"verification_uri": "https://microsoft.com/devicelogin",
			"expires_in":       900,
			"interval":         5,
		})
	}))
	defer server.Close()
	manager := New(Config{Microsoft: ProviderConfig{
		ClientID: clientID,
		Endpoints: ProviderEndpoints{
			AuthorizationURL: server.URL + "/authorize",
			DeviceCodeURL:    server.URL + "/devicecode",
			TokenURL:         server.URL + "/token",
			JWKSURL:          server.URL + "/keys",
		},
	}})
	authorizationURL, err := manager.AuthorizationURL(
		Microsoft, "state", pkceVerifier, "nonce", redirectURI, "person@outlook.com",
	)
	requireTestNoError(t, err)
	parsed, err := url.Parse(authorizationURL)
	requireTestNoError(t, err)
	query := parsed.Query()
	if query.Get("response_type") != "code" ||
		query.Get("code_challenge_method") != "S256" ||
		query.Get("code_challenge") == "" ||
		query.Get("redirect_uri") != redirectURI ||
		query.Get("login_hint") != "person@outlook.com" {
		t.Fatalf("Microsoft authorization-code URL = %s", authorizationURL)
	}
	_, err = manager.Exchange(
		t.Context(), Microsoft, "code", redirectURI, pkceVerifier, "nonce",
	)
	var oauthErr *Error
	if !errors.As(err, &oauthErr) || oauthErr.Code != "invalid_response" {
		t.Fatalf("Microsoft code exchange did not reach token response validation: %v", err)
	}
	_, err = manager.StartDeviceAuthorizationForEmail(
		t.Context(), Microsoft, []string{"mail"}, "person@outlook.com",
	)
	requireTestNoError(t, err)
	if deviceForm.Get("login_hint") != "person@outlook.com" ||
		deviceForm.Get("client_secret") != "" ||
		!strings.Contains(deviceForm.Get("scope"), "IMAP.AccessAsUser.All") {
		t.Fatalf("unexpected Microsoft device prefill form: %+v", deviceForm)
	}
}

func TestMicrosoftOAuthErrorKeepsOnlyStableProviderCode(t *testing.T) {
	err := newOAuthError(
		Microsoft,
		"invalid_client",
		"AADSTS7000218: The request body must contain the following parameter: 'client_assertion' or 'client_secret'. Trace ID: private",
		http.StatusUnauthorized,
	)
	if err.Code != "invalid_client" || err.ProviderCode != "AADSTS7000218" ||
		strings.Contains(err.ProviderCode, ":") {
		t.Fatalf("Microsoft OAuth error classification = %+v", err)
	}
	if err.Description == "" {
		t.Fatal("internal provider description was unexpectedly discarded")
	}
}

func TestAuthorizationCodeExchangeRequiresNonce(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		http.Error(w, `{"error":"unexpected_request"}`, http.StatusInternalServerError)
	}))
	defer server.Close()

	manager := New(Config{
		Gmail: ProviderConfig{
			ClientID: "desktop-client-id", ClientSecret: "installed-client-secret",
			Endpoints: ProviderEndpoints{TokenURL: server.URL},
		},
	})
	_, err := manager.Exchange(
		t.Context(), Gmail, "authorization-code", "http://localhost:8787/oauth/callback",
		"pkce_verifier_abcdefghijklmnopqrstuvwxyz0123456789", "",
	)
	var oauthErr *Error
	if !errors.As(err, &oauthErr) || oauthErr.Code != "invalid_token" {
		t.Fatalf("missing-nonce exchange error = %v, want invalid_token", err)
	}
	if requests != 0 {
		t.Fatalf("token endpoint requests = %d, want 0", requests)
	}
}

func TestOAuthCallbackURLValidationSupportsHTTPSAndLoopback(t *testing.T) {
	for _, callback := range []string{
		"https://mail.example.test/oauth/callback",
		"https://mail.example.test/openmailx/oauth/callback",
		"http://localhost:8787/oauth/callback",
		"http://127.0.0.1:8787/oauth/callback",
	} {
		if err := ValidateCallbackURL(callback); err != nil {
			t.Fatalf("valid callback %q was rejected: %v", callback, err)
		}
	}
	for _, callback := range []string{
		"http://mail.example.test/oauth/callback",
		"https://mail.example.test/callback",
		"https://mail.example.test/oauth%2Fcallback",
		"https://user:password@mail.example.test/oauth/callback",
		"https://mail.example.test/oauth/callback?next=/",
		"https://mail.example.test/oauth/callback#fragment",
	} {
		if err := ValidateCallbackURL(callback); err == nil {
			t.Fatalf("invalid callback %q was accepted", callback)
		}
	}
}

func TestDeviceVerificationURLUsesExactMicrosoftPage(t *testing.T) {
	for _, raw := range []string{
		"https://microsoft.com/devicelogin",
		"https://MICROSOFT.COM/devicelogin",
		"https://login.microsoft.com/device",
	} {
		parsed, err := url.Parse(raw)
		requireTestNoError(t, err)
		if !validDeviceVerificationURL(parsed) {
			t.Fatalf("valid verification URL %q was rejected", raw)
		}
	}
	for _, raw := range []string{
		"http://microsoft.com/devicelogin",
		"https://microsoft.com/",
		"https://microsoft.com/devicelogin?code=secret",
		"https://login.microsoft.com/other",
		"https://user@microsoft.com/devicelogin",
		"https://attacker.example/devicelogin",
	} {
		parsed, err := url.Parse(raw)
		requireTestNoError(t, err)
		if validDeviceVerificationURL(parsed) {
			t.Fatalf("invalid verification URL %q was accepted", raw)
		}
	}
}

func TestGmailPublicClientUsesPKCEWithoutClientSecret(t *testing.T) {
	const (
		clientID     = "public-desktop-client"
		redirectURI  = "http://localhost:8787/oauth/callback"
		pkceVerifier = "pkce_verifier_abcdefghijklmnopqrstuvwxyz0123456789"
	)
	statusManager := New(Config{Gmail: ProviderConfig{ClientID: clientID}})
	if statuses := statusManager.Statuses(); len(statuses) == 0 || statuses[0].ID != Gmail || !statuses[0].Configured {
		t.Fatalf("public Gmail client status = %+v", statuses)
	}

	var mu sync.Mutex
	var requests []url.Values
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireTestNoError(t, err)
	const signingKeyID = "test-key"
	jwks := testJSONWebKeySet(t, signingKey, signingKeyID)
	initialIDToken := signedTestIDToken(t, signingKey, signingKeyID, Gmail, clientID, "subject-public", "oauth-nonce")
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
		form := r.PostForm
		mu.Lock()
		requests = append(requests, cloneValues(form))
		mu.Unlock()
		if form.Get("client_id") != clientID || form.Get("client_secret") != "" {
			http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch form.Get("grant_type") {
		case "authorization_code":
			if form.Get("code") != "authorization-code" ||
				form.Get("redirect_uri") != redirectURI ||
				form.Get("code_verifier") != pkceVerifier {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "public-access-token",
				"refresh_token": "public-refresh-token",
				"id_token":      initialIDToken,
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		case "refresh_token":
			if form.Get("refresh_token") != "public-refresh-token" {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "public-refreshed-token",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
		default:
			http.Error(w, `{"error":"unsupported_grant_type"}`, http.StatusBadRequest)
		}
	}))
	defer server.Close()

	manager := New(Config{
		Gmail: ProviderConfig{
			ClientID: clientID,
			Endpoints: ProviderEndpoints{
				TokenURL: server.URL + "/token",
				JWKSURL:  server.URL + "/keys",
			},
		},
		Clock: func() time.Time { return oauthTestNow },
	})
	token, err := manager.Exchange(
		t.Context(), Gmail, "authorization-code", redirectURI,
		pkceVerifier, "oauth-nonce",
	)
	requireTestNoError(t, err)
	if token.AccessToken != "public-access-token" ||
		token.RefreshToken != "public-refresh-token" ||
		token.Identity.Email != "person@gmail.com" {
		t.Fatalf("unexpected public-client token: %+v", token)
	}
	refreshed, err := manager.Refresh(t.Context(), Gmail, token.RefreshToken)
	requireTestNoError(t, err)
	if refreshed.AccessToken != "public-refreshed-token" ||
		refreshed.RefreshToken != "public-refresh-token" {
		t.Fatalf("unexpected public-client refresh: %+v", refreshed)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("public Gmail token request count = %d, want 2", len(requests))
	}
	for index, request := range requests {
		if request.Get("client_secret") != "" {
			t.Fatalf("public Gmail token request %d included a client secret", index)
		}
	}
	if requests[0].Get("code_verifier") != pkceVerifier {
		t.Fatalf("public Gmail exchange did not use PKCE: %+v", requests[0])
	}
}

func TestExchangeRejectsUnsignedOrWronglySignedIDToken(t *testing.T) {
	const (
		clientID     = "desktop-client-id"
		redirectURI  = "http://localhost:8787/oauth/callback"
		pkceVerifier = "pkce_verifier_abcdefghijklmnopqrstuvwxyz0123456789"
		signingKeyID = "test-key"
	)
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireTestNoError(t, err)
	untrustedKey, err := rsa.GenerateKey(rand.Reader, 2048)
	requireTestNoError(t, err)
	jwks := testJSONWebKeySet(t, signingKey, signingKeyID)
	var idToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/keys" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(jwks)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "access-token",
			"refresh_token": "refresh-token",
			"id_token":      idToken,
			"token_type":    "Bearer",
			"expires_in":    3600,
		})
	}))
	defer server.Close()

	manager := New(Config{
		Gmail: ProviderConfig{
			ClientID:     clientID,
			ClientSecret: "installed-client-secret",
			Endpoints: ProviderEndpoints{
				TokenURL: server.URL + "/token",
				JWKSURL:  server.URL + "/keys",
			},
		},
		Clock: func() time.Time { return oauthTestNow },
	})
	tests := []struct {
		name  string
		token string
	}{
		{
			name:  "unsigned",
			token: unsignedTestIDToken(t, Gmail, clientID, "subject-42", "oauth-nonce"),
		},
		{
			name:  "wrong key",
			token: signedTestIDToken(t, untrustedKey, signingKeyID, Gmail, clientID, "subject-42", "oauth-nonce"),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			idToken = test.token
			_, err := manager.Exchange(
				t.Context(), Gmail, "authorization-code", redirectURI,
				pkceVerifier, "oauth-nonce",
			)
			if err == nil {
				t.Fatal("identity token was accepted without a valid provider signature")
			}
			var oauthErr *Error
			if !errors.As(err, &oauthErr) || oauthErr.Code != "invalid_token" {
				t.Fatalf("identity token error = %v, want invalid_token", err)
			}
		})
	}
}

func TestAuthorizationScopesIncludeOnlySelectedSyncCapabilities(t *testing.T) {
	manager := New(Config{
		Gmail: ProviderConfig{ClientID: "desktop-client-id", ClientSecret: "installed-client-secret"},
	})
	verifier, _, err := NewPKCE()
	requireTestNoError(t, err)
	authorizationURL, err := manager.AuthorizationURLWithCapabilities(
		Gmail, "random-state", verifier, "random-nonce",
		"http://localhost:8787/oauth/callback", "", []string{"mail", "calendar"},
	)
	requireTestNoError(t, err)
	parsed, err := url.Parse(authorizationURL)
	requireTestNoError(t, err)
	scope := parsed.Query().Get("scope")
	if !strings.Contains(scope, "https://mail.google.com/") ||
		!strings.Contains(scope, "calendar.readonly") ||
		strings.Contains(scope, "contacts.readonly") {
		t.Fatalf("unexpected capability scopes: %q", scope)
	}
}

func TestRejectedRefreshRequiresReauthentication(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"refresh token expired"}`)
	}))
	defer server.Close()
	manager := New(Config{
		Microsoft: ProviderConfig{
			ClientID:  "client-id",
			Endpoints: ProviderEndpoints{TokenURL: server.URL},
		},
		Clock: func() time.Time { return oauthTestNow },
	})
	_, err := manager.Refresh(t.Context(), Microsoft, "expired-refresh-token")
	if !IsReauthenticationRequired(err) {
		t.Fatalf("invalid_grant did not require reauthentication: %v", err)
	}
}

func TestLoadConfigUsesDataDirectoryThenEnvironmentThenBundledDefaults(t *testing.T) {
	dataDir := t.TempDir()
	previousGmailClientID := bundledGmailClientID
	previousGmailClientSecret := bundledGmailClientSecret
	previousMicrosoftClientID := bundledMicrosoftClientID
	previousMicrosoftSecret := bundledMicrosoftSecret
	previousMicrosoftTenant := bundledMicrosoftTenant
	t.Cleanup(func() {
		bundledGmailClientID = previousGmailClientID
		bundledGmailClientSecret = previousGmailClientSecret
		bundledMicrosoftClientID = previousMicrosoftClientID
		bundledMicrosoftSecret = previousMicrosoftSecret
		bundledMicrosoftTenant = previousMicrosoftTenant
	})
	bundledGmailClientID = "bundled-gmail"
	bundledGmailClientSecret = "bundled-gmail-secret"
	bundledMicrosoftClientID = "bundled-microsoft"
	bundledMicrosoftSecret = "bundled-microsoft-secret"
	bundledMicrosoftTenant = "bundled-tenant"
	t.Setenv("OPENMAILX_GMAIL_CLIENT_ID", "")
	t.Setenv("OPENMAILX_OAUTH_CALLBACK_URL", "https://env.example.test/oauth/callback")
	t.Setenv("OPENMAILX_GMAIL_CLIENT_SECRET", "env-gmail-secret")
	t.Setenv("OPENMAILX_MICROSOFT_CLIENT_ID", "")
	t.Setenv("OPENMAILX_MICROSOFT_CLIENT_SECRET", "")
	t.Setenv("OPENMAILX_MICROSOFT_TENANT", "")
	raw := []byte(`{
		"callbackUrl":"https://mail.example.test/oauth/callback",
		"gmail":{"clientId":"file-gmail"}
	}`)
	requireTestNoError(t, os.WriteFile(filepath.Join(dataDir, configFilename), raw, 0o600))

	config, err := LoadConfig(dataDir)
	requireTestNoError(t, err)
	if config.CallbackURL != "https://mail.example.test/oauth/callback" ||
		config.Gmail.ClientID != "file-gmail" ||
		config.Gmail.ClientSecret != "env-gmail-secret" ||
		config.Microsoft.ClientID != "bundled-microsoft" ||
		config.Microsoft.ClientSecret != "bundled-microsoft-secret" ||
		config.Microsoft.Tenant != "bundled-tenant" {
		t.Fatalf("unexpected merged OAuth config: %+v", config)
	}

	unknown := filepath.Join(t.TempDir(), configFilename)
	requireTestNoError(t, os.WriteFile(unknown, []byte(`{"gmail":{"clientId":"x","tokenUrl":"http://evil"}}`), 0o600))
	if _, err := LoadConfig(filepath.Dir(unknown)); err == nil {
		t.Fatal("OAuth config accepted an endpoint override")
	}
	trailing := filepath.Join(t.TempDir(), configFilename)
	requireTestNoError(t, os.WriteFile(trailing, []byte(`{"gmail":{"clientId":"x"}} {"microsoft":{"clientId":"y"}}`), 0o600))
	if _, err := LoadConfig(filepath.Dir(trailing)); err == nil {
		t.Fatal("OAuth config accepted multiple JSON values")
	}
	badCallback := filepath.Join(t.TempDir(), configFilename)
	requireTestNoError(t, os.WriteFile(badCallback, []byte(`{"callbackUrl":"http://mail.example.test/oauth/callback"}`), 0o600))
	if _, err := LoadConfig(filepath.Dir(badCallback)); err == nil {
		t.Fatal("OAuth config accepted a non-loopback HTTP callback")
	}
}

func TestLoadConfigAllowsGmailPublicClientWithoutSecret(t *testing.T) {
	previousGmailClientSecret := bundledGmailClientSecret
	bundledGmailClientSecret = ""
	t.Cleanup(func() {
		bundledGmailClientSecret = previousGmailClientSecret
	})
	t.Setenv("OPENMAILX_GMAIL_CLIENT_SECRET", "")
	dataDir := t.TempDir()
	raw := []byte(`{"gmail":{"clientId":"public-gmail-client"}}`)
	requireTestNoError(t, os.WriteFile(filepath.Join(dataDir, configFilename), raw, 0o600))

	config, err := LoadConfig(dataDir)
	requireTestNoError(t, err)
	if config.Gmail.ClientID != "public-gmail-client" || config.Gmail.ClientSecret != "" {
		t.Fatalf("unexpected public Gmail config: %+v", config.Gmail)
	}
	if statuses := New(config).Statuses(); len(statuses) == 0 || !statuses[0].Configured {
		t.Fatalf("public Gmail config was not reported as configured: %+v", statuses)
	}
}

func TestConsumerMicrosoftConnectionUsesPersonalSMTPServer(t *testing.T) {
	manager := New(Config{Microsoft: ProviderConfig{ClientID: "client-id"}})
	personal, err := manager.Connection(Microsoft, "person@outlook.com")
	requireTestNoError(t, err)
	if personal.IMAPHost != "outlook.office365.com" ||
		personal.SMTPHost != "smtp-mail.outlook.com" ||
		personal.SMTPPort != 587 ||
		personal.SMTPSecurity != "starttls" {
		t.Fatalf("unexpected Outlook.com connection: %+v", personal)
	}
	work, err := manager.Connection(Microsoft, "person@contoso.com")
	requireTestNoError(t, err)
	if work.SMTPHost != "smtp.office365.com" {
		t.Fatalf("unexpected Microsoft 365 connection: %+v", work)
	}
}

func testIDTokenClaims(provider, audience, subject, nonce string) map[string]any {
	issuer := "https://accounts.google.com"
	if provider == Microsoft {
		issuer = "https://login.microsoftonline.com/common/v2.0"
	}
	return map[string]any{
		"iss": issuer, "aud": audience, "sub": subject, "nonce": nonce,
		"email": "person@gmail.com", "email_verified": true,
		"preferred_username": "person@gmail.com", "name": "Person",
		"exp": oauthTestNow.Add(time.Hour).Unix(),
	}
}

func signedTestIDToken(
	t *testing.T,
	key *rsa.PrivateKey,
	keyID,
	provider,
	audience,
	subject,
	nonce string,
) string {
	t.Helper()
	headerJSON, err := json.Marshal(map[string]any{"alg": "RS256", "kid": keyID, "typ": "JWT"})
	requireTestNoError(t, err)
	claimsJSON, err := json.Marshal(testIDTokenClaims(provider, audience, subject, nonce))
	requireTestNoError(t, err)
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	requireTestNoError(t, err)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func unsignedTestIDToken(t *testing.T, provider, audience, subject, nonce string) string {
	t.Helper()
	headerJSON, err := json.Marshal(map[string]any{"alg": "none", "typ": "JWT"})
	requireTestNoError(t, err)
	claimsJSON, err := json.Marshal(testIDTokenClaims(provider, audience, subject, nonce))
	requireTestNoError(t, err)
	return base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(claimsJSON) + "."
}

func testJSONWebKeySet(t *testing.T, key *rsa.PrivateKey, keyID string) []byte {
	t.Helper()
	exponent := big.NewInt(int64(key.PublicKey.E)).Bytes()
	payload, err := json.Marshal(map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA",
			"kid": keyID,
			"use": "sig",
			"alg": "RS256",
			"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(exponent),
		}},
	})
	requireTestNoError(t, err)
	return payload
}

func cloneValues(values url.Values) url.Values {
	result := make(url.Values, len(values))
	for key, entries := range values {
		result[key] = append([]string(nil), entries...)
	}
	return result
}

func requireTestNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
