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
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/model"
)

var oauthTestClockMu sync.Mutex

const (
	oauthTestClientID      = "openmailx-desktop-test"
	oauthTestClientSecret  = "installed-client-test-secret"
	oauthTestSigningKeyID  = "oauth-test-key"
	oauthTestRedirectURI   = "http://localhost:8787/oauth/callback"
	oauthTestRefreshToken  = "offline-refresh-token-1"
	oauthTestRefreshToken2 = "offline-refresh-token-2"
)

func advanceOAuthTestClock(current *time.Time, delta time.Duration) {
	oauthTestClockMu.Lock()
	defer oauthTestClockMu.Unlock()
	*current = current.Add(delta)
}

func TestGmailOAuthConnectSyncSendRefreshAndReconnect(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	currentNow := testEpoch
	tokenServer := newTestOAuthTokenServer(t, &currentNow)
	defer tokenServer.Close()

	app := newTestService(t, false)
	app.clock = func() time.Time {
		oauthTestClockMu.Lock()
		defer oauthTestClockMu.Unlock()
		return currentNow
	}
	app.mailBackend = fixture.backend
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Gmail: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID, ClientSecret: oauthTestClientSecret,
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: tokenServer.URL() + "/authorize",
				TokenURL:         tokenServer.URL() + "/token",
				JWKSURL:          tokenServer.URL() + "/keys",
				IMAPHost:         fixture.imapHost, IMAPPort: fixture.imapPort, IMAPSecurity: mailclient.SecuritySTARTTLS,
				SMTPHost: fixture.smtpHost, SMTPPort: fixture.smtpPort, SMTPSecurity: mailclient.SecuritySTARTTLS,
			},
		},
		Clock: func() time.Time {
			oauthTestClockMu.Lock()
			defer oauthTestClockMu.Unlock()
			return currentNow
		},
	})
	user := app.UserPrincipal()

	start, err := app.StartMailOAuth(t.Context(), user, mailoauth.Gmail, "", OAuthAccountInput{
		Accent: "#2563d9", SyncIntervalMinutes: 17, SyncMessageLimit: 1250,
	}, oauthTestRedirectURI)
	requireNoError(t, err)
	authorization, err := url.Parse(start.AuthorizationURL)
	requireNoError(t, err)
	query := authorization.Query()
	if query.Get("state") != start.FlowID || query.Get("code_challenge_method") != "S256" {
		t.Fatalf("unexpected OAuth authorization URL: %s", start.AuthorizationURL)
	}
	tokenServer.prepare(query.Get("nonce"), query.Get("code_challenge"), tokenServer.currentSubject())

	if err := app.CompleteMailOAuth(t.Context(), start.FlowID, "oauth-authorization-code", ""); err != nil {
		t.Fatalf("complete Gmail OAuth: %v", err)
	}
	status, err := app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireNoError(t, err)
	if status.Status != "completed" || status.AccountID == "" {
		t.Fatalf("OAuth flow status = %+v", status)
	}
	if err := app.CompleteMailOAuth(t.Context(), start.FlowID, "oauth-authorization-code", ""); err == nil {
		t.Fatal("OAuth callback state was accepted twice")
	}

	account, err := app.accountByID(t.Context(), status.AccountID)
	requireNoError(t, err)
	if account.Provider != mailoauth.Gmail ||
		account.Email != "hello@example.test" ||
		account.Name != "OAuth Protocol Mail" {
		t.Fatalf("unexpected OAuth account: %+v", account)
	}
	connection, err := app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.AuthType != authTypeOAuth2 ||
		connection.OAuthProvider != mailoauth.Gmail ||
		connection.OAuthExpiresAt == nil ||
		connection.SyncIntervalMinutes != 17 ||
		connection.SyncMessageLimit != 1250 ||
		!connection.Enabled {
		t.Fatalf("unexpected OAuth connection: %+v", connection)
	}
	safeJSON, err := json.Marshal(connection)
	requireNoError(t, err)
	if bytes.Contains(safeJSON, []byte(testOAuthAccessToken)) ||
		bytes.Contains(safeJSON, []byte(oauthTestRefreshToken)) {
		t.Fatalf("connection response leaked OAuth tokens: %s", safeJSON)
	}
	var sealed []byte
	if err := app.store.DB().QueryRowContext(t.Context(),
		"SELECT credential_cipher FROM account_connections WHERE account_id = ?", account.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(testOAuthAccessToken)) ||
		bytes.Contains(sealed, []byte(oauthTestRefreshToken)) {
		t.Fatal("encrypted credential envelope contains plaintext OAuth tokens")
	}

	app.syncAccountByID(t.Context(), account.ID, true)
	threads, err := app.ListThreads(t.Context(), user, ThreadListInput{AccountID: account.ID, Limit: 20})
	requireNoError(t, err)
	if len(threads.Items) != 1 {
		t.Fatalf("OAuth-synced threads = %d, want 1", len(threads.Items))
	}
	item, err := app.Send(t.Context(), user, SendInput{
		AccountID: account.ID,
		To:        []model.Participant{{Address: "maya@example.test"}},
		Subject:   "OAuth SMTP", Body: "Delivered with Gmail XOAUTH2", IdempotencyKey: "oauth-send",
	})
	requireNoError(t, err)
	app.processOutbox(t.Context())
	delivered, _, err := app.loadOutboxItem(t.Context(), item.ID)
	requireNoError(t, err)
	if delivered.Status != "sent" {
		t.Fatalf("OAuth outbox status = %q, error = %q", delivered.Status, delivered.Error)
	}

	credentials, err := app.openConnectionCredentials(t.Context(), account.ID)
	requireNoError(t, err)
	credentials.OAuth.ExpiresAt = currentNow.Add(time.Minute)
	sealed, err = app.sealCredentials(credentials)
	requireNoError(t, err)
	if _, err := app.store.DB().ExecContext(t.Context(), `UPDATE account_connections
		SET credential_cipher = ?, oauth_expires_at = ? WHERE account_id = ?`,
		sealed, formatTime(credentials.OAuth.ExpiresAt), account.ID); err != nil {
		t.Fatal(err)
	}
	advanceOAuthTestClock(&currentNow, 30*time.Second)
	_, _, refreshed, err := app.connectionRuntime(t.Context(), account.ID)
	requireNoError(t, err)
	if refreshed.OAuth == nil || refreshed.OAuth.AccessToken != testRefreshedOAuthAccessToken {
		t.Fatalf("connection runtime did not refresh OAuth token: %+v", refreshed.OAuth)
	}
	if tokenServer.refreshCount() != 1 {
		t.Fatalf("refresh requests = %d, want 1", tokenServer.refreshCount())
	}
	app.syncAccountByID(t.Context(), account.ID, true)
	if synced, syncErr := app.accountConnection(t.Context(), account.ID); syncErr != nil {
		t.Fatal(syncErr)
	} else if synced.LastSyncError != "" {
		t.Fatalf("sync with refreshed OAuth token failed: %s", synced.LastSyncError)
	}

	tokenServer.prepare("", "", "different-subject")
	wrongStart, err := app.StartMailOAuth(t.Context(), user, mailoauth.Gmail, account.ID, OAuthAccountInput{}, oauthTestRedirectURI)
	requireNoError(t, err)
	wrongAuthorization, err := url.Parse(wrongStart.AuthorizationURL)
	requireNoError(t, err)
	tokenServer.prepare(
		wrongAuthorization.Query().Get("nonce"),
		wrongAuthorization.Query().Get("code_challenge"),
		"different-subject",
	)
	err = app.CompleteMailOAuth(t.Context(), wrongStart.FlowID, "oauth-authorization-code", "")
	requireErrorCode(t, err, "OAUTH_ACCOUNT_MISMATCH")
	unchanged, err := app.openConnectionCredentials(t.Context(), account.ID)
	requireNoError(t, err)
	if unchanged.OAuth.Subject != "oauth-subject-1" {
		t.Fatalf("wrong account replaced OAuth subject: %+v", unchanged.OAuth)
	}

	sameStart, err := app.StartMailOAuth(t.Context(), user, mailoauth.Gmail, account.ID, OAuthAccountInput{}, oauthTestRedirectURI)
	requireNoError(t, err)
	sameAuthorization, err := url.Parse(sameStart.AuthorizationURL)
	requireNoError(t, err)
	tokenServer.prepare(
		sameAuthorization.Query().Get("nonce"),
		sameAuthorization.Query().Get("code_challenge"),
		"oauth-subject-1",
	)
	requireNoError(t, app.CompleteMailOAuth(t.Context(), sameStart.FlowID, "oauth-authorization-code", ""))
	reconnected, err := app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if !reconnected.Enabled || reconnected.LastSyncError != "" || reconnected.AuthType != authTypeOAuth2 {
		t.Fatalf("reauthorized OAuth connection = %+v", reconnected)
	}

	credentials, err = app.openConnectionCredentials(t.Context(), account.ID)
	requireNoError(t, err)
	credentials.OAuth.ExpiresAt = currentNow.Add(time.Minute)
	sealed, err = app.sealCredentials(credentials)
	requireNoError(t, err)
	if _, err := app.store.DB().ExecContext(t.Context(), `UPDATE account_connections
		SET credential_cipher = ?, oauth_expires_at = ? WHERE account_id = ?`,
		sealed, formatTime(credentials.OAuth.ExpiresAt), account.ID); err != nil {
		t.Fatal(err)
	}
	tokenServer.setRefreshFailure("server_error")
	_, _, _, err = app.connectionRuntime(t.Context(), account.ID)
	requireErrorCode(t, err, "OAUTH_REFRESH_FAILED")
	stillConnected, err := app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if !stillConnected.Enabled || stillConnected.LastSyncError != "" {
		t.Fatalf("transient refresh failure disabled the connection: %+v", stillConnected)
	}
}

func TestOAuthRequestAddsOnlySelectedExternalScopes(t *testing.T) {
	tokenServer := newTestOAuthTokenServer(t, nil)
	defer tokenServer.Close()
	app := newTestService(t, false)
	app.mailOAuth = mailoauth.New(mailoauth.Config{Gmail: mailoauth.ProviderConfig{
		ClientID: oauthTestClientID, ClientSecret: oauthTestClientSecret,
		Endpoints: mailoauth.ProviderEndpoints{AuthorizationURL: tokenServer.URL() + "/authorize", TokenURL: tokenServer.URL() + "/token"},
	}})
	yes, no := true, false
	start, err := app.StartMailOAuth(t.Context(), app.UserPrincipal(), mailoauth.Gmail, "", OAuthAccountInput{
		Name: "Selected sync", SyncCalendar: &yes, SyncContacts: &no,
	}, oauthTestRedirectURI)
	requireNoError(t, err)
	authorization, err := url.Parse(start.AuthorizationURL)
	requireNoError(t, err)
	scope := authorization.Query().Get("scope")
	if !strings.Contains(scope, "calendar.readonly") || strings.Contains(scope, "contacts.readonly") {
		t.Fatalf("OAuth scope did not follow sync selections: %q", scope)
	}
	flow := app.oauthFlows[start.FlowID]
	if flow == nil || !flow.SyncCalendar || flow.SyncContacts {
		t.Fatalf("OAuth flow sync selections = %+v", flow)
	}
}

func TestOAuthIdentityNameSanitizesProviderClaims(t *testing.T) {
	if got := oauthIdentityName(mailoauth.Identity{Name: "\n  OAuth\tMail  \x00"}, mailoauth.Gmail); got != "OAuth Mail" {
		t.Fatalf("sanitized provider display name = %q", got)
	}
	longName := strings.Repeat("名", 130)
	if got := oauthIdentityName(mailoauth.Identity{Name: longName}, mailoauth.Gmail); len([]rune(got)) != 120 {
		t.Fatalf("provider display name length = %d, want 120", len([]rune(got)))
	}
	if got := oauthIdentityName(mailoauth.Identity{Email: "person@example.test"}, mailoauth.Microsoft); got != "person@example.test" {
		t.Fatalf("provider display name fallback = %q", got)
	}
}

func TestMicrosoftOAuthConnectSyncSendAndRefresh(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	currentNow := testEpoch
	tokenServer := newTestOAuthTokenServer(t, &currentNow)
	tokenServer.configureMicrosoft()
	tokenServer.setRedirectURI(oauthTestRedirectURI)
	defer tokenServer.Close()

	app := newTestService(t, false)
	app.clock = func() time.Time {
		oauthTestClockMu.Lock()
		defer oauthTestClockMu.Unlock()
		return currentNow
	}
	app.mailBackend = fixture.backend
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID,
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: tokenServer.URL() + "/authorize",
				DeviceCodeURL:    tokenServer.URL() + "/devicecode",
				TokenURL:         tokenServer.URL() + "/token",
				JWKSURL:          tokenServer.URL() + "/keys",
				IMAPHost:         fixture.imapHost, IMAPPort: fixture.imapPort, IMAPSecurity: mailclient.SecuritySTARTTLS,
				SMTPHost: fixture.smtpHost, SMTPPort: fixture.smtpPort, SMTPSecurity: mailclient.SecuritySTARTTLS,
			},
		},
		Clock: func() time.Time {
			oauthTestClockMu.Lock()
			defer oauthTestClockMu.Unlock()
			return currentNow
		},
	})
	user := app.UserPrincipal()

	start, err := app.StartMailOAuth(t.Context(), user, mailoauth.Microsoft, "", OAuthAccountInput{
		Name: "Outlook Protocol Mail", Email: "hello@example.test", Accent: "#2563d9",
	}, oauthTestRedirectURI)
	requireNoError(t, err)
	authorization, err := url.Parse(start.AuthorizationURL)
	requireNoError(t, err)
	query := authorization.Query()
	if query.Get("state") != start.FlowID ||
		query.Get("code_challenge_method") != "S256" ||
		query.Get("code_challenge") == "" ||
		query.Get("nonce") == "" ||
		start.UserCode != "" ||
		start.ManualAuthorizationCode {
		t.Fatalf("unexpected Microsoft OAuth authorization URL: %s", start.AuthorizationURL)
	}
	tokenServer.prepare(query.Get("nonce"), query.Get("code_challenge"), tokenServer.currentSubject())

	requireNoError(t, app.CompleteMailOAuth(t.Context(), start.FlowID, "oauth-authorization-code", ""))
	status, err := app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireNoError(t, err)
	if status.Status != "completed" || status.AccountID == "" {
		t.Fatalf("Microsoft OAuth flow status = %+v", status)
	}

	account, err := app.accountByID(t.Context(), status.AccountID)
	requireNoError(t, err)
	if account.Provider != mailoauth.Microsoft || account.Email != "hello@example.test" {
		t.Fatalf("unexpected Microsoft OAuth account: %+v", account)
	}
	connection, err := app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.AuthType != authTypeOAuth2 ||
		connection.OAuthProvider != mailoauth.Microsoft ||
		connection.IMAPHost != fixture.imapHost ||
		connection.SMTPHost != fixture.smtpHost ||
		connection.OAuthExpiresAt == nil ||
		!connection.Enabled {
		t.Fatalf("unexpected Microsoft OAuth connection: %+v", connection)
	}

	app.syncAccountByID(t.Context(), account.ID, true)
	threads, err := app.ListThreads(t.Context(), user, ThreadListInput{AccountID: account.ID, Limit: 20})
	requireNoError(t, err)
	if len(threads.Items) != 1 {
		t.Fatalf("Microsoft OAuth-synced threads = %d, want 1", len(threads.Items))
	}
	item, err := app.Send(t.Context(), user, SendInput{
		AccountID: account.ID,
		To:        []model.Participant{{Address: "maya@example.test"}},
		Subject:   "Microsoft OAuth SMTP", Body: "Delivered with Microsoft XOAUTH2",
		IdempotencyKey: "microsoft-oauth-send",
	})
	requireNoError(t, err)
	app.processOutbox(t.Context())
	delivered, _, err := app.loadOutboxItem(t.Context(), item.ID)
	requireNoError(t, err)
	if delivered.Status != "sent" {
		t.Fatalf("Microsoft OAuth outbox status = %q, error = %q", delivered.Status, delivered.Error)
	}

	credentials, err := app.openConnectionCredentials(t.Context(), account.ID)
	requireNoError(t, err)
	credentials.OAuth.ExpiresAt = currentNow.Add(time.Minute)
	sealed, err := app.sealCredentials(credentials)
	requireNoError(t, err)
	if _, err := app.store.DB().ExecContext(t.Context(), `UPDATE account_connections
		SET credential_cipher = ?, oauth_expires_at = ? WHERE account_id = ?`,
		sealed, formatTime(credentials.OAuth.ExpiresAt), account.ID); err != nil {
		t.Fatal(err)
	}
	advanceOAuthTestClock(&currentNow, 30*time.Second)
	_, _, refreshed, err := app.connectionRuntime(t.Context(), account.ID)
	requireNoError(t, err)
	if refreshed.OAuth == nil || refreshed.OAuth.AccessToken != testRefreshedOAuthAccessToken {
		t.Fatalf("Microsoft connection did not refresh OAuth token: %+v", refreshed.OAuth)
	}
	if tokenServer.refreshCount() != 1 {
		t.Fatalf("Microsoft refresh requests = %d, want 1", tokenServer.refreshCount())
	}
}

func TestMicrosoftDeviceOAuthCreatesEncryptedAccountAndHonorsPolling(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	currentNow := testEpoch
	tokenServer := newTestOAuthTokenServer(t, &currentNow)
	tokenServer.configureMicrosoft()
	defer tokenServer.Close()

	app := newTestService(t, false)
	app.clock = func() time.Time {
		oauthTestClockMu.Lock()
		defer oauthTestClockMu.Unlock()
		return currentNow
	}
	app.mailBackend = fixture.backend
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID,
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: tokenServer.URL() + "/authorize",
				DeviceCodeURL:    tokenServer.URL() + "/devicecode",
				TokenURL:         tokenServer.URL() + "/token",
				JWKSURL:          tokenServer.URL() + "/keys",
				IMAPHost:         fixture.imapHost, IMAPPort: fixture.imapPort, IMAPSecurity: mailclient.SecuritySTARTTLS,
				SMTPHost: fixture.smtpHost, SMTPPort: fixture.smtpPort, SMTPSecurity: mailclient.SecuritySTARTTLS,
			},
		},
		Clock: func() time.Time {
			oauthTestClockMu.Lock()
			defer oauthTestClockMu.Unlock()
			return currentNow
		},
	})
	user := app.UserPrincipal()

	start, err := app.StartMailOAuthDevice(
		t.Context(), user, mailoauth.Microsoft, "", OAuthAccountInput{
			Name: "Device Flow Mail", Email: "hello@example.test", Accent: "#2563d9",
		},
	)
	requireNoError(t, err)
	if start.UserCode != "ABCD-EFGH" ||
		start.PollIntervalSeconds != 5 ||
		start.AuthorizationURL != "https://microsoft.com/devicelogin" ||
		start.FlowID == "" {
		t.Fatalf("unexpected Microsoft device authorization start: %+v", start)
	}
	_, err = app.CompleteMailOAuthAuthorizationCode(
		t.Context(), user, start.FlowID, CompleteOAuthAuthorizationCodeInput{Code: "manual-code"},
	)
	requireErrorCode(t, err, "OAUTH_STATE_INVALID")
	requireErrorCode(
		t,
		app.CompleteMailOAuth(t.Context(), start.FlowID, "unexpected-callback-code", ""),
		"OAUTH_STATE_INVALID",
	)

	status, err := app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireNoError(t, err)
	if status.Status != "pending" || status.PollIntervalSeconds != 5 {
		t.Fatalf("initial device flow status = %+v", status)
	}
	flow := app.oauthFlows[start.FlowID]
	if flow == nil || flow.AuthorizationMode != oauthModeDeviceCode || flow.InProgress {
		t.Fatalf("device flow state = %+v", flow)
	}

	advanceOAuthTestClock(&currentNow, 5*time.Second)
	status, err = app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireNoError(t, err)
	if status.Status != "pending" || status.PollIntervalSeconds != 5 {
		t.Fatalf("authorization_pending status = %+v", status)
	}
	if got := tokenServer.devicePollCount(); got != 1 {
		t.Fatalf("device polls after first check = %d, want 1", got)
	}

	advanceOAuthTestClock(&currentNow, 5*time.Second)
	status, err = app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireNoError(t, err)
	if status.Status != "pending" || status.PollIntervalSeconds != 10 {
		t.Fatalf("slow_down status = %+v", status)
	}
	if got := tokenServer.devicePollCount(); got != 2 {
		t.Fatalf("device polls after slow_down = %d, want 2", got)
	}

	advanceOAuthTestClock(&currentNow, 10*time.Second)
	status, err = app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireNoError(t, err)
	if status.Status != "completed" || status.AccountID == "" || status.PollIntervalSeconds != 0 {
		t.Fatalf("completed device flow status = %+v", status)
	}
	account, err := app.accountByID(t.Context(), status.AccountID)
	requireNoError(t, err)
	if account.Provider != mailoauth.Microsoft ||
		account.Name != "Device Flow Mail" ||
		account.Email != "hello@example.test" {
		t.Fatalf("device OAuth account = %+v", account)
	}
	connection, err := app.accountConnection(t.Context(), account.ID)
	requireNoError(t, err)
	if connection.AuthType != authTypeOAuth2 ||
		connection.OAuthProvider != mailoauth.Microsoft ||
		!connection.Enabled {
		t.Fatalf("device OAuth connection = %+v", connection)
	}
	var sealed []byte
	if err := app.store.DB().QueryRowContext(
		t.Context(),
		"SELECT credential_cipher FROM account_connections WHERE account_id = ?",
		account.ID,
	).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(testOAuthAccessToken)) ||
		bytes.Contains(sealed, []byte(oauthTestRefreshToken)) {
		t.Fatal("device-flow credential envelope contains plaintext OAuth tokens")
	}
	history, _, unsubscribe := app.Events().Subscribe(ownerID(user), 0)
	defer unsubscribe()
	var completion *Event
	for index := range history {
		event := &history[index]
		if event.Type != "oauth.flow" {
			continue
		}
		payload, ok := event.Data.(map[string]string)
		if ok && payload["flowId"] == start.FlowID && payload["status"] == "completed" {
			completion = event
			break
		}
	}
	if completion == nil {
		t.Fatal("device-flow completion was not published as an oauth.flow event")
	}
	encoded, err := json.Marshal(completion.Data)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte(testOAuthAccessToken)) ||
		bytes.Contains(encoded, []byte(oauthTestRefreshToken)) ||
		bytes.Contains(encoded, []byte("microsoft-device-code")) {
		t.Fatalf("OAuth event leaked transient or credential data: %s", encoded)
	}
}

func TestStartingNewOAuthFlowCancelsPreviousPendingFlowForSameUser(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	currentNow := testEpoch
	tokenServer := newTestOAuthTokenServer(t, &currentNow)
	tokenServer.configureMicrosoft()
	defer tokenServer.Close()

	app := newTestService(t, false)
	app.clock = func() time.Time {
		oauthTestClockMu.Lock()
		defer oauthTestClockMu.Unlock()
		return currentNow
	}
	app.mailBackend = fixture.backend
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID,
			Endpoints: mailoauth.ProviderEndpoints{
				DeviceCodeURL: tokenServer.URL() + "/devicecode",
				TokenURL:      tokenServer.URL() + "/token",
				JWKSURL:       tokenServer.URL() + "/keys",
			},
		},
		Clock: func() time.Time {
			oauthTestClockMu.Lock()
			defer oauthTestClockMu.Unlock()
			return currentNow
		},
	})
	user := app.UserPrincipal()

	first, err := app.StartMailOAuthDevice(
		t.Context(), user, mailoauth.Microsoft, "",
		OAuthAccountInput{Email: "a@example.test", Accent: "#2563d9"},
	)
	requireNoError(t, err)
	if first.UserCode == "" || first.FlowID == "" {
		t.Fatalf("first device flow start = %+v", first)
	}

	second, err := app.StartMailOAuthDevice(
		t.Context(), user, mailoauth.Microsoft, "",
		OAuthAccountInput{Email: "b@example.test", Accent: "#2563d9"},
	)
	requireNoError(t, err)
	if second.UserCode == "" || second.FlowID == "" || second.FlowID == first.FlowID {
		t.Fatalf("second device flow start = %+v", second)
	}
	app.oauthMu.Lock()
	_, firstExists := app.oauthFlows[first.FlowID]
	_, secondExists := app.oauthFlows[second.FlowID]
	app.oauthMu.Unlock()
	if firstExists || !secondExists {
		t.Fatalf("pending flows after replacement: first=%v second=%v", firstExists, secondExists)
	}
	_, err = app.GetMailOAuthStatus(t.Context(), user, first.FlowID)
	requireErrorCode(t, err, "NOT_FOUND")

	other := model.Principal{Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleAdmin}
	otherStart, err := app.StartMailOAuthDevice(
		t.Context(), other, mailoauth.Microsoft, "",
		OAuthAccountInput{Email: "other@example.test", Accent: "#2563d9"},
	)
	requireNoError(t, err)
	app.oauthMu.Lock()
	_, secondStillExists := app.oauthFlows[second.FlowID]
	_, otherExists := app.oauthFlows[otherStart.FlowID]
	app.oauthMu.Unlock()
	if !secondStillExists || !otherExists {
		t.Fatalf("flows across users: second=%v other=%v", secondStillExists, otherExists)
	}
}

func TestNewOAuthFlowWaitsForCompletingAuthorization(t *testing.T) {
	app := newTestService(t, false)
	user := app.UserPrincipal()
	app.oauthMu.Lock()
	app.oauthFlows["completing-flow"] = &mailOAuthFlow{
		ID: "completing-flow", OwnerID: ownerID(user), Provider: mailoauth.Microsoft,
		Status: "pending", InProgress: true, Completing: true,
		ExpiresAt: app.clock().Add(time.Minute),
	}
	app.oauthMu.Unlock()

	_, err := app.StartMailOAuthDevice(
		t.Context(), user, mailoauth.Microsoft, "",
		OAuthAccountInput{Email: "person@outlook.com", Accent: "#2563d9"},
	)
	requireErrorCode(t, err, "OAUTH_FLOW_IN_PROGRESS")
	app.oauthMu.Lock()
	flow := app.oauthFlows["completing-flow"]
	count := len(app.oauthFlows)
	app.oauthMu.Unlock()
	if flow == nil || flow.Status != "pending" || count != 1 {
		t.Fatalf("completing flow was disturbed: %+v (count %d)", flow, count)
	}
}

func TestOAuthDevicePollerPublishesTerminalStateWithoutStatusRequest(t *testing.T) {
	app := newTestService(t, false)
	now := app.clock()
	user := app.UserPrincipal()
	flowID := "device-worker-flow"
	app.oauthFlows[flowID] = &mailOAuthFlow{
		ID: flowID, OwnerID: ownerID(user), Provider: mailoauth.Microsoft,
		AuthorizationMode: oauthModeDeviceCode, DeviceCode: "device-code",
		ExpiresAt: now.Add(oauthFlowLifetime), Status: "pending",
		DeviceInterval: 5 * time.Second, NextDevicePoll: now,
	}
	_, events, unsubscribe := app.Events().Subscribe(ownerID(user), 0)
	defer unsubscribe()

	app.startOAuthDevicePoller(flowID)
	select {
	case event := <-events:
		payload, ok := event.Data.(map[string]string)
		if event.Type != "oauth.flow" ||
			!ok ||
			payload["flowId"] != flowID ||
			payload["status"] != "failed" ||
			payload["errorCode"] != "OAUTH_NOT_CONFIGURED" {
			t.Fatalf("background OAuth event = %+v", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("background OAuth poller did not publish a terminal state")
	}
}

func TestServiceCloseCancelsInFlightOAuthDevicePoll(t *testing.T) {
	requestStarted := make(chan struct{})
	releaseRequest := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(requestStarted)
		select {
		case <-r.Context().Done():
			return
		case <-releaseRequest:
			http.Error(w, `{"error":"authorization_pending"}`, http.StatusBadRequest)
		}
	}))
	defer provider.Close()

	app := newTestService(t, false)
	user := app.UserPrincipal()
	flowID := "in-flight-device-poll"
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID,
			Endpoints: mailoauth.ProviderEndpoints{
				TokenURL: provider.URL,
			},
		},
	})
	app.oauthFlows[flowID] = &mailOAuthFlow{
		ID: flowID, OwnerID: ownerID(user), Provider: mailoauth.Microsoft,
		AuthorizationMode: oauthModeDeviceCode, DeviceCode: "device-code",
		ExpiresAt: app.clock().Add(oauthFlowLifetime), Status: "pending",
		DeviceInterval: 5 * time.Second, NextDevicePoll: app.clock(),
	}
	app.startOAuthDevicePoller(flowID)
	select {
	case <-requestStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("OAuth device poller did not start its provider request")
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err := app.CloseContext(ctx)
	close(releaseRequest)
	if err != nil {
		t.Fatalf("CloseContext() error = %v, want canceled in-flight poll", err)
	}
}

func TestOAuthDeviceErrorMapsInvalidGrantToExpiredState(t *testing.T) {
	err := oauthDeviceError(
		&mailoauth.Error{Code: "invalid_grant", Provider: mailoauth.Microsoft},
		mailoauth.Microsoft,
	)
	requireErrorCode(t, err, "OAUTH_STATE_INVALID")
}

func TestOAuthProviderErrorsIdentifyConfigurationConsentIdentityAndAvailability(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		mapper func(error, string) error
		want   string
	}{
		{
			name: "provider-specific public-client rejection",
			err: &mailoauth.Error{
				Code: "invalid_client", ProviderCode: "AADSTS7000218", Provider: mailoauth.Microsoft,
			},
			mapper: oauthExchangeError,
			want:   "OAUTH_CLIENT_CONFIGURATION",
		},
		{
			name: "consent required",
			err: &mailoauth.Error{
				Code: "invalid_grant", ProviderCode: "AADSTS65001", Provider: mailoauth.Microsoft,
			},
			mapper: oauthDeviceError,
			want:   "OAUTH_CONSENT_REQUIRED",
		},
		{
			name:   "identity verification",
			err:    &mailoauth.Error{Code: "invalid_token", Provider: mailoauth.Microsoft},
			mapper: oauthExchangeError,
			want:   "OAUTH_IDENTITY_FAILED",
		},
		{
			name:   "incomplete reusable credentials",
			err:    &mailoauth.Error{Code: "refresh_token_missing", Provider: mailoauth.Microsoft},
			mapper: oauthExchangeError,
			want:   "OAUTH_TOKEN_RESPONSE_INVALID",
		},
		{
			name:   "device start response failure",
			err:    &mailoauth.Error{Code: "invalid_response", Provider: mailoauth.Microsoft},
			mapper: oauthDeviceStartError,
			want:   "OAUTH_START_FAILED",
		},
		{
			name:   "network failure",
			err:    errors.New("provider connection failed"),
			mapper: oauthExchangeError,
			want:   "OAUTH_PROVIDER_UNAVAILABLE",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requireErrorCode(t, test.mapper(test.err, mailoauth.Microsoft), test.want)
		})
	}
}

func TestMicrosoftDevicePollingStartsAfterDeviceCodeResponse(t *testing.T) {
	currentNow := testEpoch
	var pollRequests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/devicecode":
			advanceOAuthTestClock(&currentNow, 4*time.Second)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":      "device-code",
				"user_code":        "ABCD-EFGH",
				"verification_uri": "https://microsoft.com/devicelogin",
				"expires_in":       900,
				"interval":         5,
			})
		case "/token":
			pollRequests++
			http.Error(w, `{"error":"authorization_pending"}`, http.StatusBadRequest)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	app := newTestService(t, false)
	app.clock = func() time.Time {
		oauthTestClockMu.Lock()
		defer oauthTestClockMu.Unlock()
		return currentNow
	}
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID,
			Endpoints: mailoauth.ProviderEndpoints{
				DeviceCodeURL: server.URL + "/devicecode",
				TokenURL:      server.URL + "/token",
			},
		},
		Clock: func() time.Time {
			oauthTestClockMu.Lock()
			defer oauthTestClockMu.Unlock()
			return currentNow
		},
	})
	user := app.UserPrincipal()
	start, err := app.StartMailOAuthDevice(
		t.Context(), user, mailoauth.Microsoft, "", OAuthAccountInput{
			Name: "Device Timing", Email: "timing@example.test", Accent: "#2563d9",
		},
	)
	requireNoError(t, err)
	if !start.ExpiresAt.Equal(currentNow.Add(oauthFlowLifetime)) {
		t.Fatalf("device flow expiry = %v, want %v", start.ExpiresAt, currentNow.Add(oauthFlowLifetime))
	}

	status, err := app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireNoError(t, err)
	if status.PollIntervalSeconds != 5 {
		t.Fatalf("initial poll delay = %d seconds, want 5", status.PollIntervalSeconds)
	}
	advanceOAuthTestClock(&currentNow, time.Second)
	status, err = app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireNoError(t, err)
	if status.PollIntervalSeconds != 4 || pollRequests != 0 {
		t.Fatalf("early status = %+v, token polls = %d", status, pollRequests)
	}
}

func TestOAuthFlowRejectsDeniedAuthorizationAndWrongOwner(t *testing.T) {
	tokenServer := newTestOAuthTokenServer(t, nil)
	defer tokenServer.Close()
	app := newTestService(t, false)
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Gmail: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID, ClientSecret: oauthTestClientSecret,
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: tokenServer.URL() + "/authorize",
				TokenURL:         tokenServer.URL() + "/token",
			},
		},
	})
	user := app.UserPrincipal()
	start, err := app.StartMailOAuth(t.Context(), user, mailoauth.Gmail, "", OAuthAccountInput{
		Name: "Denied", Email: "person@gmail.com",
	}, oauthTestRedirectURI)
	requireNoError(t, err)
	err = app.CompleteMailOAuth(t.Context(), start.FlowID, "", "access_denied")
	requireErrorCode(t, err, "OAUTH_DENIED")
	status, err := app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireNoError(t, err)
	if status.Status != "failed" || status.ErrorCode != "OAUTH_DENIED" {
		t.Fatalf("denied OAuth status = %+v", status)
	}

	other := model.Principal{Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleAdmin}
	if _, err := app.GetMailOAuthStatus(t.Context(), other, start.FlowID); err == nil {
		t.Fatal("another workspace user read an OAuth flow")
	}
}

func TestOAuthFlowCanBeCancelledByItsOwner(t *testing.T) {
	tokenServer := newTestOAuthTokenServer(t, nil)
	defer tokenServer.Close()
	app := newTestService(t, false)
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Gmail: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID, ClientSecret: oauthTestClientSecret,
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: tokenServer.URL() + "/authorize",
				TokenURL:         tokenServer.URL() + "/token",
			},
		},
	})
	user := app.UserPrincipal()
	start, err := app.StartMailOAuth(t.Context(), user, mailoauth.Gmail, "", OAuthAccountInput{
		Name: "Cancelled", Email: "person@gmail.com",
	}, oauthTestRedirectURI)
	requireNoError(t, err)

	other := model.Principal{Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleAdmin}
	requireErrorCode(t, app.CancelMailOAuth(t.Context(), other, start.FlowID), "NOT_FOUND")
	requireNoError(t, app.CancelMailOAuth(t.Context(), user, start.FlowID))
	_, err = app.GetMailOAuthStatus(t.Context(), user, start.FlowID)
	requireErrorCode(t, err, "NOT_FOUND")
	requireErrorCode(t, app.CompleteMailOAuth(t.Context(), start.FlowID, "code", ""), "OAUTH_STATE_INVALID")
}

func TestOAuthCancelStopsProviderPollingButNotFinalAccountWrite(t *testing.T) {
	app := newTestService(t, false)
	user := app.UserPrincipal()
	app.oauthFlows["polling"] = &mailOAuthFlow{
		ID: "polling", OwnerID: ownerID(user), Provider: mailoauth.Microsoft,
		AuthorizationMode: oauthModeDeviceCode, Status: "pending", InProgress: true,
	}
	requireNoError(t, app.CancelMailOAuth(t.Context(), user, "polling"))
	if _, exists := app.oauthFlows["polling"]; exists {
		t.Fatal("cancelled provider poll remained active")
	}

	app.oauthFlows["completing"] = &mailOAuthFlow{
		ID: "completing", OwnerID: ownerID(user), Provider: mailoauth.Microsoft,
		AuthorizationMode: oauthModeDeviceCode, Status: "pending",
		InProgress: true, Completing: true,
	}
	requireErrorCode(
		t,
		app.CancelMailOAuth(t.Context(), user, "completing"),
		"OAUTH_FLOW_IN_PROGRESS",
	)
	if flow := app.oauthFlows["completing"]; flow == nil || !flow.Completing {
		t.Fatalf("finalizing OAuth flow was removed: %+v", flow)
	}
}

func TestOAuthWindowCloseCancelsOnlyAnIdlePendingFlow(t *testing.T) {
	app := newTestService(t, false)
	user := app.UserPrincipal()
	app.oauthFlows["closed-window"] = &mailOAuthFlow{
		ID: "closed-window", OwnerID: ownerID(user), Provider: mailoauth.Gmail,
		AuthorizationMode: oauthModeAuthorizationCode, Status: "pending",
	}
	app.oauthFlows["exchanging"] = &mailOAuthFlow{
		ID: "exchanging", OwnerID: ownerID(user), Provider: mailoauth.Gmail,
		AuthorizationMode: oauthModeAuthorizationCode, Status: "pending",
		InProgress: true, Completing: true,
	}

	app.CancelMailOAuthWindow("closed-window")
	app.CancelMailOAuthWindow("exchanging")

	status, err := app.GetMailOAuthStatus(t.Context(), user, "closed-window")
	requireNoError(t, err)
	if status.Status != "cancelled" {
		t.Fatalf("closed-window status = %+v, want cancelled", status)
	}
	requireErrorCode(
		t,
		app.CompleteMailOAuth(t.Context(), "closed-window", "code", ""),
		"OAUTH_STATE_INVALID",
	)
	exchanging := app.oauthFlows["exchanging"]
	if exchanging == nil || exchanging.Status != "pending" || !exchanging.Completing {
		t.Fatalf("in-progress authorization was changed: %+v", exchanging)
	}
}

func TestOAuthCurrentTabFallbackIsOwnerScopedAndSurvivesCallback(t *testing.T) {
	tokenServer := newTestOAuthTokenServer(t, nil)
	defer tokenServer.Close()
	app := newTestService(t, false)
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Gmail: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID, ClientSecret: oauthTestClientSecret,
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: tokenServer.URL() + "/authorize",
				TokenURL:         tokenServer.URL() + "/token",
			},
		},
	})
	user := app.UserPrincipal()
	const returnOrigin = "http://127.0.0.1:5173"
	start, err := app.StartMailOAuth(t.Context(), user, mailoauth.Gmail, "", OAuthAccountInput{
		Name: "Current tab fallback", Email: "person@gmail.com",
	}, oauthTestRedirectURI)
	requireNoError(t, err)
	if app.MailOAuthCallbackReturnOrigin(start.FlowID) != "" {
		t.Fatal("new OAuth flow unexpectedly used the current-tab callback path")
	}
	other := model.Principal{Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleAdmin}
	publicStart, err := app.StartMailOAuth(
		t.Context(), other, mailoauth.Gmail, "", OAuthAccountInput{Name: "Public callback"},
		"https://mail.example.test/oauth/callback",
	)
	requireNoError(t, err)
	// Public HTTPS callback flows also support the current-tab return path so
	// web deployments behind a reverse proxy return to the app origin.
	requireNoError(t, app.MarkMailOAuthCurrentTab(t.Context(), other, publicStart.FlowID, "https://mail.example.test"))
	if got := app.MailOAuthCallbackReturnOrigin(publicStart.FlowID); got != "https://mail.example.test" {
		t.Fatalf("public-callback return origin = %q, want https://mail.example.test", got)
	}

	requireErrorCode(t, app.MarkMailOAuthCurrentTab(t.Context(), other, start.FlowID, returnOrigin), "NOT_FOUND")
	requireNoError(t, app.MarkMailOAuthCurrentTab(t.Context(), user, start.FlowID, returnOrigin))
	if got := app.MailOAuthCallbackReturnOrigin(start.FlowID); got != returnOrigin {
		t.Fatalf("current-tab return origin = %q, want %q", got, returnOrigin)
	}

	requireErrorCode(t, app.CompleteMailOAuth(t.Context(), start.FlowID, "", "access_denied"), "OAUTH_DENIED")
	if got := app.MailOAuthCallbackReturnOrigin(start.FlowID); got != returnOrigin {
		t.Fatalf("finished current-tab OAuth flow lost its return origin: %q", got)
	}
}

func TestMicrosoftManualAuthorizationCodeIsOwnerScopedAndSingleUse(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	currentNow := testEpoch
	tokenServer := newTestOAuthTokenServer(t, &currentNow)
	tokenServer.configureMicrosoft()
	tokenServer.setRedirectURI(mailoauth.ManualAuthorizationCodeRedirectURI)
	defer tokenServer.Close()

	app := newTestService(t, false)
	app.clock = func() time.Time {
		oauthTestClockMu.Lock()
		defer oauthTestClockMu.Unlock()
		return currentNow
	}
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Microsoft: mailoauth.ProviderConfig{
			ClientID: oauthTestClientID,
			Endpoints: mailoauth.ProviderEndpoints{
				AuthorizationURL: tokenServer.URL() + "/authorize",
				TokenURL:         tokenServer.URL() + "/token",
				JWKSURL:          tokenServer.URL() + "/keys",
				IMAPHost:         fixture.imapHost, IMAPPort: fixture.imapPort, IMAPSecurity: mailclient.SecuritySTARTTLS,
				SMTPHost: fixture.smtpHost, SMTPPort: fixture.smtpPort, SMTPSecurity: mailclient.SecuritySTARTTLS,
			},
		},
		Clock: func() time.Time {
			oauthTestClockMu.Lock()
			defer oauthTestClockMu.Unlock()
			return currentNow
		},
	})
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()

	start, err := app.StartMailOAuthManual(
		t.Context(),
		user,
		mailoauth.Microsoft,
		"",
		OAuthAccountInput{Name: "Manual Outlook", Email: "hello@example.test", Accent: "#2563d9"},
		mailoauth.ManualAuthorizationCodeRedirectURI,
	)
	requireNoError(t, err)
	if !start.ManualAuthorizationCode || start.UserCode != "" {
		t.Fatalf("manual Microsoft authorization start = %+v", start)
	}
	authorization, err := url.Parse(start.AuthorizationURL)
	requireNoError(t, err)
	query := authorization.Query()
	if query.Get("redirect_uri") != mailoauth.ManualAuthorizationCodeRedirectURI ||
		query.Get("code_challenge_method") != "S256" ||
		query.Get("code_challenge") == "" ||
		query.Get("nonce") == "" {
		t.Fatalf("unexpected manual Microsoft authorization URL: %s", start.AuthorizationURL)
	}
	tokenServer.prepare(query.Get("nonce"), query.Get("code_challenge"), tokenServer.currentSubject())

	other := model.Principal{Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleAdmin}
	_, err = app.CompleteMailOAuthAuthorizationCode(
		t.Context(),
		other,
		start.FlowID,
		CompleteOAuthAuthorizationCodeInput{Code: "oauth-authorization-code"},
	)
	requireErrorCode(t, err, "NOT_FOUND")

	status, err := app.CompleteMailOAuthAuthorizationCode(
		t.Context(),
		user,
		start.FlowID,
		CompleteOAuthAuthorizationCodeInput{Code: "oauth-authorization-code"},
	)
	requireNoError(t, err)
	if status.Status != "completed" || status.AccountID == "" {
		t.Fatalf("manual Microsoft completion = %+v", status)
	}
	if tokenServer.exchangeCount() != 1 {
		t.Fatalf("manual Microsoft exchanges = %d, want 1", tokenServer.exchangeCount())
	}

	_, err = app.CompleteMailOAuthAuthorizationCode(
		t.Context(),
		user,
		start.FlowID,
		CompleteOAuthAuthorizationCodeInput{Code: "oauth-authorization-code"},
	)
	requireErrorCode(t, err, "OAUTH_STATE_INVALID")
}

func TestGmailManualAuthorizationCodeIsOwnerScopedAndSingleUse(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	currentNow := testEpoch
	tokenServer := newTestOAuthTokenServer(t, &currentNow)
	tokenServer.setRedirectURI(mailoauth.GmailManualAuthorizationCodeRedirectURI)
	defer tokenServer.Close()

	app := newTestService(t, false)
	app.clock = func() time.Time {
		oauthTestClockMu.Lock()
		defer oauthTestClockMu.Unlock()
		return currentNow
	}
	app.mailBackend = fixture.backend
	app.mailOAuth = mailoauth.New(mailoauth.Config{
		Gmail: mailoauth.ProviderConfig{
			ClientID:     oauthTestClientID,
			ClientSecret: oauthTestClientSecret,
			Endpoints: mailoauth.ProviderEndpoints{
				TokenURL: tokenServer.URL() + "/token",
				JWKSURL:  tokenServer.URL() + "/keys",
				IMAPHost: fixture.imapHost, IMAPPort: fixture.imapPort, IMAPSecurity: mailclient.SecuritySTARTTLS,
				SMTPHost: fixture.smtpHost, SMTPPort: fixture.smtpPort, SMTPSecurity: mailclient.SecuritySTARTTLS,
			},
		},
		Clock: func() time.Time {
			oauthTestClockMu.Lock()
			defer oauthTestClockMu.Unlock()
			return currentNow
		},
	})
	user := app.UserPrincipal()

	start, err := app.StartMailOAuthManual(
		t.Context(),
		user,
		mailoauth.Gmail,
		"",
		OAuthAccountInput{
			Name: "Manual Gmail", Email: "person@gmail.com", Accent: "#2563d9",
		},
		mailoauth.GmailManualAuthorizationCodeRedirectURI,
	)
	requireNoError(t, err)
	if !start.ManualAuthorizationCode || start.UserCode != "" || start.PollIntervalSeconds != 0 {
		t.Fatalf("manual Gmail authorization start = %+v", start)
	}
	authorization, err := url.Parse(start.AuthorizationURL)
	requireNoError(t, err)
	query := authorization.Query()
	if authorization.Hostname() != "accounts.google.com" ||
		query.Get("state") != start.FlowID ||
		query.Get("redirect_uri") != mailoauth.GmailManualAuthorizationCodeRedirectURI ||
		query.Get("code_challenge_method") != "S256" ||
		query.Get("code_challenge") == "" ||
		query.Get("nonce") == "" {
		t.Fatalf("unexpected manual Gmail authorization URL: %s", start.AuthorizationURL)
	}

	tokenServer.prepare(query.Get("nonce"), query.Get("code_challenge"), "gmail-subject")
	other := model.Principal{Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleAdmin}
	_, err = app.CompleteMailOAuthAuthorizationCode(
		t.Context(),
		other,
		start.FlowID,
		CompleteOAuthAuthorizationCodeInput{Code: "oauth-authorization-code"},
	)
	requireErrorCode(t, err, "NOT_FOUND")

	status, err := app.CompleteMailOAuthAuthorizationCode(
		t.Context(),
		user,
		start.FlowID,
		CompleteOAuthAuthorizationCodeInput{Code: "oauth-authorization-code"},
	)
	requireNoError(t, err)
	if status.Status != "completed" || status.AccountID == "" {
		t.Fatalf("manual Gmail completion = %+v", status)
	}
	account, err := app.accountByID(t.Context(), status.AccountID)
	requireNoError(t, err)
	if account.Provider != mailoauth.Gmail {
		t.Fatalf("manual Gmail account = %+v", account)
	}
}

type testOAuthTokenServer struct {
	server *httptest.Server
	clock  func() time.Time
	key    *rsa.PrivateKey

	mu                sync.Mutex
	nonce             string
	challenge         string
	subject           string
	exchangeCalls     int
	refreshCalls      int
	devicePolls       int
	refreshFailure    string
	expectedRefreshID string
	clientSecret      string
	issuer            string
	redirectURI       string
}

func newTestOAuthTokenServer(t *testing.T, clock *time.Time) *testOAuthTokenServer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	requireNoError(t, err)
	result := &testOAuthTokenServer{
		subject: "oauth-subject-1", expectedRefreshID: oauthTestRefreshToken,
		clientSecret: oauthTestClientSecret, issuer: "https://accounts.google.com",
		redirectURI: oauthTestRedirectURI,
		key:         key,
		clock: func() time.Time {
			if clock == nil {
				return testEpoch
			}
			oauthTestClockMu.Lock()
			defer oauthTestClockMu.Unlock()
			return *clock
		},
	}
	result.server = httptest.NewServer(http.HandlerFunc(result.handle))
	return result
}

func (s *testOAuthTokenServer) configureMicrosoft() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clientSecret = ""
	s.issuer = "https://login.microsoftonline.com/common/v2.0"
}

func (s *testOAuthTokenServer) URL() string {
	return s.server.URL
}

func (s *testOAuthTokenServer) Close() {
	s.server.Close()
}

func (s *testOAuthTokenServer) prepare(nonce, challenge, subject string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nonce = nonce
	s.challenge = challenge
	s.subject = subject
}

func (s *testOAuthTokenServer) setRedirectURI(redirectURI string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.redirectURI = redirectURI
}

func (s *testOAuthTokenServer) exchangeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exchangeCalls
}

func (s *testOAuthTokenServer) currentSubject() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.subject
}

func (s *testOAuthTokenServer) refreshCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refreshCalls
}

func (s *testOAuthTokenServer) devicePollCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.devicePolls
}

func (s *testOAuthTokenServer) setRefreshFailure(code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshFailure = code
}

func (s *testOAuthTokenServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/keys" {
		jwks, err := serviceTestJSONWebKeySet(s.key, oauthTestSigningKeyID)
		if err != nil {
			http.Error(w, "failed to encode test signing keys", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwks)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, `{"error":"invalid_request"}`, http.StatusBadRequest)
		return
	}
	form := r.PostForm
	s.mu.Lock()
	defer s.mu.Unlock()
	if form.Get("client_id") != oauthTestClientID ||
		(s.clientSecret != "" && form.Get("client_secret") != s.clientSecret) ||
		(s.clientSecret == "" && form.Get("client_secret") != "") {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/devicecode" {
		if !strings.Contains(form.Get("scope"), "IMAP.AccessAsUser.All") ||
			!strings.Contains(form.Get("scope"), "offline_access") {
			http.Error(w, `{"error":"invalid_request"}`, http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code":      "microsoft-device-code",
			"user_code":        "ABCD-EFGH",
			"verification_uri": "https://microsoft.com/devicelogin",
			"expires_in":       900,
			"interval":         5,
			"message":          "Enter the code to sign in",
		})
		return
	}
	switch form.Get("grant_type") {
	case "authorization_code":
		s.exchangeCalls++
		verifier := form.Get("code_verifier")
		sum := sha256.Sum256([]byte(verifier))
		if form.Get("code") != "oauth-authorization-code" ||
			form.Get("redirect_uri") != s.redirectURI ||
			base64.RawURLEncoding.EncodeToString(sum[:]) != s.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		idToken, err := serviceSignedTestIDToken(
			s.key, oauthTestSigningKeyID, s.issuer, oauthTestClientID,
			s.subject, s.nonce, s.clock(),
		)
		if err != nil {
			http.Error(w, "failed to sign test identity token", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  testOAuthAccessToken,
			"refresh_token": s.expectedRefreshID,
			"id_token":      idToken,
			"token_type":    "Bearer",
			"expires_in":    3600,
		})
	case "refresh_token":
		s.refreshCalls++
		if s.refreshFailure != "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": s.refreshFailure})
			return
		}
		if form.Get("refresh_token") != s.expectedRefreshID {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		s.expectedRefreshID = oauthTestRefreshToken2
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  testRefreshedOAuthAccessToken,
			"refresh_token": oauthTestRefreshToken2,
			"token_type":    "Bearer",
			"expires_in":    3600,
		})
	case "urn:ietf:params:oauth:grant-type:device_code":
		s.devicePolls++
		if form.Get("device_code") != "microsoft-device-code" {
			http.Error(w, `{"error":"bad_verification_code"}`, http.StatusBadRequest)
			return
		}
		switch s.devicePolls {
		case 1:
			http.Error(w, `{"error":"authorization_pending"}`, http.StatusBadRequest)
		case 2:
			http.Error(w, `{"error":"slow_down"}`, http.StatusBadRequest)
		default:
			idToken, err := serviceSignedTestIDToken(
				s.key, oauthTestSigningKeyID, s.issuer, oauthTestClientID,
				s.subject, "", s.clock(),
			)
			if err != nil {
				http.Error(w, "failed to sign test identity token", http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  testOAuthAccessToken,
				"refresh_token": s.expectedRefreshID,
				"id_token":      idToken,
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		}
	default:
		http.Error(w, `{"error":"unsupported_grant_type"}`, http.StatusBadRequest)
	}
}

func serviceSignedTestIDToken(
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
		"preferred_username": "hello@example.test", "name": "OAuth Protocol Mail",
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

func serviceTestJSONWebKeySet(key *rsa.PrivateKey, keyID string) ([]byte, error) {
	exponent := big.NewInt(int64(key.PublicKey.E)).Bytes()
	return json.Marshal(map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA",
			"kid": keyID,
			"use": "sig",
			"alg": "RS256",
			"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(exponent),
		}},
	})
}
