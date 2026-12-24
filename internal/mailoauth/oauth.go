package mailoauth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	Gmail     = "gmail"
	Microsoft = "microsoft"

	maxOAuthResponseBytes = 1 << 20

	// ManualAuthorizationCodeRedirectURI has no callback listener. A system
	// browser leaves the authorization code in its address bar so an
	// installation without a public callback can return it to OpenMailX.
	ManualAuthorizationCodeRedirectURI = "http://localhost:53682/oauth/callback"

	// Gmail native clients use an RFC 8252 loopback IP redirect. Like the
	// Microsoft fallback below, no listener is started for this address.
	GmailManualAuthorizationCodeRedirectURI = "http://127.0.0.1:53682/oauth/callback"
)

const (
	gmailAuthorizeURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	gmailTokenURL      = "https://oauth2.googleapis.com/token"
	gmailJWKSURL       = "https://www.googleapis.com/oauth2/v3/certs"
	gmailScopes        = "openid email https://mail.google.com/"
	gmailCalendarScope = "https://www.googleapis.com/auth/calendar.readonly"
	gmailContactsScope = "https://www.googleapis.com/auth/contacts.readonly"

	microsoftAuthorizeTemplate = "https://login.microsoftonline.com/%s/oauth2/v2.0/authorize"
	microsoftDeviceURLTemplate = "https://login.microsoftonline.com/%s/oauth2/v2.0/devicecode"
	microsoftTokenTemplate     = "https://login.microsoftonline.com/%s/oauth2/v2.0/token"
	microsoftJWKSTemplate      = "https://login.microsoftonline.com/%s/discovery/v2.0/keys"
	microsoftScopes            = "offline_access openid email profile https://outlook.office.com/IMAP.AccessAsUser.All https://outlook.office.com/SMTP.Send"
	microsoftCalendarScope     = "https://graph.microsoft.com/Calendars.Read"
	microsoftContactsScope     = "https://graph.microsoft.com/Contacts.Read"
)

var ErrReauthenticationRequired = errors.New("mail provider authorization must be renewed")

type ProviderEndpoints struct {
	AuthorizationURL string
	DeviceCodeURL    string
	TokenURL         string
	JWKSURL          string
	IMAPHost         string
	IMAPPort         int
	IMAPSecurity     string
	SMTPHost         string
	SMTPPort         int
	SMTPSecurity     string
}

type ProviderConfig struct {
	ClientID     string
	ClientSecret string
	Tenant       string
	Endpoints    ProviderEndpoints
}

type Config struct {
	Gmail       ProviderConfig
	Microsoft   ProviderConfig
	CallbackURL string
	HTTPClient  *http.Client
	Clock       func() time.Time
}

type ProviderStatus struct {
	ID                         string   `json:"id"`
	Label                      string   `json:"label"`
	Configured                 bool     `json:"configured"`
	AuthorizationCodeAvailable bool     `json:"authorizationCodeAvailable"`
	AuthorizationModes         []string `json:"authorizationModes"`
	SyncCapabilities           []string `json:"syncCapabilities"`
}

type Connection struct {
	IMAPHost     string
	IMAPPort     int
	IMAPSecurity string
	SMTPHost     string
	SMTPPort     int
	SMTPSecurity string
}

type Token struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	Identity     Identity
}

type DeviceAuthorization struct {
	DeviceCode      string
	UserCode        string
	VerificationURL string
	ExpiresAt       time.Time
	Interval        time.Duration
	Message         string
}

type Identity struct {
	Subject  string
	Email    string
	Username string
	Name     string
}

type Error struct {
	Code         string
	ProviderCode string
	Provider     string
	Description  string
	HTTPStatus   int
}

func (e *Error) Error() string {
	code := e.Code
	if e.ProviderCode != "" {
		code += "/" + e.ProviderCode
	}
	if e.Description != "" {
		return fmt.Sprintf("%s OAuth error %s: %s", e.Provider, code, e.Description)
	}
	return fmt.Sprintf("%s OAuth error %s", e.Provider, code)
}

func newOAuthError(provider, code, description string, status int) *Error {
	description = strings.TrimSpace(description)
	return &Error{
		Code:         code,
		ProviderCode: providerErrorCode(provider, description),
		Provider:     provider,
		Description:  description,
		HTTPStatus:   status,
	}
}

func providerErrorCode(provider, description string) string {
	if provider != Microsoft {
		return ""
	}
	start := strings.Index(description, "AADSTS")
	if start < 0 {
		return ""
	}
	end := start + len("AADSTS")
	digitStart := end
	for end < len(description) && end-digitStart < 10 &&
		description[end] >= '0' && description[end] <= '9' {
		end++
	}
	if end-digitStart < 5 {
		return ""
	}
	return description[start:end]
}

func IsReauthenticationRequired(err error) bool {
	if errors.Is(err, ErrReauthenticationRequired) {
		return true
	}
	var oauthErr *Error
	if !errors.As(err, &oauthErr) {
		return false
	}
	switch oauthErr.Code {
	case "invalid_grant", "interaction_required", "consent_required", "login_required":
		return true
	default:
		return false
	}
}

type provider struct {
	id             string
	label          string
	clientID       string
	clientSecret   string
	authorizeURL   string
	deviceCodeURL  string
	tokenURL       string
	jwksURL        string
	scopes         string
	connection     Connection
	imapOverridden bool
	smtpOverridden bool
}

type Manager struct {
	client      *http.Client
	now         func() time.Time
	providers   map[string]provider
	callbackURL string
}

func New(config Config) *Manager {
	now := config.Clock
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	tenant := strings.TrimSpace(config.Microsoft.Tenant)
	if tenant == "" {
		tenant = "common"
	}

	gmail := providerWithDefaults(Gmail, "Gmail", provider{
		id: Gmail, label: "Gmail", clientID: strings.TrimSpace(config.Gmail.ClientID),
		clientSecret: strings.TrimSpace(config.Gmail.ClientSecret),
		authorizeURL: gmailAuthorizeURL, tokenURL: gmailTokenURL, jwksURL: gmailJWKSURL, scopes: gmailScopes,
		connection: Connection{
			IMAPHost: "imap.gmail.com", IMAPPort: 993, IMAPSecurity: "tls",
			SMTPHost: "smtp.gmail.com", SMTPPort: 465, SMTPSecurity: "tls",
		},
	}, config.Gmail.Endpoints)
	microsoft := providerWithDefaults(Microsoft, "Microsoft 365 / Outlook", provider{
		id: Microsoft, label: "Microsoft 365 / Outlook", clientID: strings.TrimSpace(config.Microsoft.ClientID),
		clientSecret:  strings.TrimSpace(config.Microsoft.ClientSecret),
		authorizeURL:  fmt.Sprintf(microsoftAuthorizeTemplate, tenant),
		deviceCodeURL: fmt.Sprintf(microsoftDeviceURLTemplate, tenant),
		tokenURL:      fmt.Sprintf(microsoftTokenTemplate, tenant),
		jwksURL:       fmt.Sprintf(microsoftJWKSTemplate, tenant), scopes: microsoftScopes,
		connection: Connection{
			IMAPHost: "outlook.office365.com", IMAPPort: 993, IMAPSecurity: "tls",
			SMTPHost: "smtp.office365.com", SMTPPort: 587, SMTPSecurity: "starttls",
		},
	}, config.Microsoft.Endpoints)
	return &Manager{
		client: client,
		now:    now,
		providers: map[string]provider{
			Gmail:     gmail,
			Microsoft: microsoft,
		},
		callbackURL: strings.TrimSpace(config.CallbackURL),
	}
}

func providerWithDefaults(id, label string, defaults provider, overrides ProviderEndpoints) provider {
	result := defaults
	result.id = id
	result.label = label
	if overrides.AuthorizationURL != "" {
		result.authorizeURL = overrides.AuthorizationURL
	}
	if overrides.DeviceCodeURL != "" {
		result.deviceCodeURL = overrides.DeviceCodeURL
	}
	if overrides.TokenURL != "" {
		result.tokenURL = overrides.TokenURL
	}
	if overrides.JWKSURL != "" {
		result.jwksURL = overrides.JWKSURL
	}
	if overrides.IMAPHost != "" {
		result.connection.IMAPHost = overrides.IMAPHost
		result.imapOverridden = true
	}
	if overrides.IMAPPort > 0 {
		result.connection.IMAPPort = overrides.IMAPPort
	}
	if overrides.IMAPSecurity != "" {
		result.connection.IMAPSecurity = overrides.IMAPSecurity
	}
	if overrides.SMTPHost != "" {
		result.connection.SMTPHost = overrides.SMTPHost
		result.smtpOverridden = true
	}
	if overrides.SMTPPort > 0 {
		result.connection.SMTPPort = overrides.SMTPPort
	}
	if overrides.SMTPSecurity != "" {
		result.connection.SMTPSecurity = overrides.SMTPSecurity
	}
	return result
}

func (m *Manager) Statuses() []ProviderStatus {
	capabilities := []string{"calendar", "contacts"}
	if m == nil {
		return []ProviderStatus{
			{ID: Gmail, Label: "Gmail", Configured: false, AuthorizationCodeAvailable: true, AuthorizationModes: []string{"authorization_code"}, SyncCapabilities: capabilities},
			{
				ID: Microsoft, Label: "Microsoft 365 / Outlook", Configured: false,
				AuthorizationCodeAvailable: true, AuthorizationModes: []string{"authorization_code", "device_code"},
				SyncCapabilities: capabilities,
			},
		}
	}
	gmail := m.providers[Gmail]
	microsoft := m.providers[Microsoft]
	return []ProviderStatus{
		{
			ID: Gmail, Label: gmail.label, Configured: gmail.clientID != "",
			AuthorizationCodeAvailable: true, AuthorizationModes: []string{"authorization_code"},
			SyncCapabilities: capabilities,
		},
		{
			ID: Microsoft, Label: microsoft.label, Configured: microsoft.clientID != "",
			AuthorizationCodeAvailable: true, AuthorizationModes: []string{"authorization_code", "device_code"},
			SyncCapabilities: capabilities,
		},
	}
}

func (m *Manager) CallbackURL() string {
	if m == nil {
		return ""
	}
	return m.callbackURL
}

func (m *Manager) Connection(providerID, email string) (Connection, error) {
	p, err := m.provider(providerID)
	if err != nil {
		return Connection{}, err
	}
	result := p.connection
	if providerID == Microsoft && !p.smtpOverridden && isConsumerMicrosoftAddress(email) {
		result.SMTPHost = "smtp-mail.outlook.com"
	}
	return result, nil
}

func isConsumerMicrosoftAddress(email string) bool {
	at := strings.LastIndex(strings.ToLower(strings.TrimSpace(email)), "@")
	if at < 0 {
		return false
	}
	switch strings.TrimSpace(strings.ToLower(email[at+1:])) {
	case "outlook.com", "hotmail.com", "live.com", "msn.com":
		return true
	default:
		return false
	}
}

func NewPKCE() (verifier, challenge string, err error) {
	random := make([]byte, 64)
	if _, err = randRead(random); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(random)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func NewNonce() (string, error) {
	random := make([]byte, 32)
	if _, err := randRead(random); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(random), nil
}

func (m *Manager) AuthorizationURL(providerID, state, verifier, nonce, redirectURI, loginHint string) (string, error) {
	return m.AuthorizationURLWithCapabilities(providerID, state, verifier, nonce, redirectURI, loginHint, nil)
}

func (m *Manager) AuthorizationURLWithCapabilities(
	providerID, state, verifier, nonce, redirectURI, loginHint string,
	capabilities []string,
) (string, error) {
	p, err := m.provider(providerID)
	if err != nil {
		return "", err
	}
	if err := m.requireConfigured(p); err != nil {
		return "", err
	}
	if strings.TrimSpace(state) == "" || strings.TrimSpace(nonce) == "" {
		return "", errors.New("OAuth state and nonce are required")
	}
	if err := validatePKCEVerifier(verifier); err != nil {
		return "", err
	}
	parsedRedirect, err := validateRedirectURI(redirectURI)
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(p.authorizeURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("OAuth authorization endpoint is invalid")
	}
	sum := sha256.Sum256([]byte(verifier))
	query := parsed.Query()
	query.Set("response_type", "code")
	query.Set("client_id", p.clientID)
	query.Set("redirect_uri", parsedRedirect.String())
	query.Set("scope", scopesWithCapabilities(p, capabilities))
	query.Set("state", state)
	query.Set("nonce", nonce)
	query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	query.Set("code_challenge_method", "S256")
	if loginHint != "" {
		query.Set("login_hint", loginHint)
	}
	if providerID == Gmail {
		query.Set("access_type", "offline")
		query.Set("prompt", "consent")
	} else {
		query.Set("prompt", "select_account")
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func (m *Manager) Exchange(ctx context.Context, providerID, code, redirectURI, verifier, nonce string) (Token, error) {
	p, err := m.provider(providerID)
	if err != nil {
		return Token{}, err
	}
	if err := m.requireConfigured(p); err != nil {
		return Token{}, err
	}
	if strings.TrimSpace(code) == "" {
		return Token{}, errors.New("OAuth authorization code is required")
	}
	if strings.TrimSpace(nonce) == "" {
		return Token{}, &Error{
			Code: "invalid_token", Provider: providerID,
			Description: "identity token nonce is required for authorization-code exchange",
		}
	}
	if err := validatePKCEVerifier(verifier); err != nil {
		return Token{}, err
	}
	if _, err := validateRedirectURI(redirectURI); err != nil {
		return Token{}, err
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {p.clientID},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}
	if p.clientSecret != "" {
		form.Set("client_secret", p.clientSecret)
	}
	response, err := m.requestToken(ctx, p, form)
	if err != nil {
		return Token{}, err
	}
	return m.tokenFromResponse(ctx, providerID, p, response, nonce)
}

func (m *Manager) StartDeviceAuthorization(
	ctx context.Context,
	providerID string,
	capabilities []string,
) (DeviceAuthorization, error) {
	return m.StartDeviceAuthorizationForEmail(ctx, providerID, capabilities, "")
}

// StartDeviceAuthorizationForEmail starts Microsoft's device authorization
// grant and optionally pre-fills the sign-in page with loginHint.
func (m *Manager) StartDeviceAuthorizationForEmail(
	ctx context.Context,
	providerID string,
	capabilities []string,
	loginHint string,
) (DeviceAuthorization, error) {
	p, err := m.provider(providerID)
	if err != nil {
		return DeviceAuthorization{}, err
	}
	if err := m.requireConfigured(p); err != nil {
		return DeviceAuthorization{}, err
	}
	if p.id != Microsoft || strings.TrimSpace(p.deviceCodeURL) == "" {
		return DeviceAuthorization{}, &Error{
			Code: "unsupported_provider", Provider: providerID,
			Description: "device authorization is only available for Microsoft",
		}
	}
	form := url.Values{
		"client_id": {p.clientID},
		"scope":     {scopesWithCapabilities(p, capabilities)},
	}
	loginHint = strings.TrimSpace(loginHint)
	if loginHint != "" && len(loginHint) <= 320 && !strings.ContainsAny(loginHint, "\r\n\x00") {
		form.Set("login_hint", loginHint)
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		p.deviceCodeURL,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return DeviceAuthorization{}, fmt.Errorf("building Microsoft device authorization request: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := m.client.Do(request)
	if err != nil {
		return DeviceAuthorization{}, fmt.Errorf("requesting Microsoft device authorization: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxOAuthResponseBytes+1))
	if err != nil {
		return DeviceAuthorization{}, fmt.Errorf("reading Microsoft device authorization response: %w", err)
	}
	if len(body) > maxOAuthResponseBytes {
		return DeviceAuthorization{}, errors.New("Microsoft device authorization response is too large")
	}
	var payload struct {
		DeviceCode       string `json:"device_code"`
		UserCode         string `json:"user_code"`
		VerificationURI  string `json:"verification_uri"`
		ExpiresIn        int64  `json:"expires_in"`
		Interval         int64  `json:"interval"`
		Message          string `json:"message"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return DeviceAuthorization{}, &Error{
			Code: "invalid_response", Provider: providerID,
			Description: "device authorization endpoint returned invalid JSON", HTTPStatus: response.StatusCode,
		}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 || payload.Error != "" {
		code := strings.TrimSpace(payload.Error)
		if code == "" {
			code = "device_authorization_failed"
		}
		return DeviceAuthorization{}, newOAuthError(
			providerID, code, payload.ErrorDescription, response.StatusCode,
		)
	}
	verification, err := url.Parse(strings.TrimSpace(payload.VerificationURI))
	if err != nil || !validDeviceVerificationURL(verification) {
		return DeviceAuthorization{}, &Error{
			Code: "invalid_response", Provider: providerID,
			Description: "device authorization verification URL is invalid", HTTPStatus: response.StatusCode,
		}
	}
	if strings.TrimSpace(payload.DeviceCode) == "" ||
		strings.TrimSpace(payload.UserCode) == "" ||
		payload.ExpiresIn < 60 ||
		payload.ExpiresIn > 3600 {
		return DeviceAuthorization{}, &Error{
			Code: "invalid_response", Provider: providerID,
			Description: "device authorization response is incomplete", HTTPStatus: response.StatusCode,
		}
	}
	interval := payload.Interval
	if interval < 1 {
		interval = 5
	}
	if interval > payload.ExpiresIn {
		interval = payload.ExpiresIn
	}
	return DeviceAuthorization{
		DeviceCode: payload.DeviceCode, UserCode: payload.UserCode,
		VerificationURL: verification.String(),
		ExpiresAt:       m.now().Add(time.Duration(payload.ExpiresIn) * time.Second),
		Interval:        time.Duration(interval) * time.Second,
		Message:         strings.TrimSpace(payload.Message),
	}, nil
}

func validDeviceVerificationURL(verification *url.URL) bool {
	if verification == nil ||
		verification.Scheme != "https" ||
		verification.User != nil ||
		verification.Port() != "" ||
		verification.RawQuery != "" ||
		verification.Fragment != "" {
		return false
	}
	switch strings.ToLower(verification.Hostname()) {
	case "microsoft.com":
		return verification.EscapedPath() == "/devicelogin"
	case "login.microsoft.com":
		return verification.EscapedPath() == "/device"
	default:
		return false
	}
}

// PollDeviceAuthorization returns a provider status such as
// authorization_pending or slow_down without treating it as a terminal error.
func (m *Manager) PollDeviceAuthorization(
	ctx context.Context,
	providerID, deviceCode string,
) (Token, string, error) {
	p, err := m.provider(providerID)
	if err != nil {
		return Token{}, "", err
	}
	if err := m.requireConfigured(p); err != nil {
		return Token{}, "", err
	}
	if p.id != Microsoft {
		return Token{}, "", &Error{Code: "unsupported_provider", Provider: providerID}
	}
	if strings.TrimSpace(deviceCode) == "" {
		return Token{}, "", errors.New("Microsoft device code is required")
	}
	form := url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"client_id":   {p.clientID},
		"device_code": {deviceCode},
	}
	// Public clients omit client_secret. Self-hosted confidential registrations
	// can provide one without forcing desktop builds to embed a secret.
	if p.clientSecret != "" {
		form.Set("client_secret", p.clientSecret)
	}
	response, err := m.requestToken(ctx, p, form)
	if err != nil {
		var oauthErr *Error
		if errors.As(err, &oauthErr) {
			if oauthErr.Code == "authorization_pending" || oauthErr.Code == "slow_down" {
				return Token{}, oauthErr.Code, nil
			}
			if oauthErr.Code == "temporarily_unavailable" ||
				oauthErr.HTTPStatus == http.StatusTooManyRequests ||
				oauthErr.HTTPStatus >= http.StatusInternalServerError {
				return Token{}, "temporarily_unavailable", nil
			}
		}
		return Token{}, "", err
	}
	token, err := m.tokenFromResponse(ctx, providerID, p, response, "")
	return token, "authorized", err
}

func (m *Manager) tokenFromResponse(
	ctx context.Context,
	providerID string,
	p provider,
	response tokenResponse,
	nonce string,
) (Token, error) {
	if response.RefreshToken == "" {
		return Token{}, &Error{
			Code: "refresh_token_missing", Provider: providerID,
			Description: "the provider did not return an offline refresh token",
		}
	}
	if response.IDToken == "" {
		return Token{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token is missing"}
	}
	identity, err := m.identityFromToken(ctx, providerID, p, response.IDToken, nonce)
	if err != nil {
		return Token{}, err
	}
	return Token{
		AccessToken: response.AccessToken, RefreshToken: response.RefreshToken,
		ExpiresAt: tokenExpiry(m.now(), response.ExpiresIn), Identity: identity,
	}, nil
}

func (m *Manager) Refresh(ctx context.Context, providerID, refreshToken string) (Token, error) {
	p, err := m.provider(providerID)
	if err != nil {
		return Token{}, err
	}
	if err := m.requireConfigured(p); err != nil {
		return Token{}, err
	}
	if strings.TrimSpace(refreshToken) == "" {
		return Token{}, ErrReauthenticationRequired
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {p.clientID},
		"refresh_token": {refreshToken},
	}
	if p.clientSecret != "" {
		form.Set("client_secret", p.clientSecret)
	}
	response, err := m.requestToken(ctx, p, form)
	if err != nil {
		return Token{}, err
	}
	if response.RefreshToken == "" {
		response.RefreshToken = refreshToken
	}
	return Token{
		AccessToken: response.AccessToken, RefreshToken: response.RefreshToken,
		ExpiresAt: tokenExpiry(m.now(), response.ExpiresIn),
	}, nil
}

func scopesWithCapabilities(p provider, capabilities []string) string {
	scopes := []string{p.scopes}
	for _, capability := range capabilities {
		switch {
		case capability == "calendar" && p.id == Gmail:
			scopes = append(scopes, gmailCalendarScope)
		case capability == "contacts" && p.id == Gmail:
			scopes = append(scopes, gmailContactsScope)
		case capability == "calendar" && p.id == Microsoft:
			scopes = append(scopes, microsoftCalendarScope)
		case capability == "contacts" && p.id == Microsoft:
			scopes = append(scopes, microsoftContactsScope)
		}
	}
	return strings.Join(scopes, " ")
}

func (m *Manager) requestToken(ctx context.Context, p provider, form url.Values) (tokenResponse, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, fmt.Errorf("building %s OAuth token request: %w", p.id, err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := m.client.Do(request)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("requesting %s OAuth token: %w", p.id, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxOAuthResponseBytes+1))
	if err != nil {
		return tokenResponse{}, fmt.Errorf("reading %s OAuth token response: %w", p.id, err)
	}
	if len(body) > maxOAuthResponseBytes {
		return tokenResponse{}, fmt.Errorf("%s OAuth token response is too large", p.id)
	}
	var payload tokenResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return tokenResponse{}, &Error{Code: "invalid_response", Provider: p.id, Description: "token endpoint returned invalid JSON", HTTPStatus: response.StatusCode}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 || payload.Error != "" {
		code := strings.TrimSpace(payload.Error)
		if code == "" {
			code = "token_exchange_failed"
		}
		return tokenResponse{}, newOAuthError(
			p.id, code, payload.ErrorDescription, response.StatusCode,
		)
	}
	if payload.AccessToken == "" {
		return tokenResponse{}, &Error{Code: "invalid_response", Provider: p.id, Description: "access token is missing", HTTPStatus: response.StatusCode}
	}
	if payload.TokenType != "" && !strings.EqualFold(payload.TokenType, "Bearer") {
		return tokenResponse{}, &Error{Code: "invalid_response", Provider: p.id, Description: "token type is not Bearer", HTTPStatus: response.StatusCode}
	}
	return payload, nil
}

type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	IDToken          string `json:"id_token"`
	TokenType        string `json:"token_type"`
	ExpiresIn        int64  `json:"expires_in"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

type idTokenClaims struct {
	Issuer            string     `json:"iss"`
	Subject           string     `json:"sub"`
	Audience          stringList `json:"aud"`
	ExpiresAt         int64      `json:"exp"`
	NotBefore         int64      `json:"nbf"`
	Nonce             string     `json:"nonce"`
	Email             string     `json:"email"`
	PreferredUsername string     `json:"preferred_username"`
	UPN               string     `json:"upn"`
	Name              string     `json:"name"`
	EmailVerified     any        `json:"email_verified"`
}

type idTokenHeader struct {
	Algorithm string `json:"alg"`
	KeyID     string `json:"kid"`
}

type jsonWebKeySet struct {
	Keys []jsonWebKey `json:"keys"`
}

type jsonWebKey struct {
	KeyType string `json:"kty"`
	KeyID   string `json:"kid"`
	Use     string `json:"use"`
	Alg     string `json:"alg"`
	N       string `json:"n"`
	E       string `json:"e"`
}

type stringList []string

func (s *stringList) UnmarshalJSON(raw []byte) error {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		*s = []string{single}
		return nil
	}
	var multiple []string
	if err := json.Unmarshal(raw, &multiple); err != nil {
		return err
	}
	*s = multiple
	return nil
}

func (m *Manager) identityFromToken(ctx context.Context, providerID string, p provider, idToken, nonce string) (Identity, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token is malformed"}
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token header is malformed"}
	}
	var header idTokenHeader
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token header is invalid"}
	}
	if header.Algorithm != "RS256" || header.KeyID == "" || len(header.KeyID) > 256 {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token algorithm or key identifier is not allowed"}
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) == 0 {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token signature is malformed"}
	}
	if err := m.verifyIDTokenSignature(ctx, p, header, parts[0]+"."+parts[1], signature); err != nil {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token signature could not be verified"}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token payload is malformed"}
	}
	var claims idTokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token payload is invalid"}
	}
	if !validIssuer(providerID, claims.Issuer) {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token issuer does not match"}
	}
	if claims.Subject == "" || !containsString(claims.Audience, p.clientID) {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token subject or audience does not match"}
	}
	now := m.now()
	if claims.ExpiresAt == 0 || now.After(time.Unix(claims.ExpiresAt, 0).Add(30*time.Second)) {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token has expired"}
	}
	if claims.NotBefore != 0 && now.Add(30*time.Second).Before(time.Unix(claims.NotBefore, 0)) {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token is not active yet"}
	}
	if nonce != "" && claims.Nonce != nonce {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity token nonce does not match"}
	}
	if verified, ok := claims.EmailVerified.(bool); ok && !verified {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity email is not verified"}
	}
	email := strings.TrimSpace(claims.Email)
	if email == "" && strings.Contains(claims.PreferredUsername, "@") {
		email = strings.TrimSpace(claims.PreferredUsername)
	}
	if email == "" && strings.Contains(claims.UPN, "@") {
		email = strings.TrimSpace(claims.UPN)
	}
	if email == "" {
		return Identity{}, &Error{Code: "invalid_token", Provider: providerID, Description: "identity email is missing"}
	}
	username := strings.TrimSpace(claims.PreferredUsername)
	if username == "" {
		username = strings.TrimSpace(claims.UPN)
	}
	if username == "" {
		username = email
	}
	return Identity{
		Subject: claims.Subject, Email: email, Username: username, Name: strings.TrimSpace(claims.Name),
	}, nil
}

func (m *Manager) verifyIDTokenSignature(
	ctx context.Context,
	p provider,
	header idTokenHeader,
	signingInput string,
	signature []byte,
) error {
	if p.jwksURL == "" {
		return errors.New("identity token signing keys are not configured")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.jwksURL, nil)
	if err != nil {
		return fmt.Errorf("building identity token signing-key request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	response, err := m.client.Do(request)
	if err != nil {
		return fmt.Errorf("requesting identity token signing keys: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxOAuthResponseBytes+1))
	if err != nil {
		return fmt.Errorf("reading identity token signing keys: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("identity token signing-key endpoint returned HTTP %d", response.StatusCode)
	}
	if len(body) > maxOAuthResponseBytes {
		return errors.New("identity token signing-key response is too large")
	}
	var keySet jsonWebKeySet
	if err := json.Unmarshal(body, &keySet); err != nil {
		return fmt.Errorf("decoding identity token signing keys: %w", err)
	}
	digest := sha256.Sum256([]byte(signingInput))
	for _, key := range keySet.Keys {
		if key.KeyID != header.KeyID || key.KeyType != "RSA" ||
			(key.Use != "" && key.Use != "sig") || (key.Alg != "" && key.Alg != "RS256") {
			continue
		}
		modulusBytes, modulusErr := base64.RawURLEncoding.DecodeString(key.N)
		exponentBytes, exponentErr := base64.RawURLEncoding.DecodeString(key.E)
		if modulusErr != nil || exponentErr != nil || len(modulusBytes) == 0 || len(exponentBytes) == 0 {
			continue
		}
		modulus := new(big.Int).SetBytes(modulusBytes)
		exponent := new(big.Int).SetBytes(exponentBytes)
		if modulus.BitLen() < 2048 || modulus.BitLen() > 8192 ||
			exponent.BitLen() > 31 || !exponent.IsInt64() {
			continue
		}
		exp := exponent.Int64()
		if exp < 3 || exp > int64(^uint32(0)>>1) || exp%2 == 0 {
			continue
		}
		publicKey := &rsa.PublicKey{N: modulus, E: int(exp)}
		if rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signature) == nil {
			return nil
		}
	}
	return errors.New("no matching identity token signing key verified the signature")
}

func validIssuer(providerID, issuer string) bool {
	switch providerID {
	case Gmail:
		return issuer == "accounts.google.com" || issuer == "https://accounts.google.com"
	case Microsoft:
		return strings.HasPrefix(issuer, "https://login.microsoftonline.com/") ||
			strings.HasPrefix(issuer, "https://sts.windows.net/")
	default:
		return false
	}
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func tokenExpiry(now time.Time, seconds int64) time.Time {
	if seconds <= 0 {
		seconds = 3600
	}
	return now.Add(time.Duration(seconds) * time.Second)
}

func (m *Manager) provider(providerID string) (provider, error) {
	if m == nil {
		return provider{}, &Error{Code: "not_configured", Provider: providerID, Description: "OAuth is not configured"}
	}
	p, exists := m.providers[providerID]
	if !exists {
		return provider{}, &Error{Code: "unsupported_provider", Provider: providerID, Description: "unsupported OAuth provider"}
	}
	return p, nil
}

func (m *Manager) requireConfigured(p provider) error {
	if p.id == Gmail {
		if p.clientID == "" {
			return &Error{Code: "not_configured", Provider: p.id, Description: "Gmail OAuth client registration is missing"}
		}
		return nil
	}
	if p.clientID == "" {
		return &Error{Code: "not_configured", Provider: p.id, Description: "Microsoft OAuth client registration is missing"}
	}
	return nil
}

func validatePKCEVerifier(verifier string) error {
	if len(verifier) < 43 || len(verifier) > 128 {
		return errors.New("PKCE verifier must contain 43 to 128 characters")
	}
	for _, char := range verifier {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '.' ||
			char == '_' || char == '~' {
			continue
		}
		return errors.New("PKCE verifier contains invalid characters")
	}
	return nil
}

func ValidateCallbackURL(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	_, err := validateRedirectURI(raw)
	return err
}

func validateRedirectURI(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawPath != "" ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("OAuth redirect URI is invalid")
	}
	if parsed.Path != "/oauth/callback" && !strings.HasSuffix(parsed.Path, "/oauth/callback") {
		return nil, errors.New("OAuth redirect URI must point to /oauth/callback")
	}
	host := parsed.Hostname()
	switch parsed.Scheme {
	case "https":
		if host == "" {
			return nil, errors.New("OAuth redirect URI host is missing")
		}
	case "http":
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return nil, errors.New("plain HTTP OAuth callbacks must use a loopback host")
		}
	default:
		return nil, errors.New("OAuth redirect URI must use HTTPS or a loopback HTTP callback")
	}
	return parsed, nil
}

func validateTenant(value string) error {
	if len(value) > 253 {
		return errors.New("Microsoft tenant is too long")
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '.' || char == '-' {
			continue
		}
		return errors.New("Microsoft tenant contains invalid characters")
	}
	return nil
}

// randRead is a package variable so tests can exercise randomness failures without
// affecting the production cryptographic source.
var randRead = func(value []byte) (int, error) {
	return cryptoRandRead(value)
}
