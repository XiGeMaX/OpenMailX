package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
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

	oauthModeAuthorizationCode       = "authorization_code"
	oauthModeAuthorizationCodeManual = "authorization_code_manual"
	oauthModeDeviceCode              = "device_code"
)

type OAuthAccountInput struct {
	Name                string `json:"name"`
	Email               string `json:"email"`
	AuthorizationMode   string `json:"authorizationMode,omitempty"`
	Accent              string `json:"accent,omitempty"`
	SyncIntervalMinutes int    `json:"syncIntervalMinutes"`
	SyncMessageLimit    int    `json:"syncMessageLimit"`
	ProxyType           string `json:"proxyType,omitempty"`
	ProxyHost           string `json:"proxyHost,omitempty"`
	ProxyPort           int    `json:"proxyPort,omitempty"`
	ProxyUsername       string `json:"proxyUsername,omitempty"`
	ProxyPassword       string `json:"proxyPassword,omitempty"`
}

type OAuthStartResult struct {
	FlowID                  string           `json:"flowId"`
	AuthorizationURL        string           `json:"authorizationUrl"`
	ExpiresAt               time.Time        `json:"expiresAt"`
	ManualAuthorizationCode bool             `json:"manualAuthorizationCode,omitempty"`
	DeviceCode              *OAuthDeviceCode `json:"deviceCode,omitempty"`
}

// OAuthDeviceCode is the user-facing half of a Microsoft device authorization
// grant. The long-lived device code stays in the pending flow on the server;
// only the short, human-typed code and Microsoft's verification page leave it.
type OAuthDeviceCode struct {
	UserCode        string    `json:"userCode"`
	Message         string    `json:"message,omitempty"`
	ExpiresAt       time.Time `json:"expiresAt"`
	IntervalSeconds int       `json:"intervalSeconds"`
}

type OAuthFlowStatus struct {
	FlowID       string `json:"flowId"`
	Status       string `json:"status"`
	AccountID    string `json:"accountId,omitempty"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

type CompleteOAuthAuthorizationCodeInput struct {
	Code string `json:"code"`
}

type mailOAuthFlow struct {
	ID                  string
	OwnerID             string
	AccountID           string
	Provider            string
	Name                string
	Email               string
	Accent              string
	Proxy               *mailclient.ProxyConfig
	RedirectURI         string
	Verifier            string
	Nonce               string
	ExpiresAt           time.Time
	Status              string
	ErrorCode           string
	ErrorText           string
	Completing          bool
	SyncIntervalMinutes int
	SyncMessageLimit    int
	AuthorizationMode   string
	// DeviceCode is the secret one-time grant returned by Microsoft. Polling
	// uses it against the token endpoint; it never reaches the client.
	DeviceCode          string
	UserCode            string
	PollIntervalSeconds int
	NextDevicePollAt    time.Time
	DevicePolling       bool
}

func (s *Service) ListMailOAuthProviders() []mailoauth.ProviderStatus {
	return s.mailOAuth.Statuses()
}

func (s *Service) MailOAuthCallbackURL() string {
	return s.mailOAuth.CallbackURL()
}

func (s *Service) MailOAuthProviderConfigured(providerID string) bool {
	providerID = strings.ToLower(strings.TrimSpace(providerID))
	for _, provider := range s.mailOAuth.Statuses() {
		if provider.ID == providerID {
			return provider.Configured
		}
	}
	return false
}

func oauthCompletionInProgressError() error {
	return apperrors.New(
		409,
		"OAUTH_FLOW_IN_PROGRESS",
		"Another mailbox authorization is already being completed. Wait for it to finish.",
	)
}

func (s *Service) oauthCompletionInProgress(owner string) bool {
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	for _, flow := range s.oauthFlows {
		if flow.OwnerID == owner && flow.Completing {
			return true
		}
	}
	return false
}

func (s *Service) StartMailOAuth(
	ctx context.Context,
	principal model.Principal,
	providerID, existingAccountID string,
	input OAuthAccountInput,
	redirectURI string,
) (OAuthStartResult, error) {
	return s.startMailOAuth(
		ctx, principal, providerID, existingAccountID, input, redirectURI, oauthModeAuthorizationCode,
	)
}

// StartMailOAuthManual begins an authorization-code flow with a loopback
// redirect that intentionally has no callback listener. The user returns the
// code from the system browser to CompleteMailOAuthAuthorizationCode.
func (s *Service) StartMailOAuthManual(
	ctx context.Context,
	principal model.Principal,
	providerID, existingAccountID string,
	input OAuthAccountInput,
	redirectURI string,
) (OAuthStartResult, error) {
	return s.startMailOAuth(
		ctx, principal, providerID, existingAccountID, input, redirectURI, oauthModeAuthorizationCodeManual,
	)
}

// mailOAuthDraft is the validated account state every Microsoft authorization
// mode shares: who the mailbox belongs to, its sync policy and proxy.
type mailOAuthDraft struct {
	providerID          string
	accountID           string
	name                string
	email               string
	accent              string
	proxy               *mailclient.ProxyConfig
	syncIntervalMinutes int
	syncMessageLimit    int
}

func (s *Service) prepareMailOAuthDraft(
	ctx context.Context,
	principal model.Principal,
	providerID, existingAccountID string,
	input OAuthAccountInput,
) (mailOAuthDraft, error) {
	if principal.Kind != "user" {
		return mailOAuthDraft{}, apperrors.ErrForbidden
	}
	providerID = strings.ToLower(strings.TrimSpace(providerID))
	if providerID != mailoauth.Microsoft {
		return mailOAuthDraft{}, invalidField("provider", "Microsoft 365 / Outlook is the only supported OAuth provider.")
	}
	if s.oauthCompletionInProgress(ownerID(principal)) {
		return mailOAuthDraft{}, oauthCompletionInProgressError()
	}

	name := strings.TrimSpace(input.Name)
	email := strings.TrimSpace(input.Email)
	accent := strings.TrimSpace(input.Accent)
	accountID := strings.TrimSpace(existingAccountID)
	fallbackSyncInterval := defaultMailSyncMinutes
	fallbackSyncLimit := defaultMessagesPerRun
	var existingProxy *mailclient.ProxyConfig
	if accountID != "" {
		if err := s.requireAccount(ctx, principal, accountID); err != nil {
			return mailOAuthDraft{}, err
		}
		account, err := s.accountByID(ctx, accountID)
		if err != nil {
			return mailOAuthDraft{}, err
		}
		if account.Provider != mailoauth.Microsoft {
			return mailOAuthDraft{}, invalidField("provider", "Reauthorize this account with Microsoft 365 / Outlook.")
		}
		name = firstNonEmpty(name, account.Name)
		email = firstNonEmpty(email, account.Email)
		accent = firstNonEmpty(accent, account.Accent)
		if connection, connectionErr := s.accountConnection(ctx, accountID); connectionErr == nil {
			input.ProxyType = firstNonEmpty(input.ProxyType, connection.ProxyType)
			input.ProxyHost = firstNonEmpty(input.ProxyHost, connection.ProxyHost)
			input.ProxyPort = firstPositive(input.ProxyPort, connection.ProxyPort)
			input.ProxyUsername = firstNonEmpty(input.ProxyUsername, connection.ProxyUsername)
			fallbackSyncInterval = firstPositive(connection.SyncIntervalMinutes, defaultMailSyncMinutes)
			fallbackSyncLimit = firstPositive(connection.SyncMessageLimit, defaultMessagesPerRun)
		}
		if credentials, credentialErr := s.openConnectionCredentials(ctx, accountID); credentialErr == nil {
			existingProxy = credentials.Proxy
		}
	}
	syncIntervalMinutes, syncMessageLimit, err := normalizeAccountSyncPolicy(
		input.SyncIntervalMinutes,
		input.SyncMessageLimit,
		fallbackSyncInterval,
		fallbackSyncLimit,
	)
	if err != nil {
		return mailOAuthDraft{}, err
	}
	if name != "" && utf8.RuneCountInString(name) > 120 {
		return mailOAuthDraft{}, invalidField("name", "Display name is too long.")
	}
	if email != "" {
		parsedAddress, err := mail.ParseAddress(email)
		if err != nil || parsedAddress.Address != email || len(email) > 320 {
			return mailOAuthDraft{}, invalidField("email", "Enter a valid email address.")
		}
	}
	if accent == "" {
		accent = "#2563d9"
	}
	if !validColour(accent) {
		return mailOAuthDraft{}, invalidField("accent", "Choose a valid accent colour.")
	}
	proxyConfig, err := normalizeProxyConfig(
		input.ProxyType, input.ProxyHost, input.ProxyPort, input.ProxyUsername, input.ProxyPassword, existingProxy,
	)
	if err != nil {
		return mailOAuthDraft{}, err
	}
	return mailOAuthDraft{
		providerID: providerID, accountID: accountID, name: name, email: email, accent: accent,
		proxy: proxyConfig, syncIntervalMinutes: syncIntervalMinutes, syncMessageLimit: syncMessageLimit,
	}, nil
}

// addMailOAuthFlow stores a pending flow, cancelling the caller's older
// pending flows first. A flow that is completing is never replaced.
func (s *Service) addMailOAuthFlow(principal model.Principal, flow *mailOAuthFlow) error {
	owner := ownerID(principal)
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	s.pruneOAuthFlowsLocked(s.clock())
	for _, existing := range s.oauthFlows {
		if existing.OwnerID != owner || existing.Status != "pending" {
			continue
		}
		if existing.Completing {
			return oauthCompletionInProgressError()
		}
		existing.Status = "cancelled"
	}
	if len(s.oauthFlows) >= maxOAuthFlows {
		return apperrors.New(429, "OAUTH_FLOW_LIMIT", "Too many pending authorization requests. Finish or wait for them to expire.")
	}
	s.oauthFlows[flow.ID] = flow
	return nil
}

func (s *Service) startMailOAuth(
	ctx context.Context,
	principal model.Principal,
	providerID, existingAccountID string,
	input OAuthAccountInput,
	redirectURI string,
	authorizationMode string,
) (OAuthStartResult, error) {
	if principal.Kind != "user" {
		return OAuthStartResult{}, apperrors.ErrForbidden
	}
	requestedMode := strings.ToLower(strings.TrimSpace(input.AuthorizationMode))
	if requestedMode != "" && requestedMode != "auto" && requestedMode != oauthModeAuthorizationCode {
		return OAuthStartResult{}, invalidField(
			"authorizationMode",
			"Use authorization_code or device_code for Microsoft mailbox authorization.",
		)
	}
	draft, err := s.prepareMailOAuthDraft(ctx, principal, providerID, existingAccountID, input)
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
	authorizationURL, err := s.mailOAuth.AuthorizationURL(state, verifier, nonce, redirectURI, draft.email)
	if err != nil {
		return OAuthStartResult{}, oauthStartError(err)
	}

	now := s.clock()
	flow := &mailOAuthFlow{
		ID: state, OwnerID: ownerID(principal), AccountID: draft.accountID, Provider: draft.providerID,
		Name: draft.name, Email: draft.email, Accent: draft.accent, Proxy: draft.proxy, RedirectURI: redirectURI,
		Verifier: verifier, Nonce: nonce, ExpiresAt: now.Add(oauthFlowLifetime), Status: "pending",
		SyncIntervalMinutes: draft.syncIntervalMinutes, SyncMessageLimit: draft.syncMessageLimit,
		AuthorizationMode: authorizationMode,
	}
	if err := s.addMailOAuthFlow(principal, flow); err != nil {
		return OAuthStartResult{}, err
	}

	s.audit(ctx, principal, "account.oauth.start", "account", firstNonEmpty(draft.accountID, "new"), "started", "")
	result := OAuthStartResult{
		FlowID: state, AuthorizationURL: authorizationURL, ExpiresAt: flow.ExpiresAt,
		ManualAuthorizationCode: authorizationMode == oauthModeAuthorizationCodeManual,
	}
	return result, nil
}

// StartMailOAuthDeviceCode begins a Microsoft device authorization grant. The
// result carries the short user code and Microsoft's verification page. The
// web interface shows the code, opens the page and keeps polling
// GetMailOAuthStatus, which exchanges the server-held device code for tokens
// once the user approves the sign-in.
func (s *Service) StartMailOAuthDeviceCode(
	ctx context.Context,
	principal model.Principal,
	providerID, existingAccountID string,
	input OAuthAccountInput,
) (OAuthStartResult, error) {
	if principal.Kind != "user" {
		return OAuthStartResult{}, apperrors.ErrForbidden
	}
	requestedMode := strings.ToLower(strings.TrimSpace(input.AuthorizationMode))
	switch requestedMode {
	case "", "auto", oauthModeDeviceCode:
	default:
		return OAuthStartResult{}, invalidField(
			"authorizationMode",
			"Use authorization_code or device_code for Microsoft mailbox authorization.",
		)
	}
	draft, err := s.prepareMailOAuthDraft(ctx, principal, providerID, existingAccountID, input)
	if err != nil {
		return OAuthStartResult{}, err
	}
	deviceCode, err := s.mailOAuth.StartDeviceCode(ctx)
	if err != nil {
		return OAuthStartResult{}, oauthDeviceCodeError(err)
	}
	stateBytes, err := security.RandomBytes(32)
	if err != nil {
		return OAuthStartResult{}, err
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	now := s.clock()
	expiresIn := deviceCode.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = int64(oauthFlowLifetime / time.Second)
	}
	if expiresIn > 3600 {
		expiresIn = 3600
	}
	interval := deviceCode.Interval
	if interval <= 0 {
		interval = 5
	}
	if interval > 60 {
		interval = 60
	}
	flow := &mailOAuthFlow{
		ID: state, OwnerID: ownerID(principal), AccountID: draft.accountID, Provider: draft.providerID,
		Name: draft.name, Email: draft.email, Accent: draft.accent, Proxy: draft.proxy,
		ExpiresAt: now.Add(time.Duration(expiresIn) * time.Second), Status: "pending",
		SyncIntervalMinutes: draft.syncIntervalMinutes, SyncMessageLimit: draft.syncMessageLimit,
		AuthorizationMode:   oauthModeDeviceCode,
		DeviceCode:          deviceCode.DeviceCode,
		UserCode:            deviceCode.UserCode,
		PollIntervalSeconds: int(interval),
		NextDevicePollAt:    now.Add(time.Duration(interval) * time.Second),
	}
	if err := s.addMailOAuthFlow(principal, flow); err != nil {
		return OAuthStartResult{}, err
	}
	s.audit(ctx, principal, "account.oauth.start", "account", firstNonEmpty(draft.accountID, "new"), "started", "")
	return OAuthStartResult{
		FlowID: state, AuthorizationURL: deviceCode.VerificationURL, ExpiresAt: flow.ExpiresAt,
		DeviceCode: &OAuthDeviceCode{
			UserCode:        deviceCode.UserCode,
			Message:         deviceCode.Message,
			ExpiresAt:       flow.ExpiresAt,
			IntervalSeconds: int(interval),
		},
	}, nil
}

// CompleteMailOAuthAuthorizationCode completes a callback-free flow. The
// authenticated user must own the pending flow; the service alone holds the
// PKCE verifier and nonce used for the exchange.
func (s *Service) CompleteMailOAuthAuthorizationCode(
	ctx context.Context,
	principal model.Principal,
	flowID string,
	input CompleteOAuthAuthorizationCodeInput,
) (OAuthFlowStatus, error) {
	if principal.Kind != "user" {
		return OAuthFlowStatus{}, apperrors.ErrForbidden
	}
	flowID = strings.TrimSpace(flowID)
	raw := strings.TrimSpace(input.Code)
	if raw == "" {
		return OAuthFlowStatus{}, apperrors.WithDetails(
			apperrors.New(422, "OAUTH_AUTHORIZATION_CODE_REQUIRED", "Paste the callback URL or authorization code returned by Microsoft."),
			map[string]string{"field": "code"},
		)
	}
	if len(raw) > 16<<10 {
		return OAuthFlowStatus{}, apperrors.WithDetails(
			apperrors.New(422, "OAUTH_AUTHORIZATION_CODE_INVALID", "The authorization code is too long."),
			map[string]string{"field": "code"},
		)
	}
	now := s.clock()
	s.oauthMu.Lock()
	flow, exists := s.oauthFlows[flowID]
	if !exists || flow.OwnerID != ownerID(principal) {
		s.oauthMu.Unlock()
		return OAuthFlowStatus{}, apperrors.ErrNotFound
	}
	if flow.AuthorizationMode != oauthModeAuthorizationCodeManual {
		s.oauthMu.Unlock()
		return OAuthFlowStatus{}, apperrors.New(409, "OAUTH_STATE_INVALID", "This authorization does not accept a manual authorization code.")
	}
	if flow.Status != "pending" || flow.Completing {
		s.oauthMu.Unlock()
		return OAuthFlowStatus{}, apperrors.New(409, "OAUTH_STATE_INVALID", "The authorization request is invalid, expired, or already completed.")
	}
	if now.After(flow.ExpiresAt) {
		s.oauthMu.Unlock()
		s.failOAuthFlow(flowID, apperrors.New(
			409,
			"OAUTH_STATE_INVALID",
			"The authorization request expired before it completed.",
		))
		return OAuthFlowStatus{}, apperrors.New(409, "OAUTH_STATE_INVALID", "The authorization request expired before it completed.")
	}
	flow.Completing = true
	copy := *flow
	s.oauthMu.Unlock()

	code, providerError, parseErr := parseManualAuthorizationCode(&copy, raw)
	if parseErr != nil {
		s.resetOAuthCompletion(flowID)
		return OAuthFlowStatus{}, parseErr
	}
	if providerError != nil {
		mapped := mapOAuthProviderError(
			providerError,
			apperrors.New(403, "OAUTH_DENIED", "Authorization was declined at the mail provider."),
		)
		s.failOAuthFlow(flowID, mapped)
		return OAuthFlowStatus{}, mapped
	}

	completeCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	token, err := s.mailOAuth.Exchange(completeCtx, code, copy.RedirectURI, copy.Verifier, copy.Nonce)
	if err != nil {
		mapped := oauthExchangeError(err)
		s.failOAuthFlow(flowID, mapped)
		return OAuthFlowStatus{}, mapped
	}
	if err := s.finishMailOAuthFlow(completeCtx, copy, token); err != nil {
		return OAuthFlowStatus{}, err
	}
	return s.mailOAuthFlowStatus(principal, flowID)
}

func parseManualAuthorizationCode(flow *mailOAuthFlow, raw string) (string, *mailoauth.Error, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil, apperrors.WithDetails(
			apperrors.New(422, "OAUTH_AUTHORIZATION_CODE_REQUIRED", "Paste the callback URL or authorization code returned by Microsoft."),
			map[string]string{"field": "code"},
		)
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.User != nil || parsed.Host == "" ||
			(parsed.Scheme != "http" && parsed.Scheme != "https") {
			return "", nil, invalidAuthorizationCode("The pasted callback URL is invalid.")
		}
		expected, err := url.Parse(flow.RedirectURI)
		if err != nil ||
			!strings.EqualFold(parsed.Scheme, expected.Scheme) ||
			!strings.EqualFold(parsed.Host, expected.Host) ||
			parsed.EscapedPath() != expected.EscapedPath() {
			return "", nil, invalidAuthorizationCode("The pasted callback URL does not match this authorization request.")
		}
		query := parsed.Query()
		if query.Get("state") != flow.ID {
			return "", nil, apperrors.New(409, "OAUTH_STATE_MISMATCH", "The callback URL belongs to a different authorization request.")
		}
		if providerError := strings.TrimSpace(query.Get("error")); providerError != "" {
			return "", &mailoauth.Error{
				Code:        providerError,
				Provider:    mailoauth.Microsoft,
				Description: strings.TrimSpace(query.Get("error_description")),
			}, nil
		}
		code := strings.TrimSpace(query.Get("code"))
		if code == "" {
			return "", nil, invalidAuthorizationCode("The callback URL does not contain an authorization code.")
		}
		if strings.ContainsAny(code, "\r\n\x00") {
			return "", nil, invalidAuthorizationCode("The authorization code is invalid.")
		}
		return code, nil, nil
	}
	if strings.ContainsAny(raw, "\r\n\x00") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return "", nil, invalidAuthorizationCode("The authorization code is invalid.")
	}
	return raw, nil, nil
}

func invalidAuthorizationCode(message string) error {
	return apperrors.WithDetails(
		apperrors.New(422, "OAUTH_AUTHORIZATION_CODE_INVALID", message),
		map[string]string{"field": "code"},
	)
}

func (s *Service) resetOAuthCompletion(flowID string) {
	s.oauthMu.Lock()
	if flow := s.oauthFlows[flowID]; flow != nil && flow.Status == "pending" {
		flow.Completing = false
	}
	s.oauthMu.Unlock()
}

func (s *Service) GetMailOAuthStatus(
	ctx context.Context,
	principal model.Principal,
	flowID string,
) (OAuthFlowStatus, error) {
	if principal.Kind != "user" {
		return OAuthFlowStatus{}, apperrors.ErrForbidden
	}
	flowID = strings.TrimSpace(flowID)
	now := s.clock()
	s.oauthMu.Lock()
	flow, exists := s.oauthFlows[flowID]
	if !exists || flow.OwnerID != ownerID(principal) {
		s.oauthMu.Unlock()
		return OAuthFlowStatus{}, apperrors.ErrNotFound
	}
	expired := flow.Status == "pending" && !flow.Completing && now.After(flow.ExpiresAt)
	var poll *mailOAuthFlow
	if !expired && flow.DeviceCode != "" && flow.Status == "pending" && !flow.Completing &&
		!flow.DevicePolling && !now.Before(flow.NextDevicePollAt) {
		flow.DevicePolling = true
		snapshot := *flow
		poll = &snapshot
	}
	s.oauthMu.Unlock()
	if expired {
		s.failOAuthFlow(flowID, apperrors.New(
			409,
			"OAUTH_STATE_INVALID",
			"The authorization request expired before it completed.",
		))
	}
	if poll != nil {
		s.pollMailOAuthDeviceCode(*poll)
	}
	return s.mailOAuthFlowStatus(principal, flowID)
}

// pollMailOAuthDeviceCode asks Microsoft once whether the user finished the
// device code sign-in. Polling only happens on GetMailOAuthStatus calls and is
// throttled by NextDevicePollAt, so one device code is never exchanged twice.
func (s *Service) pollMailOAuthDeviceCode(flow mailOAuthFlow) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	token, err := s.mailOAuth.PollDeviceCode(ctx, flow.DeviceCode)
	switch {
	case err == nil:
	case errors.Is(err, mailoauth.ErrAuthorizationPending):
		s.rescheduleDeviceCodePoll(flow.ID, 0)
		return
	case errors.Is(err, mailoauth.ErrSlowDown):
		s.rescheduleDeviceCodePoll(flow.ID, 5)
		return
	default:
		s.oauthMu.Lock()
		if current := s.oauthFlows[flow.ID]; current != nil {
			current.DevicePolling = false
		}
		s.oauthMu.Unlock()
		s.failOAuthFlow(flow.ID, oauthExchangeError(err))
		return
	}
	s.oauthMu.Lock()
	current := s.oauthFlows[flow.ID]
	if current == nil || current.Status != "pending" || current.Completing {
		if current != nil {
			current.DevicePolling = false
		}
		s.oauthMu.Unlock()
		return
	}
	current.DevicePolling = false
	current.Completing = true
	s.oauthMu.Unlock()
	_ = s.finishMailOAuthFlow(ctx, flow, token)
}

// rescheduleDeviceCodePoll records the next allowed poll time, keeping the
// provider's interval and any slow_down back-off inside sane limits.
func (s *Service) rescheduleDeviceCodePoll(flowID string, extraSeconds int) {
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	flow := s.oauthFlows[flowID]
	if flow == nil {
		return
	}
	flow.DevicePolling = false
	if flow.Status != "pending" {
		return
	}
	flow.PollIntervalSeconds += extraSeconds
	if flow.PollIntervalSeconds <= 0 {
		flow.PollIntervalSeconds = 5
	}
	if flow.PollIntervalSeconds > 60 {
		flow.PollIntervalSeconds = 60
	}
	flow.NextDevicePollAt = s.clock().Add(time.Duration(flow.PollIntervalSeconds) * time.Second)
}

func (s *Service) mailOAuthFlowStatus(principal model.Principal, flowID string) (OAuthFlowStatus, error) {
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	flow := s.oauthFlows[flowID]
	if flow == nil || flow.OwnerID != ownerID(principal) {
		return OAuthFlowStatus{}, apperrors.ErrNotFound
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
	flowID = strings.TrimSpace(flowID)
	s.oauthMu.Lock()
	flow, exists := s.oauthFlows[flowID]
	if !exists || flow.OwnerID != ownerID(principal) {
		s.oauthMu.Unlock()
		return apperrors.ErrNotFound
	}
	if flow.Completing {
		s.oauthMu.Unlock()
		return apperrors.New(409, "OAUTH_FLOW_IN_PROGRESS", "The authorization is already being completed.")
	}
	if flow.Status == "cancelled" {
		s.oauthMu.Unlock()
		return nil
	}
	if flow.Status != "pending" {
		s.oauthMu.Unlock()
		return apperrors.New(409, "OAUTH_STATE_INVALID", "The authorization request is no longer active.")
	}
	flow.Status = "cancelled"
	accountID := flow.AccountID
	s.oauthMu.Unlock()
	s.audit(ctx, principal, "account.oauth.cancel", "account", firstNonEmpty(accountID, "new"), "cancelled", "")
	s.publishOAuthFlow(flowID)
	return nil
}

func (s *Service) CompleteMailOAuth(ctx context.Context, state, code, providerError string) error {
	state = strings.TrimSpace(state)
	if state == "" {
		return apperrors.New(400, "OAUTH_STATE_INVALID", "The authorization callback did not include a valid state.")
	}
	now := s.clock()
	s.oauthMu.Lock()
	flow, exists := s.oauthFlows[state]
	if !exists || flow.AuthorizationMode != oauthModeAuthorizationCode ||
		flow.Status != "pending" || flow.Completing {
		s.oauthMu.Unlock()
		return apperrors.New(400, "OAUTH_STATE_INVALID", "The authorization request is invalid, expired, or already completed.")
	}
	if now.After(flow.ExpiresAt) {
		s.oauthMu.Unlock()
		err := apperrors.New(400, "OAUTH_STATE_INVALID", "The authorization request is invalid, expired, or already completed.")
		s.failOAuthFlow(state, err)
		return err
	}
	flow.Completing = true
	copy := *flow
	s.oauthMu.Unlock()

	if providerError != "" {
		err := mapOAuthProviderError(
			&mailoauth.Error{Code: strings.TrimSpace(providerError), Provider: mailoauth.Microsoft},
			apperrors.New(403, "OAUTH_DENIED", "Authorization was cancelled at the mail provider."),
		)
		s.failOAuthFlow(state, err)
		return err
	}

	completeCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	token, err := s.mailOAuth.Exchange(completeCtx, code, copy.RedirectURI, copy.Verifier, copy.Nonce)
	if err != nil {
		mapped := oauthExchangeError(err)
		s.failOAuthFlow(state, mapped)
		return mapped
	}
	return s.finishMailOAuthFlow(completeCtx, copy, token)
}

func (s *Service) finishMailOAuthFlow(
	ctx context.Context,
	flow mailOAuthFlow,
	token mailoauth.Token,
) error {
	principal := model.Principal{Kind: "user", ID: flow.OwnerID, OwnerID: flow.OwnerID, Role: model.RoleAdmin}
	if flow.Name == "" {
		flow.Name = oauthIdentityName(token.Identity)
	}
	connectionSettings, err := s.mailOAuth.Connection(token.Identity.Email)
	if err != nil {
		mapped := oauthStartError(err)
		s.failOAuthFlow(flow.ID, mapped)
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
		Proxy: flow.Proxy,
		OAuth: &mailclient.OAuthCredentials{
			Provider: flow.Provider, Subject: token.Identity.Subject, Email: token.Identity.Email,
			AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, ExpiresAt: token.ExpiresAt,
		},
	}
	if err := s.mailBackend.Verify(ctx, config, credentials); err != nil {
		mapped := connectionValidationError(err)
		s.failOAuthFlow(flow.ID, mapped)
		return mapped
	}

	account, _, err := s.persistOAuthAccount(ctx, principal, flow, config, credentials)
	if err != nil {
		s.failOAuthFlow(flow.ID, err)
		return err
	}
	action := "account.oauth.create"
	if flow.AccountID != "" {
		action = "account.oauth.reconnect"
	}
	s.audit(ctx, principal, action, "account", account.ID, "succeeded", "")
	s.publish(principal, "account.updated", map[string]string{"accountId": account.ID})
	s.requestAccountSync(account.ID)
	s.oauthMu.Lock()
	if current := s.oauthFlows[flow.ID]; current != nil {
		current.Status = "completed"
		current.AccountID = account.ID
		current.Completing = false
		current.ErrorCode = ""
		current.ErrorText = ""
	}
	s.oauthMu.Unlock()
	s.publishOAuthFlow(flow.ID)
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
		ID: accountID, Provider: flow.Provider, Name: flow.Name,
		Email:  credentialsOAuthEmail(credentials, flow.Email),
		Status: "connected", Accent: flow.Accent, Capabilities: []string{"mail"},
		CreatedAt: now, UpdatedAt: now,
	}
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
		sync_interval_minutes, sync_message_limit,
		enabled, sync_state, next_sync_at, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 'idle', ?, ?, ?)`,
		account.ID, config.IMAP.Host, config.IMAP.Port, config.IMAP.Security, credentials.IMAPUsername,
		config.SMTP.Host, config.SMTP.Port, config.SMTP.Security, credentials.SMTPUsername,
		authTypeOAuth2, flow.Provider, formatTime(credentials.OAuth.ExpiresAt),
		proxyType, proxyHost, proxyPort, proxyUsername, sealed, flow.SyncIntervalMinutes, flow.SyncMessageLimit,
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

func oauthIdentityName(identity mailoauth.Identity) string {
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
	existingCredentials, credentialErr := s.openStoredCredentials(ctx, flow.AccountID)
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
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("starting OAuth reconnection: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET name = ?, email = ?, accent = ?, capabilities = ?, status = 'connected', updated_at = ? WHERE id = ?`,
		firstNonEmpty(flow.Name, account.Name), credentialsOAuthEmail(credentials, account.Email),
		firstNonEmpty(flow.Accent, account.Accent), encodeJSON([]string{"mail"}), formatTime(now), account.ID); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("updating OAuth account: %w", err)
	}
	result, err := tx.ExecContext(ctx, `UPDATE account_connections SET
		imap_host = ?, imap_port = ?, imap_security = ?, imap_username = ?,
		pop3_host = '', pop3_port = 0, pop3_security = '', pop3_username = '',
		smtp_host = ?, smtp_port = ?, smtp_security = ?, smtp_username = ?,
		auth_type = ?, oauth_provider = ?, oauth_expires_at = ?,
		proxy_type = ?, proxy_host = ?, proxy_port = ?, proxy_username = ?, credential_cipher = ?,
		sync_interval_minutes = ?, sync_message_limit = ?,
		enabled = 1, sync_state = 'idle', last_sync_error = '', next_sync_at = ?, updated_at = ?
		WHERE account_id = ?`,
		config.IMAP.Host, config.IMAP.Port, config.IMAP.Security, credentials.IMAPUsername,
		config.SMTP.Host, config.SMTP.Port, config.SMTP.Security, credentials.SMTPUsername,
		authTypeOAuth2, flow.Provider, formatTime(credentials.OAuth.ExpiresAt),
		proxyType, proxyHost, proxyPort, proxyUsername, sealed, flow.SyncIntervalMinutes, flow.SyncMessageLimit,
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
	latest, err := s.openStoredCredentials(ctx, accountID)
	if err != nil {
		return mailclient.Credentials{}, err
	}
	if latest.OAuth == nil {
		return mailclient.Credentials{}, apperrors.New(409, "OAUTH_REAUTH_REQUIRED", "Reauthorize this mailbox before continuing.")
	}
	if s.clock().Add(oauthRefreshWindow).Before(latest.OAuth.ExpiresAt) {
		return latest, nil
	}
	refreshed, err := s.mailOAuth.Refresh(ctx, latest.OAuth.RefreshToken)
	if err != nil {
		if mailoauth.IsReauthenticationRequired(err) {
			s.markOAuthReauthenticationRequired(ctx, accountID)
			return mailclient.Credentials{}, apperrors.New(409, "OAUTH_REAUTH_REQUIRED", "Mailbox authorization expired. Reauthorize this account.")
		}
		return mailclient.Credentials{}, oauthRefreshError(err)
	}
	latest.OAuth.AccessToken = refreshed.AccessToken
	latest.OAuth.RefreshToken = refreshed.RefreshToken
	latest.OAuth.ExpiresAt = refreshed.ExpiresAt
	sealed, err := s.sealCredentials(latest)
	if err != nil {
		return mailclient.Credentials{}, err
	}
	now := formatTime(s.clock())
	result, err := s.store.DB().ExecContext(ctx, `UPDATE account_connections SET credential_cipher = ?,
		oauth_expires_at = ?, updated_at = ? WHERE account_id = ? AND enabled = 1`,
		sealed, formatTime(refreshed.ExpiresAt), now, accountID)
	if err != nil {
		return mailclient.Credentials{}, fmt.Errorf("saving refreshed OAuth credentials: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return mailclient.Credentials{}, apperrors.New(409, "ACCOUNT_DISCONNECTED", "Reconnect this account before using it.")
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
	flow := s.oauthFlows[state]
	changed := flow != nil && flow.Status == "pending"
	if changed {
		flow.Status = "failed"
		flow.ErrorCode = code
		flow.ErrorText = message
		flow.Completing = false
	}
	s.oauthMu.Unlock()
	if changed {
		s.publishOAuthFlow(state)
	}
}

func (s *Service) publishOAuthFlow(flowID string) {
	s.oauthMu.Lock()
	flow := s.oauthFlows[strings.TrimSpace(flowID)]
	if flow == nil {
		s.oauthMu.Unlock()
		return
	}
	owner, id, status, accountID, errorCode :=
		flow.OwnerID, flow.ID, flow.Status, flow.AccountID, flow.ErrorCode
	s.oauthMu.Unlock()
	if owner == "" || id == "" {
		return
	}
	data := map[string]string{"flowId": id, "status": status}
	if accountID != "" {
		data["accountId"] = accountID
	}
	if errorCode != "" {
		data["errorCode"] = errorCode
	}
	s.events.Publish(owner, "oauth.flow", data)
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

func oauthStartError(err error) error {
	var oauthErr *mailoauth.Error
	if errors.As(err, &oauthErr) {
		switch oauthErr.Code {
		case "not_configured":
			return apperrors.WithDetails(
				apperrors.New(409, "OAUTH_NOT_CONFIGURED", "Microsoft OAuth is not configured for this service."),
				map[string]string{"provider": mailoauth.Microsoft},
			)
		case "unsupported_provider":
			return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "provider"})
		}
	}
	return apperrors.WithDetails(
		apperrors.New(422, "VALIDATION_ERROR", "The authorization callback URL is invalid."),
		map[string]string{"field": "redirectUri"},
	)
}

func oauthExchangeError(err error) error {
	return mapOAuthProviderError(
		err,
		apperrors.New(502, "OAUTH_EXCHANGE_FAILED", "Microsoft did not complete authorization."),
	)
}

func oauthDeviceCodeError(err error) error {
	return mapOAuthProviderError(
		err,
		apperrors.New(502, "OAUTH_DEVICE_CODE_FAILED", "Microsoft did not start the device code authorization."),
	)
}

func mapOAuthProviderError(err error, fallback *apperrors.Error) error {
	var oauthErr *mailoauth.Error
	if !errors.As(err, &oauthErr) {
		return apperrors.WithDetails(
			apperrors.New(503, "OAUTH_PROVIDER_UNAVAILABLE", "Microsoft is temporarily unavailable."),
			map[string]string{"provider": mailoauth.Microsoft},
		)
	}
	details := map[string]string{"provider": mailoauth.Microsoft}
	if oauthErr.ProviderCode != "" {
		details["providerCode"] = oauthErr.ProviderCode
	}
	switch oauthErr.ProviderCode {
	case "AADSTS65001":
		return apperrors.WithDetails(
			apperrors.New(403, "OAUTH_CONSENT_REQUIRED", "Consent or renewed consent is required for the requested mail permissions."),
			details,
		)
	case "AADSTS650056", "AADSTS50020", "AADSTS500011", "AADSTS700016", "AADSTS7000218":
		return apperrors.WithDetails(
			apperrors.New(409, "OAUTH_CLIENT_CONFIGURATION", "Microsoft rejected the OAuth application configuration or supported account type."),
			details,
		)
	case "AADSTS70011":
		return apperrors.WithDetails(
			apperrors.New(409, "OAUTH_CLIENT_CONFIGURATION", "Microsoft rejected one of the configured OAuth scopes."),
			details,
		)
	}
	switch oauthErr.Code {
	case "not_configured":
		return oauthStartError(err)
	case "unsupported_provider":
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "provider"})
	case "access_denied", "authorization_declined":
		return apperrors.WithDetails(
			apperrors.New(403, "OAUTH_DENIED", "Authorization was declined at Microsoft."),
			details,
		)
	case "invalid_client", "unauthorized_client":
		return apperrors.WithDetails(
			apperrors.New(409, "OAUTH_CLIENT_CONFIGURATION", "Microsoft rejected the OAuth application configuration."),
			details,
		)
	case "consent_required", "interaction_required", "login_required":
		return apperrors.WithDetails(
			apperrors.New(403, "OAUTH_CONSENT_REQUIRED", "Consent or renewed sign-in is required for the requested mail permissions."),
			details,
		)
	case "expired_token", "bad_verification_code", "invalid_grant":
		return apperrors.WithDetails(
			apperrors.New(400, "OAUTH_STATE_INVALID", "The authorization request expired, was already used, or no longer matches this sign-in."),
			details,
		)
	case "invalid_token":
		return apperrors.WithDetails(
			apperrors.New(502, "OAUTH_IDENTITY_INVALID", "The signed-in mailbox identity could not be verified."),
			details,
		)
	case "refresh_token_missing":
		return apperrors.WithDetails(
			apperrors.New(502, "OAUTH_TOKEN_RESPONSE_INVALID", "Microsoft did not return the credentials required for a reusable connection."),
			details,
		)
	case "temporarily_unavailable":
		return apperrors.WithDetails(
			apperrors.New(503, "OAUTH_PROVIDER_UNAVAILABLE", "Microsoft is temporarily unavailable."),
			details,
		)
	}
	if oauthErr.HTTPStatus == http.StatusTooManyRequests || oauthErr.HTTPStatus >= http.StatusInternalServerError {
		return apperrors.WithDetails(
			apperrors.New(503, "OAUTH_PROVIDER_UNAVAILABLE", "Microsoft is temporarily unavailable."),
			details,
		)
	}
	return apperrors.WithDetails(fallback, details)
}

func oauthRefreshError(err error) error {
	var oauthErr *mailoauth.Error
	if errors.As(err, &oauthErr) && oauthErr.Code == "not_configured" {
		return oauthStartError(err)
	}
	return apperrors.WithDetails(
		apperrors.New(502, "OAUTH_REFRESH_FAILED", "Microsoft could not refresh this mailbox authorization."),
		map[string]string{"provider": mailoauth.Microsoft},
	)
}
