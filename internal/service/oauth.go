package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

const (
	authTypePassword = "password"
	authTypeOAuth2   = "oauth2"

	oauthFlowLifetime  = 10 * time.Minute
	oauthRefreshWindow = 2 * time.Minute
	maxOAuthFlows      = 128
)

type OAuthAccountInput struct {
	Name          string `json:"name"`
	Email         string `json:"email"`
	SyncCalendar  *bool  `json:"syncCalendar,omitempty"`
	SyncContacts  *bool  `json:"syncContacts,omitempty"`
	Accent        string `json:"accent,omitempty"`
	ProxyType     string `json:"proxyType,omitempty"`
	ProxyHost     string `json:"proxyHost,omitempty"`
	ProxyPort     int    `json:"proxyPort,omitempty"`
	ProxyUsername string `json:"proxyUsername,omitempty"`
	ProxyPassword string `json:"proxyPassword,omitempty"`
}

type OAuthStartResult struct {
	FlowID           string    `json:"flowId"`
	AuthorizationURL string    `json:"authorizationUrl"`
	ExpiresAt        time.Time `json:"expiresAt"`
}

type OAuthFlowStatus struct {
	FlowID       string `json:"flowId"`
	Status       string `json:"status"`
	AccountID    string `json:"accountId,omitempty"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

type mailOAuthFlow struct {
	ID           string
	OwnerID      string
	AccountID    string
	Provider     string
	Name         string
	Email        string
	Accent       string
	Proxy        *mailclient.ProxyConfig
	RedirectURI  string
	Verifier     string
	Nonce        string
	ExpiresAt    time.Time
	Status       string
	ErrorCode    string
	ErrorText    string
	InProgress   bool
	ReturnOrigin string
	SyncCalendar bool
	SyncContacts bool
}

func isRemoteMailProvider(provider string) bool {
	switch provider {
	case "imap", mailoauth.Gmail, mailoauth.Microsoft:
		return true
	default:
		return false
	}
}

func (s *Service) ListMailOAuthProviders() []mailoauth.ProviderStatus {
	return s.mailOAuth.Statuses()
}

func (s *Service) StartMailOAuth(
	ctx context.Context,
	principal model.Principal,
	providerID, existingAccountID string,
	input OAuthAccountInput,
	redirectURI string,
) (OAuthStartResult, error) {
	if principal.Kind != "user" {
		return OAuthStartResult{}, apperrors.ErrForbidden
	}
	providerID = strings.ToLower(strings.TrimSpace(providerID))
	if providerID != mailoauth.Gmail && providerID != mailoauth.Microsoft {
		return OAuthStartResult{}, invalidField("provider", "Choose Gmail or Microsoft 365 / Outlook.")
	}

	name := strings.TrimSpace(input.Name)
	email := strings.TrimSpace(input.Email)
	accent := strings.TrimSpace(input.Accent)
	accountID := strings.TrimSpace(existingAccountID)
	syncCalendar, syncContacts := false, false
	var existingProxy *mailclient.ProxyConfig
	if accountID != "" {
		if err := s.requireAccount(ctx, principal, accountID); err != nil {
			return OAuthStartResult{}, err
		}
		account, err := s.accountByID(ctx, accountID)
		if err != nil {
			return OAuthStartResult{}, err
		}
		if account.Provider != providerID {
			return OAuthStartResult{}, apperrors.WithDetails(
				apperrors.New(422, "VALIDATION_ERROR", "Reauthorize this account with its original mail provider."),
				map[string]string{"field": "provider"},
			)
		}
		name = firstNonEmpty(name, account.Name)
		email = firstNonEmpty(email, account.Email)
		accent = firstNonEmpty(accent, account.Accent)
		syncCalendar = containsString(account.Capabilities, "calendar")
		syncContacts = containsString(account.Capabilities, "contacts")
		if connection, connectionErr := s.accountConnection(ctx, accountID); connectionErr == nil {
			input.ProxyType = firstNonEmpty(input.ProxyType, connection.ProxyType)
			input.ProxyHost = firstNonEmpty(input.ProxyHost, connection.ProxyHost)
			input.ProxyPort = firstPositive(input.ProxyPort, connection.ProxyPort)
			input.ProxyUsername = firstNonEmpty(input.ProxyUsername, connection.ProxyUsername)
		}
		if credentials, credentialErr := s.openConnectionCredentials(ctx, accountID); credentialErr == nil {
			existingProxy = credentials.Proxy
		}
	}
	if input.SyncCalendar != nil {
		syncCalendar = *input.SyncCalendar
	}
	if input.SyncContacts != nil {
		syncContacts = *input.SyncContacts
	}
	if name != "" && utf8.RuneCountInString(name) > 120 {
		return OAuthStartResult{}, invalidField("name", "Display name is too long.")
	}
	if email != "" {
		parsedAddress, err := mail.ParseAddress(email)
		if err != nil || parsedAddress.Address != email || len(email) > 320 {
			return OAuthStartResult{}, invalidField("email", "Enter a valid email address.")
		}
	}
	if accent == "" {
		accent = "#2563d9"
	}
	if !validColour(accent) {
		return OAuthStartResult{}, invalidField("accent", "Choose a valid accent colour.")
	}
	proxyConfig, err := normalizeProxyConfig(
		input.ProxyType, input.ProxyHost, input.ProxyPort, input.ProxyUsername, input.ProxyPassword, existingProxy,
	)
	if err != nil {
		return OAuthStartResult{}, err
	}

	stateBytes, err := security.RandomBytes(32)
	if err != nil {
		return OAuthStartResult{}, err
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	verifier, _, err := mailoauth.NewPKCE()
	if err != nil {
		return OAuthStartResult{}, err
	}
	nonce, err := mailoauth.NewNonce()
	if err != nil {
		return OAuthStartResult{}, err
	}
	oauthCapabilities := []string{"mail"}
	if syncCalendar {
		oauthCapabilities = append(oauthCapabilities, "calendar")
	}
	if syncContacts {
		oauthCapabilities = append(oauthCapabilities, "contacts")
	}
	authorizationURL, err := s.mailOAuth.AuthorizationURLWithCapabilities(
		providerID, state, verifier, nonce, redirectURI, email, oauthCapabilities,
	)
	if err != nil {
		return OAuthStartResult{}, oauthStartError(err, providerID)
	}

	now := s.clock()
	flow := &mailOAuthFlow{
		ID: state, OwnerID: ownerID(principal), AccountID: accountID, Provider: providerID,
		Name: name, Email: email, Accent: accent, Proxy: proxyConfig, RedirectURI: redirectURI,
		Verifier: verifier, Nonce: nonce, ExpiresAt: now.Add(oauthFlowLifetime), Status: "pending",
		SyncCalendar: syncCalendar, SyncContacts: syncContacts,
	}
	s.oauthMu.Lock()
	s.pruneOAuthFlowsLocked(now)
	if len(s.oauthFlows) >= maxOAuthFlows {
		s.oauthMu.Unlock()
		return OAuthStartResult{}, apperrors.New(429, "OAUTH_FLOW_LIMIT", "Too many pending authorization requests. Finish or wait for them to expire.")
	}
	s.oauthFlows[state] = flow
	s.oauthMu.Unlock()

	s.audit(ctx, principal, "account.oauth.start", "account", firstNonEmpty(accountID, "new"), "started", "")
	return OAuthStartResult{FlowID: state, AuthorizationURL: authorizationURL, ExpiresAt: flow.ExpiresAt}, nil
}

func (s *Service) GetMailOAuthStatus(ctx context.Context, principal model.Principal, flowID string) (OAuthFlowStatus, error) {
	if principal.Kind != "user" {
		return OAuthFlowStatus{}, apperrors.ErrForbidden
	}
	now := s.clock()
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	flow, exists := s.oauthFlows[strings.TrimSpace(flowID)]
	if !exists || flow.OwnerID != ownerID(principal) {
		return OAuthFlowStatus{}, apperrors.ErrNotFound
	}
	if flow.Status == "pending" && !flow.InProgress && now.After(flow.ExpiresAt) {
		flow.Status = "failed"
		flow.ErrorCode = "OAUTH_STATE_INVALID"
		flow.ErrorText = "The authorization request expired before it completed."
	}
	return OAuthFlowStatus{
		FlowID: flow.ID, Status: flow.Status, AccountID: flow.AccountID,
		ErrorCode: flow.ErrorCode, ErrorMessage: flow.ErrorText,
	}, nil
}

func (s *Service) CancelMailOAuth(ctx context.Context, principal model.Principal, flowID string) error {
	if principal.Kind != "user" {
		return apperrors.ErrForbidden
	}
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	flow, exists := s.oauthFlows[strings.TrimSpace(flowID)]
	if !exists || flow.OwnerID != ownerID(principal) {
		return apperrors.ErrNotFound
	}
	if flow.InProgress {
		return apperrors.New(409, "OAUTH_FLOW_IN_PROGRESS", "The authorization is already being completed.")
	}
	delete(s.oauthFlows, flow.ID)
	s.audit(ctx, principal, "account.oauth.cancel", "account", firstNonEmpty(flow.AccountID, "new"), "cancelled", "")
	return nil
}

// MarkMailOAuthCurrentTab records that the browser flow had to continue in the
// application's current tab. The callback then returns to the app instead of
// leaving an OAuth completion page in the user's only visible tab.
func (s *Service) MarkMailOAuthCurrentTab(
	ctx context.Context,
	principal model.Principal,
	flowID string,
	returnOrigin string,
) error {
	if principal.Kind != "user" {
		return apperrors.ErrForbidden
	}
	flowID = strings.TrimSpace(flowID)
	now := s.clock()
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	flow, exists := s.oauthFlows[flowID]
	if !exists || flow.OwnerID != ownerID(principal) {
		return apperrors.ErrNotFound
	}
	if flow.Status != "pending" || flow.InProgress || now.After(flow.ExpiresAt) {
		return apperrors.New(409, "OAUTH_STATE_INVALID", "The authorization request is no longer active.")
	}
	flow.ReturnOrigin = strings.TrimSpace(returnOrigin)
	s.audit(ctx, principal, "account.oauth.current_tab", "account", firstNonEmpty(flow.AccountID, "new"), "started", "")
	return nil
}

// MailOAuthCallbackReturnOrigin returns the validated loopback app origin for
// a flow launched through the current-tab fallback. It is intentionally
// internal to the HTTP callback handler and exposes no other flow details.
func (s *Service) MailOAuthCallbackReturnOrigin(flowID string) string {
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	flow := s.oauthFlows[strings.TrimSpace(flowID)]
	if flow == nil {
		return ""
	}
	return flow.ReturnOrigin
}

func (s *Service) CompleteMailOAuth(ctx context.Context, state, code, providerError string) error {
	state = strings.TrimSpace(state)
	if state == "" {
		return apperrors.New(400, "OAUTH_STATE_INVALID", "The authorization callback did not include a valid state.")
	}
	now := s.clock()
	s.oauthMu.Lock()
	flow, exists := s.oauthFlows[state]
	if !exists || flow.Status != "pending" || flow.InProgress || now.After(flow.ExpiresAt) {
		s.oauthMu.Unlock()
		return apperrors.New(400, "OAUTH_STATE_INVALID", "The authorization request is invalid, expired, or already completed.")
	}
	flow.InProgress = true
	copy := *flow
	s.oauthMu.Unlock()

	principal := model.Principal{Kind: "user", ID: copy.OwnerID, OwnerID: copy.OwnerID, Role: model.RoleAdmin}
	if providerError != "" {
		err := apperrors.New(403, "OAUTH_DENIED", "Authorization was cancelled at the mail provider.")
		s.failOAuthFlow(state, err)
		return err
	}

	completeCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	token, err := s.mailOAuth.Exchange(completeCtx, copy.Provider, code, copy.RedirectURI, copy.Verifier, copy.Nonce)
	if err != nil {
		mapped := oauthExchangeError(err, copy.Provider)
		s.failOAuthFlow(state, mapped)
		return mapped
	}
	if copy.Name == "" {
		copy.Name = oauthIdentityName(token.Identity, copy.Provider)
	}
	connectionSettings, err := s.mailOAuth.Connection(copy.Provider, token.Identity.Email)
	if err != nil {
		mapped := oauthStartError(err, copy.Provider)
		s.failOAuthFlow(state, mapped)
		return mapped
	}
	config := mailclient.Config{
		IMAP: mailclient.Endpoint{
			Host: connectionSettings.IMAPHost, Port: connectionSettings.IMAPPort, Security: connectionSettings.IMAPSecurity,
		},
		SMTP: mailclient.Endpoint{
			Host: connectionSettings.SMTPHost, Port: connectionSettings.SMTPPort, Security: connectionSettings.SMTPSecurity,
		},
	}
	credentials := mailclient.Credentials{
		IMAPUsername: token.Identity.Username, SMTPUsername: token.Identity.Username,
		Proxy: copy.Proxy,
		OAuth: &mailclient.OAuthCredentials{
			Provider: copy.Provider, Subject: token.Identity.Subject, Email: token.Identity.Email,
			AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, ExpiresAt: token.ExpiresAt,
		},
	}
	if err := s.mailBackend.Verify(completeCtx, config, credentials); err != nil {
		mapped := connectionValidationError(err)
		s.failOAuthFlow(state, mapped)
		return mapped
	}

	account, connection, err := s.persistOAuthAccount(completeCtx, principal, copy, config, credentials)
	if err != nil {
		s.failOAuthFlow(state, err)
		return err
	}
	action := "account.oauth.create"
	if copy.AccountID != "" {
		action = "account.oauth.reconnect"
	}
	s.audit(ctx, principal, action, "account", account.ID, "succeeded", "")
	s.publish(principal, "account.updated", map[string]string{"accountId": account.ID})
	s.requestAccountSync(account.ID)
	s.oauthMu.Lock()
	if current := s.oauthFlows[state]; current != nil {
		current.Status = "completed"
		current.AccountID = account.ID
		current.InProgress = false
		current.ErrorCode = ""
		current.ErrorText = ""
	}
	s.oauthMu.Unlock()
	_ = connection
	return nil
}

func (s *Service) persistOAuthAccount(
	ctx context.Context,
	principal model.Principal,
	flow mailOAuthFlow,
	config mailclient.Config,
	credentials mailclient.Credentials,
) (model.Account, model.AccountConnection, error) {
	if credentials.OAuth == nil {
		return model.Account{}, model.AccountConnection{}, errors.New("OAuth credentials are missing")
	}
	if flow.AccountID != "" {
		return s.reconnectOAuthAccount(ctx, principal, flow, config, credentials)
	}
	accountID, err := security.NewID("acct")
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	now := s.clock()
	account := model.Account{
		ID: accountID, Provider: flow.Provider, Name: flow.Name, Email: flow.Email,
		Status: "connected", Accent: flow.Accent, Capabilities: []string{"mail"},
		CreatedAt: now, UpdatedAt: now,
	}
	if flow.SyncCalendar {
		account.Capabilities = append(account.Capabilities, "calendar")
	}
	if flow.SyncContacts {
		account.Capabilities = append(account.Capabilities, "contacts")
	}
	account.Email = credentialsOAuthEmail(credentials, account.Email)
	sealed, err := s.sealCredentials(credentials)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("starting OAuth account transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO accounts(
		id, owner_user_id, provider, name, email, status, accent, capabilities, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, 'connected', ?, ?, ?, ?)`,
		account.ID, ownerID(principal), account.Provider, account.Name, account.Email,
		account.Accent, encodeJSON(account.Capabilities), formatTime(now), formatTime(now)); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("creating OAuth account: %w", err)
	}
	if err := createStandardAccountData(ctx, tx, account, now); err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	proxyType, proxyHost, proxyPort, proxyUsername := proxySafeFields(flow.Proxy)
	if _, err := tx.ExecContext(ctx, `INSERT INTO account_connections(
		account_id, imap_host, imap_port, imap_security, imap_username,
		smtp_host, smtp_port, smtp_security, smtp_username,
		auth_type, oauth_provider, oauth_expires_at, proxy_type, proxy_host, proxy_port, proxy_username, credential_cipher,
		enabled, sync_state, next_sync_at, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 'idle', ?, ?, ?)`,
		account.ID, config.IMAP.Host, config.IMAP.Port, config.IMAP.Security, credentials.IMAPUsername,
		config.SMTP.Host, config.SMTP.Port, config.SMTP.Security, credentials.SMTPUsername,
		authTypeOAuth2, flow.Provider, formatTime(credentials.OAuth.ExpiresAt),
		proxyType, proxyHost, proxyPort, proxyUsername, sealed,
		formatTime(now), formatTime(now), formatTime(now)); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("saving OAuth connection: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("committing OAuth account: %w", err)
	}
	connection, err := s.accountConnection(ctx, account.ID)
	if err != nil {
		return account, model.AccountConnection{}, err
	}
	return account, connection, nil
}

func oauthIdentityName(identity mailoauth.Identity, provider string) string {
	for _, candidate := range []string{identity.Name, identity.Email} {
		var cleaned strings.Builder
		for _, char := range candidate {
			if unicode.IsSpace(char) || unicode.IsControl(char) {
				cleaned.WriteByte(' ')
			} else {
				cleaned.WriteRune(char)
			}
		}
		value := strings.Join(strings.Fields(cleaned.String()), " ")
		if value != "" {
			return truncateRunes(value, 120)
		}
	}
	if provider == mailoauth.Gmail {
		return "Gmail"
	}
	return "Microsoft 365 / Outlook"
}

func (s *Service) reconnectOAuthAccount(
	ctx context.Context,
	principal model.Principal,
	flow mailOAuthFlow,
	config mailclient.Config,
	credentials mailclient.Credentials,
) (model.Account, model.AccountConnection, error) {
	if err := s.requireAccount(ctx, principal, flow.AccountID); err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	account, err := s.accountByID(ctx, flow.AccountID)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	if account.Provider != flow.Provider || credentials.OAuth == nil || credentials.OAuth.Provider != flow.Provider {
		return model.Account{}, model.AccountConnection{}, apperrors.New(409, "OAUTH_ACCOUNT_MISMATCH", "This authorization belongs to a different mail account.")
	}
	existingCredentials, credentialErr := s.openConnectionCredentials(ctx, flow.AccountID)
	if credentialErr == nil {
		if existingCredentials.OAuth == nil || existingCredentials.OAuth.Subject != credentials.OAuth.Subject {
			return model.Account{}, model.AccountConnection{}, apperrors.New(409, "OAUTH_ACCOUNT_MISMATCH", "Authorize the same mailbox that is already connected to this account.")
		}
	} else if !strings.EqualFold(strings.TrimSpace(account.Email), strings.TrimSpace(credentialsOAuthEmail(credentials, ""))) {
		return model.Account{}, model.AccountConnection{}, apperrors.New(409, "OAUTH_ACCOUNT_MISMATCH", "Authorize the same mailbox that is already connected to this account.")
	}
	sealed, err := s.sealCredentials(credentials)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	now := s.clock()
	proxyType, proxyHost, proxyPort, proxyUsername := proxySafeFields(flow.Proxy)
	capabilities := []string{"mail"}
	if flow.SyncCalendar {
		capabilities = append(capabilities, "calendar")
	}
	if flow.SyncContacts {
		capabilities = append(capabilities, "contacts")
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("starting OAuth reconnection: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET name = ?, email = ?, accent = ?, capabilities = ?, status = 'connected', updated_at = ? WHERE id = ?`,
		firstNonEmpty(flow.Name, account.Name), credentialsOAuthEmail(credentials, account.Email),
		firstNonEmpty(flow.Accent, account.Accent), encodeJSON(capabilities), formatTime(now), account.ID); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("updating OAuth account: %w", err)
	}
	result, err := tx.ExecContext(ctx, `UPDATE account_connections SET
		imap_host = ?, imap_port = ?, imap_security = ?, imap_username = ?,
		smtp_host = ?, smtp_port = ?, smtp_security = ?, smtp_username = ?,
		auth_type = ?, oauth_provider = ?, oauth_expires_at = ?,
		proxy_type = ?, proxy_host = ?, proxy_port = ?, proxy_username = ?, credential_cipher = ?,
		enabled = 1, sync_state = 'idle', last_sync_error = '', next_sync_at = ?, updated_at = ?
		WHERE account_id = ?`,
		config.IMAP.Host, config.IMAP.Port, config.IMAP.Security, credentials.IMAPUsername,
		config.SMTP.Host, config.SMTP.Port, config.SMTP.Security, credentials.SMTPUsername,
		authTypeOAuth2, flow.Provider, formatTime(credentials.OAuth.ExpiresAt),
		proxyType, proxyHost, proxyPort, proxyUsername, sealed,
		formatTime(now), formatTime(now), account.ID)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("reconnecting OAuth account: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return model.Account{}, model.AccountConnection{}, apperrors.ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("committing OAuth reconnection: %w", err)
	}
	updated, err := s.accountByID(ctx, account.ID)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	connection, err := s.accountConnection(ctx, account.ID)
	if err != nil {
		return updated, model.AccountConnection{}, err
	}
	return updated, connection, nil
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func proxySafeFields(proxy *mailclient.ProxyConfig) (string, string, int, string) {
	if proxy == nil {
		return "", "", 0, ""
	}
	return proxy.Type, proxy.Host, proxy.Port, proxy.Username
}

func credentialsOAuthEmail(credentials mailclient.Credentials, fallback string) string {
	if credentials.OAuth != nil {
		if value := strings.TrimSpace(credentials.OAuth.Email); strings.Contains(value, "@") {
			return value
		}
	}
	if value := strings.TrimSpace(credentials.IMAPUsername); strings.Contains(value, "@") {
		return value
	}
	if value := strings.TrimSpace(credentials.SMTPUsername); strings.Contains(value, "@") {
		return value
	}
	return fallback
}

func (s *Service) ensureFreshOAuthCredentials(
	ctx context.Context,
	accountID string,
	credentials mailclient.Credentials,
) (mailclient.Credentials, error) {
	if credentials.OAuth == nil {
		return credentials, nil
	}
	if s.clock().Add(oauthRefreshWindow).Before(credentials.OAuth.ExpiresAt) {
		return credentials, nil
	}
	s.oauthRefreshMu.Lock()
	defer s.oauthRefreshMu.Unlock()
	latest, err := s.openConnectionCredentials(ctx, accountID)
	if err != nil {
		return mailclient.Credentials{}, err
	}
	if latest.OAuth == nil {
		return mailclient.Credentials{}, apperrors.New(409, "OAUTH_REAUTH_REQUIRED", "Reauthorize this mailbox before continuing.")
	}
	if s.clock().Add(oauthRefreshWindow).Before(latest.OAuth.ExpiresAt) {
		return latest, nil
	}
	refreshed, err := s.mailOAuth.Refresh(ctx, latest.OAuth.Provider, latest.OAuth.RefreshToken)
	if err != nil {
		if mailoauth.IsReauthenticationRequired(err) {
			s.markOAuthReauthenticationRequired(ctx, accountID)
			return mailclient.Credentials{}, apperrors.New(409, "OAUTH_REAUTH_REQUIRED", "Mailbox authorization expired. Reauthorize this account.")
		}
		return mailclient.Credentials{}, oauthRefreshError(err, latest.OAuth.Provider)
	}
	latest.OAuth.AccessToken = refreshed.AccessToken
	latest.OAuth.RefreshToken = refreshed.RefreshToken
	latest.OAuth.ExpiresAt = refreshed.ExpiresAt
	sealed, err := s.sealCredentials(latest)
	if err != nil {
		return mailclient.Credentials{}, err
	}
	now := formatTime(s.clock())
	if _, err := s.store.DB().ExecContext(ctx, `UPDATE account_connections SET credential_cipher = ?,
		oauth_expires_at = ?, updated_at = ? WHERE account_id = ? AND enabled = 1`,
		sealed, formatTime(refreshed.ExpiresAt), now, accountID); err != nil {
		return mailclient.Credentials{}, fmt.Errorf("saving refreshed OAuth credentials: %w", err)
	}
	return latest, nil
}

func (s *Service) markOAuthReauthenticationRequired(ctx context.Context, accountID string) {
	now := s.clock()
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE account_connections SET sync_state = 'error',
		last_sync_error = 'Mailbox authorization expired. Reauthorize this account.',
		next_sync_at = ?, updated_at = ? WHERE account_id = ?`,
		formatTime(now.Add(retryInterval)), formatTime(now), accountID)
	_, _ = s.store.DB().ExecContext(ctx, "UPDATE accounts SET status = 'error', updated_at = ? WHERE id = ?", formatTime(now), accountID)
}

func (s *Service) failOAuthFlow(state string, err error) {
	code, message := oauthFailure(err)
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if flow := s.oauthFlows[state]; flow != nil && flow.Status == "pending" {
		flow.Status = "failed"
		flow.ErrorCode = code
		flow.ErrorText = message
		flow.InProgress = false
	}
}

func oauthFailure(err error) (string, string) {
	if appErr, ok := apperrors.As(err); ok {
		return appErr.Code, appErr.Message
	}
	return "OAUTH_FAILED", "The mailbox authorization could not be completed."
}

func (s *Service) pruneOAuthFlowsLocked(now time.Time) {
	for id, flow := range s.oauthFlows {
		if now.After(flow.ExpiresAt.Add(30 * time.Minute)) {
			delete(s.oauthFlows, id)
		}
	}
}

func oauthStartError(err error, provider string) error {
	var oauthErr *mailoauth.Error
	if errors.As(err, &oauthErr) {
		switch oauthErr.Code {
		case "not_configured":
			return apperrors.WithDetails(
				apperrors.New(409, "OAUTH_NOT_CONFIGURED", "OAuth is not configured for this mail provider."),
				map[string]string{"provider": provider},
			)
		case "unsupported_provider":
			return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "provider"})
		}
	}
	return apperrors.WithDetails(apperrors.New(422, "VALIDATION_ERROR", "The authorization callback URL is invalid."), map[string]string{"field": "redirectUri"})
}

func oauthExchangeError(err error, provider string) error {
	var oauthErr *mailoauth.Error
	if errors.As(err, &oauthErr) && oauthErr.Code == "not_configured" {
		return oauthStartError(err, provider)
	}
	return apperrors.WithDetails(
		apperrors.New(502, "OAUTH_EXCHANGE_FAILED", "The mail provider did not complete authorization."),
		map[string]string{"provider": provider},
	)
}

func oauthRefreshError(err error, provider string) error {
	var oauthErr *mailoauth.Error
	if errors.As(err, &oauthErr) && oauthErr.Code == "not_configured" {
		return oauthStartError(err, provider)
	}
	return apperrors.WithDetails(
		apperrors.New(502, "OAUTH_REFRESH_FAILED", "The mail provider could not refresh this mailbox authorization."),
		map[string]string{"provider": provider},
	)
}
