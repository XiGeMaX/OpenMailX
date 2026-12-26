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
	SyncCalendar        *bool  `json:"syncCalendar,omitempty"`
	SyncContacts        *bool  `json:"syncContacts,omitempty"`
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
	FlowID                  string    `json:"flowId"`
	AuthorizationURL        string    `json:"authorizationUrl"`
	ExpiresAt               time.Time `json:"expiresAt"`
	UserCode                string    `json:"userCode,omitempty"`
	PollIntervalSeconds     int       `json:"pollIntervalSeconds,omitempty"`
	ManualAuthorizationCode bool      `json:"manualAuthorizationCode,omitempty"`
}

type OAuthFlowStatus struct {
	FlowID              string `json:"flowId"`
	Status              string `json:"status"`
	AccountID           string `json:"accountId,omitempty"`
	ErrorCode           string `json:"errorCode,omitempty"`
	ErrorMessage        string `json:"errorMessage,omitempty"`
	PollIntervalSeconds int    `json:"pollIntervalSeconds,omitempty"`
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
	InProgress          bool
	Completing          bool
	ReturnOrigin        string
	SyncCalendar        bool
	SyncContacts        bool
	SyncIntervalMinutes int
	SyncMessageLimit    int
	AuthorizationMode   string
	DeviceCode          string
	UserCode            string
	DeviceInterval      time.Duration
	NextDevicePoll      time.Time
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

func (s *Service) StartMailOAuthDevice(
	ctx context.Context,
	principal model.Principal,
	providerID, existingAccountID string,
	input OAuthAccountInput,
) (OAuthStartResult, error) {
	return s.startMailOAuth(
		ctx, principal, providerID, existingAccountID, input, "", oauthModeDeviceCode,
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
	providerID = strings.ToLower(strings.TrimSpace(providerID))
	if providerID != mailoauth.Gmail && providerID != mailoauth.Microsoft {
		return OAuthStartResult{}, invalidField("provider", "Choose Gmail or Microsoft 365 / Outlook.")
	}
	deviceCode := authorizationMode == oauthModeDeviceCode
	manualCode := authorizationMode == oauthModeAuthorizationCodeManual
	if deviceCode && providerID != mailoauth.Microsoft {
		return OAuthStartResult{}, invalidField("provider", "Device authorization is only available for Microsoft 365 / Outlook.")
	}
	if s.oauthCompletionInProgress(ownerID(principal)) {
		return OAuthStartResult{}, oauthCompletionInProgressError()
	}
	name := strings.TrimSpace(input.Name)
	email := strings.TrimSpace(input.Email)
	accent := strings.TrimSpace(input.Accent)
	accountID := strings.TrimSpace(existingAccountID)
	syncCalendar, syncContacts := false, false
	fallbackSyncInterval := defaultMailSyncMinutes
	fallbackSyncLimit := defaultMessagesPerRun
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
			fallbackSyncInterval = connection.SyncIntervalMinutes
			fallbackSyncLimit = firstPositive(connection.SyncMessageLimit, defaultMessagesPerRun)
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
	syncIntervalMinutes, syncMessageLimit, err := normalizeAccountSyncPolicy(
		input.SyncIntervalMinutes,
		input.SyncMessageLimit,
		fallbackSyncInterval,
		fallbackSyncLimit,
	)
	if err != nil {
		return OAuthStartResult{}, err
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
	oauthCapabilities := []string{"mail"}
	if syncCalendar {
		oauthCapabilities = append(oauthCapabilities, "calendar")
	}
	if syncContacts {
		oauthCapabilities = append(oauthCapabilities, "contacts")
	}
	now := s.clock()
	expiresAt := now.Add(oauthFlowLifetime)
	mode := authorizationMode
	verifier, nonce, authorizationURL := "", "", ""
	deviceAuthorization := mailoauth.DeviceAuthorization{}
	if deviceCode {
		deviceAuthorization, err = s.mailOAuth.StartDeviceAuthorizationForEmail(
			ctx, providerID, oauthCapabilities, email,
		)
		if err != nil {
			return OAuthStartResult{}, oauthDeviceStartError(err, providerID)
		}
		now = s.clock()
		expiresAt = now.Add(oauthFlowLifetime)
		authorizationURL = deviceAuthorization.VerificationURL
		if deviceAuthorization.ExpiresAt.Before(expiresAt) {
			expiresAt = deviceAuthorization.ExpiresAt
		}
	} else {
		verifier, _, err = mailoauth.NewPKCE()
		if err != nil {
			return OAuthStartResult{}, err
		}
		nonce, err = mailoauth.NewNonce()
		if err != nil {
			return OAuthStartResult{}, err
		}
		authorizationURL, err = s.mailOAuth.AuthorizationURLWithCapabilities(
			providerID, state, verifier, nonce, redirectURI, email, oauthCapabilities,
		)
		if err != nil {
			return OAuthStartResult{}, oauthStartError(err, providerID)
		}
	}

	flow := &mailOAuthFlow{
		ID: state, OwnerID: ownerID(principal), AccountID: accountID, Provider: providerID,
		Name: name, Email: email, Accent: accent, Proxy: proxyConfig, RedirectURI: redirectURI,
		Verifier: verifier, Nonce: nonce, ExpiresAt: expiresAt, Status: "pending",
		SyncCalendar: syncCalendar, SyncContacts: syncContacts,
		SyncIntervalMinutes: syncIntervalMinutes, SyncMessageLimit: syncMessageLimit,
		AuthorizationMode: mode, DeviceCode: deviceAuthorization.DeviceCode,
		UserCode: deviceAuthorization.UserCode, DeviceInterval: deviceAuthorization.Interval,
		NextDevicePoll: now.Add(deviceAuthorization.Interval),
	}
	s.oauthMu.Lock()
	s.pruneOAuthFlowsLocked(now)
	var replaced []*mailOAuthFlow
	for id, existing := range s.oauthFlows {
		if existing.OwnerID != ownerID(principal) {
			continue
		}
		if existing.Completing {
			s.oauthMu.Unlock()
			return OAuthStartResult{}, oauthCompletionInProgressError()
		}
		if existing.Status == "pending" {
			existing.Status = "cancelled"
			existing.InProgress = false
			delete(s.oauthFlows, id)
			replaced = append(replaced, existing)
		}
	}
	if len(s.oauthFlows) >= maxOAuthFlows {
		s.oauthMu.Unlock()
		return OAuthStartResult{}, apperrors.New(429, "OAUTH_FLOW_LIMIT", "Too many pending authorization requests. Finish or wait for them to expire.")
	}
	s.oauthFlows[state] = flow
	s.oauthMu.Unlock()

	for _, old := range replaced {
		s.stopOAuthDevicePoller(old.ID)
		s.publishOAuthFlowState(old.OwnerID, old.ID, "cancelled", old.AccountID, "")
		s.audit(ctx, principal, "account.oauth.cancel", "account", firstNonEmpty(old.AccountID, "new"), "cancelled", "")
	}
	if deviceCode {
		s.startOAuthDevicePoller(state)
	}
	s.audit(ctx, principal, "account.oauth.start", "account", firstNonEmpty(accountID, "new"), "started", "")
	result := OAuthStartResult{
		FlowID: state, AuthorizationURL: authorizationURL, ExpiresAt: flow.ExpiresAt,
	}
	if deviceCode {
		result.UserCode = deviceAuthorization.UserCode
		result.PollIntervalSeconds = durationSecondsCeil(deviceAuthorization.Interval)
	} else if manualCode {
		result.ManualAuthorizationCode = true
	}
	return result, nil
}

type CompleteOAuthAuthorizationCodeInput struct {
	Code string `json:"code"`
}

// CompleteMailOAuthAuthorizationCode completes a manual authorization-code
// flow. The authenticated user must own the pending flow; only the service
// exchanges the code using its PKCE verifier and nonce.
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
	code := strings.TrimSpace(input.Code)
	if code == "" {
		return OAuthFlowStatus{}, apperrors.WithDetails(
			apperrors.New(422, "OAUTH_AUTHORIZATION_CODE_REQUIRED", "Paste the authorization code from the mail provider."),
			map[string]string{"field": "code"},
		)
	}
	if len(code) > 16<<10 {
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
	if flow.Status != "pending" || flow.InProgress || now.After(flow.ExpiresAt) {
		s.oauthMu.Unlock()
		return OAuthFlowStatus{}, apperrors.New(409, "OAUTH_STATE_INVALID", "The authorization request is invalid, expired, or already completed.")
	}
	flow.InProgress = true
	flow.Completing = true
	copy := *flow
	s.oauthMu.Unlock()

	completeCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	token, err := s.mailOAuth.Exchange(completeCtx, copy.Provider, code, copy.RedirectURI, copy.Verifier, copy.Nonce)
	if err != nil {
		mapped := oauthExchangeError(err, copy.Provider)
		s.failOAuthFlow(flowID, mapped)
		return OAuthFlowStatus{}, mapped
	}
	if err := s.finishMailOAuthFlow(completeCtx, copy, token); err != nil {
		return OAuthFlowStatus{}, err
	}
	return s.mailOAuthFlowStatus(principal, flowID)
}

func (s *Service) GetMailOAuthStatus(ctx context.Context, principal model.Principal, flowID string) (OAuthFlowStatus, error) {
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
	expired := flow.Status == "pending" && !flow.InProgress && now.After(flow.ExpiresAt)
	s.oauthMu.Unlock()
	if expired {
		s.failOAuthFlow(flowID, apperrors.New(
			409,
			"OAUTH_STATE_INVALID",
			"The authorization request expired before it completed.",
		))
		return s.mailOAuthFlowStatus(principal, flowID)
	}

	// The background poller owns provider polling. This synchronous path
	// remains the recovery path when an older client or a status request
	// reaches the API after a poll is due.
	s.pollMailOAuthDevice(ctx, flowID)
	return s.mailOAuthFlowStatus(principal, flowID)
}

func (s *Service) startOAuthDevicePoller(flowID string) {
	s.oauthPollerMu.Lock()
	if s.oauthPollerClosed {
		s.oauthPollerMu.Unlock()
		return
	}
	s.oauthPollerWait.Add(1)
	flowContext, cancel := context.WithCancel(s.oauthPollerContext)
	s.oauthFlowCancels[flowID] = cancel
	s.oauthPollerMu.Unlock()

	go func() {
		defer func() {
			s.oauthPollerMu.Lock()
			workerCancel := s.oauthFlowCancels[flowID]
			delete(s.oauthFlowCancels, flowID)
			s.oauthPollerMu.Unlock()
			if workerCancel != nil {
				workerCancel()
			}
			s.oauthPollerWait.Done()
		}()
		s.runOAuthDevicePoller(flowContext, flowID)
	}()
}

func (s *Service) stopOAuthDevicePoller(flowID string) {
	s.oauthPollerMu.Lock()
	cancel := s.oauthFlowCancels[flowID]
	delete(s.oauthFlowCancels, flowID)
	s.oauthPollerMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Service) runOAuthDevicePoller(ctx context.Context, flowID string) {
	for {
		delay, active := s.nextOAuthDevicePoll(flowID)
		if !active {
			return
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-timer.C:
		}
		s.pollMailOAuthDevice(ctx, flowID)
	}
}

func (s *Service) nextOAuthDevicePoll(flowID string) (time.Duration, bool) {
	now := s.clock()
	s.oauthMu.Lock()
	flow := s.oauthFlows[flowID]
	if flow == nil ||
		flow.Status != "pending" ||
		flow.AuthorizationMode != oauthModeDeviceCode {
		s.oauthMu.Unlock()
		return 0, false
	}
	if !flow.InProgress && now.After(flow.ExpiresAt) {
		s.oauthMu.Unlock()
		s.failOAuthFlow(flowID, apperrors.New(
			409,
			"OAUTH_STATE_INVALID",
			"The authorization request expired before it completed.",
		))
		return 0, false
	}
	delay := flow.NextDevicePoll.Sub(now)
	if flow.InProgress {
		delay = time.Second
	}
	if delay < 0 {
		delay = 0
	}
	s.oauthMu.Unlock()
	return delay, true
}

func (s *Service) pollMailOAuthDevice(parent context.Context, flowID string) {
	now := s.clock()
	s.oauthMu.Lock()
	flow := s.oauthFlows[flowID]
	if flow == nil ||
		flow.Status != "pending" ||
		flow.AuthorizationMode != oauthModeDeviceCode ||
		flow.InProgress ||
		now.Before(flow.NextDevicePoll) ||
		now.After(flow.ExpiresAt) {
		s.oauthMu.Unlock()
		return
	}
	flow.InProgress = true
	copy := *flow
	s.oauthMu.Unlock()

	completeCtx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	token, providerStatus, err := s.mailOAuth.PollDeviceAuthorization(completeCtx, copy.Provider, copy.DeviceCode)
	if err == nil && providerStatus == "authorized" {
		if !s.beginOAuthCompletion(flowID) {
			return
		}
		_ = s.finishMailOAuthFlow(completeCtx, copy, token)
		return
	}

	if err != nil {
		var oauthErr *mailoauth.Error
		if errors.As(err, &oauthErr) {
			s.failOAuthFlow(flowID, oauthDeviceError(err, copy.Provider))
			return
		}
	}

	now = s.clock()
	s.oauthMu.Lock()
	current := s.oauthFlows[flowID]
	if current != nil && current.Status == "pending" {
		current.InProgress = false
		if providerStatus == "slow_down" {
			current.DeviceInterval += 5 * time.Second
			if current.DeviceInterval > oauthFlowLifetime {
				current.DeviceInterval = oauthFlowLifetime
			}
		}
		current.NextDevicePoll = now.Add(current.DeviceInterval)
	}
	s.oauthMu.Unlock()
}

func (s *Service) beginOAuthCompletion(flowID string) bool {
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	flow := s.oauthFlows[flowID]
	if flow == nil || flow.Status != "pending" || !flow.InProgress || flow.Completing {
		return false
	}
	flow.Completing = true
	return true
}

func (s *Service) mailOAuthFlowStatus(principal model.Principal, flowID string) (OAuthFlowStatus, error) {
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	flow := s.oauthFlows[flowID]
	if flow == nil || flow.OwnerID != ownerID(principal) {
		return OAuthFlowStatus{}, apperrors.ErrNotFound
	}
	return s.oauthFlowStatusLocked(flow, s.clock()), nil
}

func (s *Service) oauthFlowStatusLocked(flow *mailOAuthFlow, now time.Time) OAuthFlowStatus {
	result := OAuthFlowStatus{
		FlowID: flow.ID, Status: flow.Status, AccountID: flow.AccountID,
		ErrorCode: flow.ErrorCode, ErrorMessage: flow.ErrorText,
	}
	if flow.Status == "pending" && flow.AuthorizationMode == oauthModeDeviceCode {
		delay := flow.DeviceInterval
		if !flow.InProgress {
			delay = flow.NextDevicePoll.Sub(now)
			if delay <= 0 {
				delay = time.Second
			}
		}
		result.PollIntervalSeconds = durationSecondsCeil(delay)
	}
	return result
}

func (s *Service) CancelMailOAuth(ctx context.Context, principal model.Principal, flowID string) error {
	if principal.Kind != "user" {
		return apperrors.ErrForbidden
	}
	s.oauthMu.Lock()
	flow, exists := s.oauthFlows[strings.TrimSpace(flowID)]
	if !exists || flow.OwnerID != ownerID(principal) {
		s.oauthMu.Unlock()
		return apperrors.ErrNotFound
	}
	if flow.Completing {
		s.oauthMu.Unlock()
		return apperrors.New(409, "OAUTH_FLOW_IN_PROGRESS", "The authorization is already being completed.")
	}
	owner := flow.OwnerID
	id := flow.ID
	accountID := flow.AccountID
	delete(s.oauthFlows, flow.ID)
	s.oauthMu.Unlock()
	s.stopOAuthDevicePoller(id)
	s.audit(ctx, principal, "account.oauth.cancel", "account", firstNonEmpty(accountID, "new"), "cancelled", "")
	s.publishOAuthFlowState(owner, id, "cancelled", accountID, "")
	return nil
}

// CancelMailOAuthWindow invalidates an authorization flow after its managed
// desktop browser window closes. The flow ID is an unguessable callback state
// known only to the desktop bridge and the browser window.
func (s *Service) CancelMailOAuthWindow(flowID string) {
	flowID = strings.TrimSpace(flowID)
	s.oauthMu.Lock()
	flow := s.oauthFlows[flowID]
	if flow == nil || flow.Status != "pending" || flow.InProgress || flow.Completing {
		s.oauthMu.Unlock()
		return
	}
	flow.Status = "cancelled"
	flow.InProgress = false
	flow.Completing = false
	principal := model.Principal{
		Kind: "user", ID: flow.OwnerID, OwnerID: flow.OwnerID, Role: model.RoleAdmin,
	}
	targetID := firstNonEmpty(flow.AccountID, "new")
	s.oauthMu.Unlock()
	s.stopOAuthDevicePoller(flowID)
	s.audit(context.Background(), principal, "account.oauth.cancel", "account", targetID, "cancelled", "")
	s.publishOAuthFlow(flowID)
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
	if flow.AuthorizationMode != oauthModeAuthorizationCode {
		return apperrors.New(409, "OAUTH_STATE_INVALID", "This authorization does not use a browser callback.")
	}
	callback, err := url.Parse(flow.RedirectURI)
	if err != nil || (callback.Scheme != "http" && callback.Scheme != "https") {
		return apperrors.New(409, "OAUTH_STATE_INVALID", "This authorization requires a public callback page.")
	}
	callbackHost := callback.Hostname()
	if callback.Scheme == "http" && callbackHost != "localhost" && callbackHost != "127.0.0.1" && callbackHost != "::1" {
		return apperrors.New(409, "OAUTH_STATE_INVALID", "This authorization requires a public callback page.")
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
	if !exists || flow.AuthorizationMode != oauthModeAuthorizationCode ||
		flow.Status != "pending" || flow.InProgress || now.After(flow.ExpiresAt) {
		s.oauthMu.Unlock()
		return apperrors.New(400, "OAUTH_STATE_INVALID", "The authorization request is invalid, expired, or already completed.")
	}
	flow.InProgress = true
	flow.Completing = true
	copy := *flow
	s.oauthMu.Unlock()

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
	return s.finishMailOAuthFlow(completeCtx, copy, token)
}

func (s *Service) finishMailOAuthFlow(
	ctx context.Context,
	flow mailOAuthFlow,
	token mailoauth.Token,
) error {
	principal := model.Principal{Kind: "user", ID: flow.OwnerID, OwnerID: flow.OwnerID, Role: model.RoleAdmin}
	if flow.Name == "" {
		flow.Name = oauthIdentityName(token.Identity, flow.Provider)
	}
	connectionSettings, err := s.mailOAuth.Connection(flow.Provider, token.Identity.Email)
	if err != nil {
		mapped := oauthStartError(err, flow.Provider)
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
		current.InProgress = false
		current.Completing = false
		current.ErrorCode = ""
		current.ErrorText = ""
	}
	s.oauthMu.Unlock()
	s.publishOAuthFlow(flow.ID)
	s.stopOAuthDevicePoller(flow.ID)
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
	flow := s.oauthFlows[state]
	changed := flow != nil && flow.Status == "pending"
	owner, flowID := "", ""
	if changed {
		flow.Status = "failed"
		flow.ErrorCode = code
		flow.ErrorText = message
		flow.InProgress = false
		flow.Completing = false
		owner, flowID = flow.OwnerID, flow.ID
	}
	s.oauthMu.Unlock()
	if changed {
		s.publishOAuthFlowState(owner, flowID, "failed", "", code)
		s.stopOAuthDevicePoller(flowID)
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
	s.publishOAuthFlowState(owner, id, status, accountID, errorCode)
}

func (s *Service) publishOAuthFlowState(owner, flowID, status, accountID, errorCode string) {
	if owner == "" || flowID == "" {
		return
	}
	data := map[string]string{
		"flowId": flowID,
		"status": status,
	}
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

func oauthDeviceStartError(err error, provider string) error {
	return mapOAuthProviderError(
		err,
		provider,
		apperrors.New(502, "OAUTH_START_FAILED", "The mail provider could not start device authorization."),
	)
}

func oauthDeviceError(err error, provider string) error {
	return mapOAuthProviderError(
		err,
		provider,
		apperrors.New(502, "OAUTH_EXCHANGE_FAILED", "The mail provider did not complete authorization."),
	)
}

func durationSecondsCeil(value time.Duration) int {
	if value <= 0 {
		return 1
	}
	seconds := int((value + time.Second - 1) / time.Second)
	if seconds < 1 {
		return 1
	}
	return seconds
}

func oauthExchangeError(err error, provider string) error {
	return mapOAuthProviderError(
		err,
		provider,
		apperrors.New(502, "OAUTH_EXCHANGE_FAILED", "The mail provider did not complete authorization."),
	)
}

func mapOAuthProviderError(err error, provider string, fallback *apperrors.Error) error {
	var oauthErr *mailoauth.Error
	if !errors.As(err, &oauthErr) {
		return apperrors.WithDetails(
			apperrors.New(503, "OAUTH_PROVIDER_UNAVAILABLE", "The mail provider is temporarily unavailable."),
			map[string]string{"provider": provider},
		)
	}
	details := map[string]string{"provider": provider}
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
			apperrors.New(409, "OAUTH_CLIENT_CONFIGURATION", "The mail provider rejected the OAuth application configuration or supported account type."),
			details,
		)
	case "AADSTS70011":
		return apperrors.WithDetails(
			apperrors.New(409, "OAUTH_CLIENT_CONFIGURATION", "The mail provider rejected one of the configured OAuth scopes."),
			details,
		)
	}
	switch oauthErr.Code {
	case "not_configured":
		return oauthStartError(err, provider)
	case "unsupported_provider":
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "provider"})
	case "access_denied", "authorization_declined":
		return apperrors.WithDetails(
			apperrors.New(403, "OAUTH_DENIED", "Authorization was declined at the mail provider."),
			details,
		)
	case "invalid_client", "unauthorized_client":
		return apperrors.WithDetails(
			apperrors.New(409, "OAUTH_CLIENT_CONFIGURATION", "The mail provider rejected the OAuth application configuration."),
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
			apperrors.New(502, "OAUTH_IDENTITY_FAILED", "The signed-in mailbox identity could not be verified."),
			details,
		)
	case "refresh_token_missing":
		return apperrors.WithDetails(
			apperrors.New(502, "OAUTH_TOKEN_RESPONSE_INVALID", "The mail provider did not return the credentials required for a reusable connection."),
			details,
		)
	case "temporarily_unavailable":
		return apperrors.WithDetails(
			apperrors.New(503, "OAUTH_PROVIDER_UNAVAILABLE", "The mail provider is temporarily unavailable."),
			details,
		)
	}
	if oauthErr.HTTPStatus == http.StatusTooManyRequests || oauthErr.HTTPStatus >= http.StatusInternalServerError {
		return apperrors.WithDetails(
			apperrors.New(503, "OAUTH_PROVIDER_UNAVAILABLE", "The mail provider is temporarily unavailable."),
			details,
		)
	}
	return apperrors.WithDetails(fallback, details)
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
