package mailoauth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	Microsoft = "microsoft"

	maxOAuthResponseBytes = 1 << 20

	// ManualAuthorizationCodeRedirectURI has no callback listener. A system
	// browser leaves the authorization code in its address bar so an
	// installation without a public callback can return it to OpenMailX.
	ManualAuthorizationCodeRedirectURI = "http://localhost:53682/oauth/callback"

	microsoftAuthorizeTemplate  = "https://login.microsoftonline.com/%s/oauth2/v2.0/authorize"
	microsoftTokenTemplate      = "https://login.microsoftonline.com/%s/oauth2/v2.0/token"
	microsoftDeviceCodeTemplate = "https://login.microsoftonline.com/%s/oauth2/v2.0/devicecode"
	microsoftJWKSTemplate       = "https://login.microsoftonline.com/%s/discovery/v2.0/keys"
	microsoftScopes             = "offline_access openid email profile https://outlook.office.com/IMAP.AccessAsUser.All https://outlook.office.com/SMTP.Send"

	// microsoftDeviceCodeGrantType is the RFC 8628 grant type Microsoft uses
	// when a client polls the token endpoint for a device authorization.
	microsoftDeviceCodeGrantType = "urn:ietf:params:oauth:grant-type:device_code"
	// Microsoft's documented defaults: the user has 15 minutes to enter the
	// code and clients should start polling every 5 seconds.
	microsoftDeviceCodeExpiry   = 900
	microsoftDeviceCodeInterval = 5

	// Microsoft's consumer identity tenant. It is used only to enforce the
	// configured organizations/consumers tenant boundary.
	microsoftConsumerTenantID = "9188040d-6c67-4c5b-b112-36a304b66dad"

	jwksCacheTTL = time.Hour
	clockSkew    = 30 * time.Second
)

var ErrReauthenticationRequired = errors.New("mail provider authorization must be renewed")

type ProviderEndpoints struct {
	AuthorizationURL string
	TokenURL         string
	DeviceCodeURL    string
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

func newOAuthError(code, description string, status int) *Error {
	description = truncateDescription(strings.TrimSpace(description))
	return &Error{
		Code:         code,
		ProviderCode: providerErrorCode(description),
		Provider:     Microsoft,
		Description:  description,
		HTTPStatus:   status,
	}
}

func truncateDescription(value string) string {
	const maxDescriptionBytes = 512
	if len(value) <= maxDescriptionBytes {
		return value
	}
	return value[:maxDescriptionBytes]
}

func providerErrorCode(description string) string {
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
	clientID       string
	clientSecret   string
	tenant         string
	authorizeURL   string
	tokenURL       string
	deviceCodeURL  string
	jwksURL        string
	scopes         string
	connection     Connection
	smtpOverridden bool
}

type cachedJWKS struct {
	keys      []jsonWebKey
	fetchedAt time.Time
}

type Manager struct {
	client      *http.Client
	now         func() time.Time
	provider    provider
	callbackURL string
	jwksMu      sync.Mutex
	jwks        cachedJWKS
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
	overrides := config.Microsoft.Endpoints
	p := provider{
		clientID:      strings.TrimSpace(config.Microsoft.ClientID),
		clientSecret:  strings.TrimSpace(config.Microsoft.ClientSecret),
		tenant:        tenant,
		authorizeURL:  fmt.Sprintf(microsoftAuthorizeTemplate, tenant),
		tokenURL:      fmt.Sprintf(microsoftTokenTemplate, tenant),
		deviceCodeURL: fmt.Sprintf(microsoftDeviceCodeTemplate, tenant),
		jwksURL:       fmt.Sprintf(microsoftJWKSTemplate, tenant),
		scopes:        microsoftScopes,
		connection: Connection{
			IMAPHost: "outlook.office365.com", IMAPPort: 993, IMAPSecurity: "tls",
			SMTPHost: "smtp.office365.com", SMTPPort: 587, SMTPSecurity: "starttls",
		},
	}
	if overrides.AuthorizationURL != "" {
		p.authorizeURL = overrides.AuthorizationURL
	}
	if overrides.TokenURL != "" {
		p.tokenURL = overrides.TokenURL
	}
	if overrides.DeviceCodeURL != "" {
		p.deviceCodeURL = overrides.DeviceCodeURL
	}
	if overrides.JWKSURL != "" {
		p.jwksURL = overrides.JWKSURL
	}
	if overrides.IMAPHost != "" {
		p.connection.IMAPHost = overrides.IMAPHost
	}
	if overrides.IMAPPort > 0 {
		p.connection.IMAPPort = overrides.IMAPPort
	}
	if overrides.IMAPSecurity != "" {
		p.connection.IMAPSecurity = overrides.IMAPSecurity
	}
	if overrides.SMTPHost != "" {
		p.connection.SMTPHost = overrides.SMTPHost
		p.smtpOverridden = true
	}
	if overrides.SMTPPort > 0 {
		p.connection.SMTPPort = overrides.SMTPPort
	}
	if overrides.SMTPSecurity != "" {
		p.connection.SMTPSecurity = overrides.SMTPSecurity
	}
	return &Manager{
		client:      client,
		now:         now,
		provider:    p,
		callbackURL: strings.TrimSpace(config.CallbackURL),
	}
}

func (m *Manager) Statuses() []ProviderStatus {
	configured := m != nil && m.provider.clientID != ""
	return []ProviderStatus{{
		ID:                         Microsoft,
		Label:                      "Microsoft 365 / Outlook",
		Configured:                 configured,
		AuthorizationCodeAvailable: true,
		AuthorizationModes:         []string{"authorization_code", "device_code"},
	}}
}

func (m *Manager) CallbackURL() string {
	if m == nil {
		return ""
	}
	return m.callbackURL
}

func (m *Manager) Connection(email string) (Connection, error) {
	if m == nil {
		return Connection{}, &Error{Code: "not_configured", Provider: Microsoft, Description: "OAuth is not configured"}
	}
	result := m.provider.connection
	if !m.provider.smtpOverridden && isConsumerMicrosoftAddress(email) {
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

func (m *Manager) AuthorizationURL(state, verifier, nonce, redirectURI, loginHint string) (string, error) {
	if err := m.requireConfigured(); err != nil {
		return "", err
	}
	state = strings.TrimSpace(state)
	nonce = strings.TrimSpace(nonce)
	if state == "" || len(state) > 1024 || nonce == "" || len(nonce) > 1024 {
		return "", errors.New("OAuth state and nonce are required")
	}
	if err := validatePKCEVerifier(verifier); err != nil {
		return "", err
	}
	parsedRedirect, err := validateRedirectURI(redirectURI)
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(m.provider.authorizeURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("OAuth authorization endpoint is invalid")
	}
	sum := sha256.Sum256([]byte(verifier))
	query := parsed.Query()
	query.Set("response_type", "code")
	query.Set("client_id", m.provider.clientID)
	query.Set("redirect_uri", parsedRedirect.String())
	query.Set("scope", m.provider.scopes)
	query.Set("state", state)
	query.Set("nonce", nonce)
	query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	query.Set("code_challenge_method", "S256")
	query.Set("prompt", "select_account")
	loginHint = strings.TrimSpace(loginHint)
	if loginHint != "" && len(loginHint) <= 320 && !strings.ContainsAny(loginHint, "\r\n\x00") {
		query.Set("login_hint", loginHint)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func (m *Manager) Exchange(ctx context.Context, code, redirectURI, verifier, nonce string) (Token, error) {
	if err := m.requireConfigured(); err != nil {
		return Token{}, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return Token{}, errors.New("OAuth authorization code is required")
	}
	nonce = strings.TrimSpace(nonce)
	if nonce == "" {
		return Token{}, &Error{
			Code: "invalid_token", Provider: Microsoft,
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
		"client_id":     {m.provider.clientID},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}
	if m.provider.clientSecret != "" {
		form.Set("client_secret", m.provider.clientSecret)
	}
	response, err := m.requestToken(ctx, form)
	if err != nil {
		return Token{}, err
	}
	return m.tokenFromResponse(ctx, response, nonce)
}

// DeviceCode is one pending Microsoft device authorization grant. The caller
// shows UserCode to the user, who enters it on VerificationURL; DeviceCode
// stays on the server and is only sent back to Microsoft while polling.
type DeviceCode struct {
	DeviceCode      string
	UserCode        string
	VerificationURL string
	Message         string
	ExpiresIn       int64
	Interval        int64
}

var (
	// ErrAuthorizationPending reports that the user has not finished the
	// device code sign-in yet. The caller should poll again later.
	ErrAuthorizationPending = errors.New("mail provider authorization is still pending")
	// ErrSlowDown reports that the provider asked for less frequent polling.
	ErrSlowDown = errors.New("mail provider asked the client to poll device authorization less often")
)

type deviceCodeResponse struct {
	DeviceCode       string `json:"device_code"`
	UserCode         string `json:"user_code"`
	VerificationURI  string `json:"verification_uri"`
	Message          string `json:"message"`
	ExpiresIn        int64  `json:"expires_in"`
	Interval         int64  `json:"interval"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

// StartDeviceCode asks Microsoft for a device authorization grant. It works
// without any inbound callback, which makes it the default sign-in for the web
// interface: the user enters a short code on Microsoft's page while this
// server polls the token endpoint.
func (m *Manager) StartDeviceCode(ctx context.Context) (DeviceCode, error) {
	if err := m.requireConfigured(); err != nil {
		return DeviceCode{}, err
	}
	if m.provider.deviceCodeURL == "" {
		return DeviceCode{}, &Error{
			Code: "not_configured", Provider: Microsoft,
			Description: "Microsoft device authorization endpoint is not configured",
		}
	}
	form := url.Values{
		"client_id": {m.provider.clientID},
		"scope":     {m.provider.scopes},
	}
	if m.provider.clientSecret != "" {
		form.Set("client_secret", m.provider.clientSecret)
	}
	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, m.provider.deviceCodeURL, strings.NewReader(form.Encode()),
	)
	if err != nil {
		return DeviceCode{}, fmt.Errorf("building Microsoft device code request: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := m.client.Do(request)
	if err != nil {
		return DeviceCode{}, fmt.Errorf("requesting Microsoft device code: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxOAuthResponseBytes+1))
	if err != nil {
		return DeviceCode{}, fmt.Errorf("reading Microsoft device code response: %w", err)
	}
	if len(body) > maxOAuthResponseBytes {
		return DeviceCode{}, errors.New("Microsoft device code response is too large")
	}
	var payload deviceCodeResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return DeviceCode{}, &Error{
			Code: "invalid_response", Provider: Microsoft,
			Description: "device code endpoint returned invalid JSON", HTTPStatus: response.StatusCode,
		}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 || payload.Error != "" {
		code := strings.TrimSpace(payload.Error)
		if code == "" {
			code = "device_code_failed"
		}
		return DeviceCode{}, newOAuthError(code, payload.ErrorDescription, response.StatusCode)
	}
	deviceCode := strings.TrimSpace(payload.DeviceCode)
	userCode := strings.TrimSpace(payload.UserCode)
	verification := strings.TrimSpace(payload.VerificationURI)
	if deviceCode == "" || len(deviceCode) > 4096 || userCode == "" || len(userCode) > 64 ||
		strings.ContainsAny(userCode, "\r\n\x00") {
		return DeviceCode{}, &Error{
			Code: "invalid_response", Provider: Microsoft,
			Description: "device code response is missing the code", HTTPStatus: response.StatusCode,
		}
	}
	parsedVerification, err := url.Parse(verification)
	if err != nil || parsedVerification.Host == "" || parsedVerification.User != nil ||
		parsedVerification.Scheme != "https" || len(verification) > 2048 {
		return DeviceCode{}, &Error{
			Code: "invalid_response", Provider: Microsoft,
			Description: "device code verification URL is invalid", HTTPStatus: response.StatusCode,
		}
	}
	if payload.ExpiresIn <= 0 {
		payload.ExpiresIn = microsoftDeviceCodeExpiry
	}
	if payload.Interval <= 0 {
		payload.Interval = microsoftDeviceCodeInterval
	}
	return DeviceCode{
		DeviceCode:      deviceCode,
		UserCode:        userCode,
		VerificationURL: verification,
		Message:         truncateDescription(strings.TrimSpace(payload.Message)),
		ExpiresIn:       payload.ExpiresIn,
		Interval:        payload.Interval,
	}, nil
}

// PollDeviceCode asks the token endpoint once whether the user completed the
// device code sign-in. It returns ErrAuthorizationPending until the user
// approves the request and ErrSlowDown when Microsoft asks for a longer wait.
func (m *Manager) PollDeviceCode(ctx context.Context, deviceCode string) (Token, error) {
	if err := m.requireConfigured(); err != nil {
		return Token{}, err
	}
	deviceCode = strings.TrimSpace(deviceCode)
	if deviceCode == "" {
		return Token{}, errors.New("Microsoft device code is required")
	}
	form := url.Values{
		"grant_type":  {microsoftDeviceCodeGrantType},
		"client_id":   {m.provider.clientID},
		"device_code": {deviceCode},
	}
	if m.provider.clientSecret != "" {
		form.Set("client_secret", m.provider.clientSecret)
	}
	response, err := m.requestToken(ctx, form)
	if err != nil {
		var oauthErr *Error
		if errors.As(err, &oauthErr) {
			switch oauthErr.Code {
			case "authorization_pending":
				return Token{}, ErrAuthorizationPending
			case "slow_down":
				return Token{}, ErrSlowDown
			}
		}
		return Token{}, err
	}
	// Microsoft never sees a nonce for this flow (there is no authorize
	// request to carry one), so the signed ID token is bound to this sign-in
	// by the server-held one-time device code instead.
	return m.tokenFromResponse(ctx, response, "")
}

func (m *Manager) tokenFromResponse(ctx context.Context, response tokenResponse, nonce string) (Token, error) {
	if response.RefreshToken == "" {
		return Token{}, &Error{
			Code: "refresh_token_missing", Provider: Microsoft,
			Description: "the provider did not return an offline refresh token",
		}
	}
	if response.IDToken == "" {
		return Token{}, &Error{Code: "invalid_token", Provider: Microsoft, Description: "identity token is missing"}
	}
	identity, err := m.identityFromToken(ctx, response.IDToken, nonce)
	if err != nil {
		return Token{}, err
	}
	return Token{
		AccessToken: response.AccessToken, RefreshToken: response.RefreshToken,
		ExpiresAt: tokenExpiry(m.now(), response.ExpiresIn), Identity: identity,
	}, nil
}

func (m *Manager) Refresh(ctx context.Context, refreshToken string) (Token, error) {
	if err := m.requireConfigured(); err != nil {
		return Token{}, err
	}
	if strings.TrimSpace(refreshToken) == "" {
		return Token{}, ErrReauthenticationRequired
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {m.provider.clientID},
		"refresh_token": {refreshToken},
	}
	if m.provider.clientSecret != "" {
		form.Set("client_secret", m.provider.clientSecret)
	}
	response, err := m.requestToken(ctx, form)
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

func (m *Manager) requestToken(ctx context.Context, form url.Values) (tokenResponse, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, m.provider.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, fmt.Errorf("building Microsoft OAuth token request: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := m.client.Do(request)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("requesting Microsoft OAuth token: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxOAuthResponseBytes+1))
	if err != nil {
		return tokenResponse{}, fmt.Errorf("reading Microsoft OAuth token response: %w", err)
	}
	if len(body) > maxOAuthResponseBytes {
		return tokenResponse{}, errors.New("Microsoft OAuth token response is too large")
	}
	var payload tokenResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return tokenResponse{}, &Error{
			Code: "invalid_response", Provider: Microsoft,
			Description: "token endpoint returned invalid JSON", HTTPStatus: response.StatusCode,
		}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 || payload.Error != "" {
		code := strings.TrimSpace(payload.Error)
		if code == "" {
			code = "token_exchange_failed"
		}
		return tokenResponse{}, newOAuthError(code, payload.ErrorDescription, response.StatusCode)
	}
	if payload.AccessToken == "" {
		return tokenResponse{}, &Error{
			Code: "invalid_response", Provider: Microsoft,
			Description: "access token is missing", HTTPStatus: response.StatusCode,
		}
	}
	if payload.TokenType != "" && !strings.EqualFold(payload.TokenType, "Bearer") {
		return tokenResponse{}, &Error{
			Code: "invalid_response", Provider: Microsoft,
			Description: "token type is not Bearer", HTTPStatus: response.StatusCode,
		}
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
	AuthorizedParty   string     `json:"azp"`
	TenantID          string     `json:"tid"`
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

func (m *Manager) identityFromToken(ctx context.Context, idToken, nonce string) (Identity, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return Identity{}, invalidToken("identity token is malformed")
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Identity{}, invalidToken("identity token header is malformed")
	}
	var header idTokenHeader
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return Identity{}, invalidToken("identity token header is invalid")
	}
	if header.Algorithm != "RS256" || header.KeyID == "" || len(header.KeyID) > 256 {
		return Identity{}, invalidToken("identity token algorithm or key identifier is not allowed")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) == 0 {
		return Identity{}, invalidToken("identity token signature is malformed")
	}
	if err := m.verifyIDTokenSignature(ctx, header, parts[0]+"."+parts[1], signature); err != nil {
		return Identity{}, invalidToken("identity token signature could not be verified")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Identity{}, invalidToken("identity token payload is malformed")
	}
	var claims idTokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Identity{}, invalidToken("identity token payload is invalid")
	}
	if err := m.validateIdentityClaims(claims, nonce); err != nil {
		return Identity{}, err
	}
	email := identityEmail(claims)
	if email == "" {
		return Identity{}, invalidToken("identity email is missing")
	}
	parsedEmail, err := mail.ParseAddress(email)
	if err != nil || parsedEmail.Address != email || len(email) > 320 {
		return Identity{}, invalidToken("identity email is invalid")
	}
	subject := strings.TrimSpace(claims.Subject)
	if subject == "" || len(subject) > 512 || containsControl(subject) {
		return Identity{}, invalidToken("identity subject is invalid")
	}
	username := strings.TrimSpace(claims.PreferredUsername)
	if username == "" {
		username = strings.TrimSpace(claims.UPN)
	}
	if username == "" {
		username = email
	}
	if len(username) > 320 || containsControl(username) {
		return Identity{}, invalidToken("identity username is invalid")
	}
	return Identity{
		Subject: subject, Email: email, Username: username, Name: strings.TrimSpace(claims.Name),
	}, nil
}

func (m *Manager) validateIdentityClaims(claims idTokenClaims, nonce string) error {
	issuerTenant, ok := microsoftIssuerTenant(claims.Issuer)
	if !ok {
		return invalidToken("identity token issuer does not match")
	}
	tid := strings.TrimSpace(claims.TenantID)
	if tid == "" || !strings.EqualFold(tid, issuerTenant) {
		return invalidToken("identity token tenant does not match its issuer")
	}
	configuredTenant := strings.ToLower(strings.TrimSpace(m.provider.tenant))
	switch configuredTenant {
	case "", "common":
	case "organizations":
		if strings.EqualFold(issuerTenant, microsoftConsumerTenantID) {
			return invalidToken("identity token tenant is not an organization")
		}
	case "consumers":
		if !strings.EqualFold(issuerTenant, microsoftConsumerTenantID) {
			return invalidToken("identity token tenant is not a consumer tenant")
		}
	default:
		if !strings.EqualFold(issuerTenant, configuredTenant) {
			return invalidToken("identity token tenant does not match the configured tenant")
		}
	}
	if strings.TrimSpace(claims.Subject) == "" || !containsString(claims.Audience, m.provider.clientID) {
		return invalidToken("identity token subject or audience does not match")
	}
	if claims.AuthorizedParty != "" && claims.AuthorizedParty != m.provider.clientID {
		return invalidToken("identity token authorized party does not match")
	}
	if len(claims.Audience) > 1 && claims.AuthorizedParty != m.provider.clientID {
		return invalidToken("identity token authorized party is required for multiple audiences")
	}
	now := m.now()
	if claims.ExpiresAt == 0 || now.After(time.Unix(claims.ExpiresAt, 0).Add(clockSkew)) {
		return invalidToken("identity token has expired")
	}
	if claims.NotBefore != 0 && now.Add(clockSkew).Before(time.Unix(claims.NotBefore, 0)) {
		return invalidToken("identity token is not active yet")
	}
	// Browser redirect flows always carry an expected nonce. The device code
	// flow has no authorize request to carry one, so the caller passes an empty
	// expectation and the one-time device code kept on the server is what binds
	// the signed ID token to this sign-in.
	if nonce != "" && subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) != 1 {
		return invalidToken("identity token nonce does not match")
	}
	if emailVerifiedFalse(claims.EmailVerified) {
		return invalidToken("identity email is not verified")
	}
	return nil
}

func microsoftIssuerTenant(issuer string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(issuer))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	switch host {
	case "login.microsoftonline.com":
		segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(segments) != 2 || segments[1] != "v2.0" || !validIssuerTenant(segments[0]) {
			return "", false
		}
		return segments[0], true
	case "sts.windows.net":
		segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(segments) != 1 || !validIssuerTenant(segments[0]) {
			return "", false
		}
		return segments[0], true
	default:
		return "", false
	}
}

func validIssuerTenant(value string) bool {
	if value == "" || len(value) > 253 {
		return false
	}
	switch strings.ToLower(value) {
	case "common", "organizations", "consumers":
		return false
	}
	return validateTenant(value) == nil
}

func identityEmail(claims idTokenClaims) string {
	email := strings.TrimSpace(claims.Email)
	if email == "" && strings.Contains(claims.PreferredUsername, "@") {
		email = strings.TrimSpace(claims.PreferredUsername)
	}
	if email == "" && strings.Contains(claims.UPN, "@") {
		email = strings.TrimSpace(claims.UPN)
	}
	return email
}

func emailVerifiedFalse(value any) bool {
	switch typed := value.(type) {
	case bool:
		return !typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "false")
	default:
		return false
	}
}

func containsControl(value string) bool {
	for _, char := range value {
		if unicode.IsControl(char) {
			return true
		}
	}
	return false
}

func invalidToken(description string) *Error {
	return &Error{Code: "invalid_token", Provider: Microsoft, Description: description}
}

func (m *Manager) verifyIDTokenSignature(
	ctx context.Context,
	header idTokenHeader,
	signingInput string,
	signature []byte,
) error {
	keys, fromCache, err := m.signingKeys(ctx, false)
	if err != nil {
		return err
	}
	if verifyWithKeys(keys, header, signingInput, signature) {
		return nil
	}
	if fromCache {
		keys, _, err = m.signingKeys(ctx, true)
		if err == nil && verifyWithKeys(keys, header, signingInput, signature) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return errors.New("no matching identity token signing key verified the signature")
}

func (m *Manager) signingKeys(ctx context.Context, refresh bool) ([]jsonWebKey, bool, error) {
	if m.provider.jwksURL == "" {
		return nil, false, errors.New("identity token signing keys are not configured")
	}
	m.jwksMu.Lock()
	defer m.jwksMu.Unlock()
	now := m.now()
	if !refresh && len(m.jwks.keys) > 0 && now.Sub(m.jwks.fetchedAt) < jwksCacheTTL {
		return append([]jsonWebKey(nil), m.jwks.keys...), true, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, m.provider.jwksURL, nil)
	if err != nil {
		return nil, false, fmt.Errorf("building identity token signing-key request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	response, err := m.client.Do(request)
	if err != nil {
		return nil, false, fmt.Errorf("requesting identity token signing keys: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxOAuthResponseBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("reading identity token signing keys: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, false, fmt.Errorf("identity token signing-key endpoint returned HTTP %d", response.StatusCode)
	}
	if len(body) > maxOAuthResponseBytes {
		return nil, false, errors.New("identity token signing-key response is too large")
	}
	var keySet jsonWebKeySet
	if err := json.Unmarshal(body, &keySet); err != nil {
		return nil, false, fmt.Errorf("decoding identity token signing keys: %w", err)
	}
	if len(keySet.Keys) == 0 {
		return nil, false, errors.New("identity token signing-key response did not contain keys")
	}
	m.jwks = cachedJWKS{keys: append([]jsonWebKey(nil), keySet.Keys...), fetchedAt: now}
	return append([]jsonWebKey(nil), keySet.Keys...), false, nil
}

func verifyWithKeys(keys []jsonWebKey, header idTokenHeader, signingInput string, signature []byte) bool {
	digest := sha256.Sum256([]byte(signingInput))
	for _, key := range keys {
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
			return true
		}
	}
	return false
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

func (m *Manager) requireConfigured() error {
	if m == nil || m.provider.clientID == "" {
		return &Error{Code: "not_configured", Provider: Microsoft, Description: "Microsoft OAuth client registration is missing"}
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
	if value == "" {
		return nil
	}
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

// randRead is a package variable so tests can exercise randomness failures
// without affecting the production cryptographic source.
var randRead = func(value []byte) (int, error) {
	return cryptoRandRead(value)
}
