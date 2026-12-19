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
	if _, err := manager.AuthorizationURL(
		Gmail, "state", verifier, "nonce", "https://attacker.example/oauth/callback", "person@gmail.com",
	); err == nil {
		t.Fatal("non-loopback OAuth redirect was accepted")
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

func TestLoadConfigMergesFileAndEnvironmentWithoutAllowingEndpointOverrides(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("OPENMAILX_GMAIL_CLIENT_ID", "")
	t.Setenv("OPENMAILX_GMAIL_CLIENT_SECRET", "")
	t.Setenv("OPENMAILX_MICROSOFT_CLIENT_ID", "")
	t.Setenv("OPENMAILX_MICROSOFT_CLIENT_SECRET", "")
	t.Setenv("OPENMAILX_MICROSOFT_TENANT", "")
	raw := []byte(`{
		"gmail":{"clientId":"file-gmail","clientSecret":"file-gmail-secret"},
		"microsoft":{"clientId":"file-microsoft","tenant":"contoso.onmicrosoft.com"}
	}`)
	requireTestNoError(t, os.WriteFile(filepath.Join(dataDir, configFilename), raw, 0o600))
	t.Setenv("OPENMAILX_MICROSOFT_CLIENT_ID", "env-microsoft")

	config, err := LoadConfig(dataDir)
	requireTestNoError(t, err)
	if config.Gmail.ClientID != "file-gmail" ||
		config.Gmail.ClientSecret != "file-gmail-secret" ||
		config.Microsoft.ClientID != "env-microsoft" ||
		config.Microsoft.Tenant != "contoso.onmicrosoft.com" {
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
