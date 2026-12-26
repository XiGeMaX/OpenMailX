// Package maildiscovery supplies the supported mailbox presets and discovers
// IMAP/SMTP settings for an email address. It follows the same safe subset of
// the approach used by Meron: known providers first, then MX provider
// detection, public autoconfiguration, the Thunderbird provider database, and
// finally ordinary host guesses. It never probes mail servers or accepts
// autoconfiguration that points at private network addresses.
package maildiscovery

import (
	"context"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

const (
	authOAuth    = "oauth"
	authPassword = "password"

	sourceKnown       = "known"
	sourceMX          = "mx"
	sourceAutoConfig  = "autoconfig"
	sourceISPDB       = "thunderbird"
	sourceGuess       = "guess"
	maxAutoConfigSize = 1 << 20
)

// Preset describes a mailbox provider that can be offered by the connection
// dialog. OAuthProvider is set when the provider should use an OAuth flow.
type Preset struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Domains         []string `json:"domains,omitempty"`
	AuthType        string   `json:"authType"`
	OAuthProvider   string   `json:"oauthProvider,omitempty"`
	IMAPHost        string   `json:"imapHost,omitempty"`
	IMAPPort        int      `json:"imapPort,omitempty"`
	IMAPSecurity    string   `json:"imapSecurity,omitempty"`
	POP3Host        string   `json:"pop3Host,omitempty"`
	POP3Port        int      `json:"pop3Port,omitempty"`
	POP3Security    string   `json:"pop3Security,omitempty"`
	SMTPHost        string   `json:"smtpHost,omitempty"`
	SMTPPort        int      `json:"smtpPort,omitempty"`
	SMTPSecurity    string   `json:"smtpSecurity,omitempty"`
	AppPasswordHint string   `json:"appPasswordHint,omitempty"`
	AppPasswordURL  string   `json:"appPasswordUrl,omitempty"`
}

// AppPasswordHint points at the provider documentation for app passwords.
type AppPasswordHint struct {
	Provider string `json:"provider"`
	URL      string `json:"url"`
}

// Result is the connection settings discovered for one email address.
type Result struct {
	Email           string           `json:"email"`
	ProviderID      string           `json:"providerId"`
	ProviderName    string           `json:"providerName,omitempty"`
	AuthType        string           `json:"authType"`
	OAuthProvider   string           `json:"oauthProvider,omitempty"`
	Source          string           `json:"source"`
	IMAPHost        string           `json:"imapHost"`
	IMAPPort        int              `json:"imapPort"`
	IMAPSecurity    string           `json:"imapSecurity"`
	POP3Host        string           `json:"pop3Host,omitempty"`
	POP3Port        int              `json:"pop3Port,omitempty"`
	POP3Security    string           `json:"pop3Security,omitempty"`
	SMTPHost        string           `json:"smtpHost"`
	SMTPPort        int              `json:"smtpPort"`
	SMTPSecurity    string           `json:"smtpSecurity"`
	Username        string           `json:"username"`
	AppPasswordHint *AppPasswordHint `json:"appPasswordHint,omitempty"`
}

// Options customizes outbound discovery. The zero value uses public DNS and
// an HTTPS client that refuses private, loopback and link-local destinations.
type Options struct {
	HTTPClient *http.Client
	LookupMX   func(ctx context.Context, name string) ([]*net.MX, error)
}

type Manager struct {
	client   *http.Client
	lookupMX func(ctx context.Context, name string) ([]*net.MX, error)
}

func New(options Options) *Manager {
	client := options.HTTPClient
	if client == nil {
		client = safeHTTPClient()
	}
	lookupMX := options.LookupMX
	if lookupMX == nil {
		lookupMX = net.DefaultResolver.LookupMX
	}
	return &Manager{client: client, lookupMX: lookupMX}
}

var presets = []Preset{
	{
		ID: "gmail", Label: "Gmail", Domains: []string{"gmail.com", "googlemail.com", "google.com"},
		AuthType: authOAuth, OAuthProvider: "gmail",
		IMAPHost: "imap.gmail.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "pop.gmail.com", POP3Port: 995, POP3Security: "tls",
		SMTPHost: "smtp.gmail.com", SMTPPort: 465, SMTPSecurity: "tls",
		AppPasswordURL: "https://myaccount.google.com/apppasswords",
	},
	{
		ID: "microsoft", Label: "Microsoft 365 / Outlook",
		Domains:  []string{"outlook.com", "hotmail.com", "live.com", "msn.com"},
		AuthType: authOAuth, OAuthProvider: "microsoft",
		IMAPHost: "outlook.office365.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "outlook.office365.com", POP3Port: 995, POP3Security: "tls",
		SMTPHost: "smtp.office365.com", SMTPPort: 587, SMTPSecurity: "starttls",
	},
	{
		ID: "icloud", Label: "iCloud Mail", Domains: []string{"icloud.com", "me.com", "mac.com"},
		AuthType: authPassword,
		IMAPHost: "imap.mail.me.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "pop.mail.me.com", POP3Port: 993, POP3Security: "tls",
		SMTPHost: "smtp.mail.me.com", SMTPPort: 587, SMTPSecurity: "starttls",
		AppPasswordHint: "Apple 账户设置中的 App 专用密码", AppPasswordURL: "https://support.apple.com/102525",
	},
	{
		ID: "fastmail", Label: "Fastmail", Domains: []string{"fastmail.com", "fastmail.fm", "messagingengine.com"},
		AuthType: authPassword,
		IMAPHost: "imap.fastmail.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "pop.fastmail.com", POP3Port: 995, POP3Security: "tls",
		SMTPHost: "smtp.fastmail.com", SMTPPort: 465, SMTPSecurity: "tls",
		AppPasswordHint: "Fastmail 应用密码", AppPasswordURL: "https://www.fastmail.com/settings/security/apppasswords",
	},
	{
		ID: "qq", Label: "QQ / Foxmail", Domains: []string{"qq.com", "foxmail.com"},
		AuthType: authPassword,
		IMAPHost: "imap.qq.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "pop.qq.com", POP3Port: 995, POP3Security: "tls",
		SMTPHost: "smtp.qq.com", SMTPPort: 465, SMTPSecurity: "tls",
		AppPasswordHint: "QQ 邮箱设置中的授权码", AppPasswordURL: "https://service.mail.qq.com/detail/0/75",
	},
	{
		ID: "netease163", Label: "NetEase 163 Mail", Domains: []string{"163.com"},
		AuthType: authPassword,
		IMAPHost: "imap.163.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "pop.163.com", POP3Port: 995, POP3Security: "tls",
		SMTPHost: "smtp.163.com", SMTPPort: 465, SMTPSecurity: "tls",
		AppPasswordHint: "网易邮箱客户端授权码", AppPasswordURL: "https://help.mail.163.com/faqDetail.do?code=d7a5dc8471cd0c0e8b4b8f4f8b8b5d4",
	},
	{
		ID: "netease126", Label: "NetEase 126 Mail", Domains: []string{"126.com"},
		AuthType: authPassword,
		IMAPHost: "imap.126.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "pop.126.com", POP3Port: 995, POP3Security: "tls",
		SMTPHost: "smtp.126.com", SMTPPort: 465, SMTPSecurity: "tls",
		AppPasswordHint: "网易邮箱客户端授权码", AppPasswordURL: "https://help.mail.163.com/faqDetail.do?code=d7a5dc8471cd0c0e8b4b8f4f8b8b5d4",
	},
	{
		ID: "tencent-exmail", Label: "Tencent Exmail", Domains: []string{"exmail.qq.com"},
		AuthType: authPassword,
		IMAPHost: "imap.exmail.qq.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "pop.exmail.qq.com", POP3Port: 995, POP3Security: "tls",
		SMTPHost: "smtp.exmail.qq.com", SMTPPort: 465, SMTPSecurity: "tls",
		AppPasswordHint: "腾讯企业邮客户端专用密码", AppPasswordURL: "https://service.mail.qq.com/detail/0/76",
	},
	{
		ID: "yahoo", Label: "Yahoo Mail", Domains: []string{"yahoo.com", "ymail.com", "rocketmail.com"},
		AuthType: authPassword,
		IMAPHost: "imap.mail.yahoo.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "pop.mail.yahoo.com", POP3Port: 995, POP3Security: "tls",
		SMTPHost: "smtp.mail.yahoo.com", SMTPPort: 465, SMTPSecurity: "tls",
		AppPasswordHint: "Yahoo 账户安全设置中的应用密码", AppPasswordURL: "https://help.yahoo.com/kb/generate-third-party-passwords-sln15241.html",
	},
	{
		ID: "aol", Label: "AOL Mail", Domains: []string{"aol.com"},
		AuthType: authPassword,
		IMAPHost: "imap.aol.com", IMAPPort: 993, IMAPSecurity: "tls",
		POP3Host: "pop.aol.com", POP3Port: 995, POP3Security: "tls",
		SMTPHost: "smtp.aol.com", SMTPPort: 465, SMTPSecurity: "tls",
		AppPasswordHint: "AOL 账户安全设置中的应用密码", AppPasswordURL: "https://help.aol.com/articles/generate-third-party-passwords",
	},
	{
		ID: "custom", Label: "Custom IMAP / SMTP", AuthType: authPassword,
	},
}

// Presets returns the built-in server presets in display order.
func Presets() []Preset {
	result := make([]Preset, len(presets))
	copy(result, presets)
	return result
}

func presetByID(id string) (Preset, bool) {
	for _, preset := range presets {
		if preset.ID == id {
			return preset, true
		}
	}
	return Preset{}, false
}

func knownPreset(domain string) (Preset, bool) {
	for _, preset := range presets {
		for _, candidate := range preset.Domains {
			if domain == candidate {
				return preset, true
			}
		}
	}
	return Preset{}, false
}

// Discover resolves the recommended authentication and IMAP/SMTP settings for
// an address. Failure to reach public DNS or autoconfiguration is tolerated:
// the result falls back to ordinary provider guesses.
func (m *Manager) Discover(ctx context.Context, email string) (Result, error) {
	email = strings.TrimSpace(email)
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return Result{}, errors.New("invalid email address")
	}
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return Result{}, errors.New("invalid email address")
	}
	domain := strings.ToLower(strings.TrimSpace(email[at+1:]))
	asciiDomain, err := idna.Lookup.ToASCII(domain)
	if err != nil {
		return Result{}, errors.New("invalid email address")
	}
	domain = asciiDomain
	if !validDomainName(domain) {
		return Result{}, errors.New("invalid email address")
	}
	if preset, ok := knownPreset(domain); ok {
		return resultFromPreset(email, preset, sourceKnown), nil
	}

	if m.lookupMX != nil {
		mxCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		records, lookupErr := m.lookupMX(mxCtx, domain)
		cancel()
		if lookupErr == nil {
			if preset, ok := presetFromMX(records); ok {
				return resultFromPreset(email, preset, sourceMX), nil
			}
		}
	}

	configCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	result := m.fetchAutoConfig(configCtx, email, domain)
	cancel()
	if result != nil {
		return finalizeDiscovered(result, email), nil
	}

	return Result{
		Email:        email,
		ProviderID:   "custom",
		ProviderName: asciiDomain,
		AuthType:     authPassword,
		Source:       sourceGuess,
		IMAPHost:     "imap." + asciiDomain, IMAPPort: 993, IMAPSecurity: "tls",
		SMTPHost: "smtp." + asciiDomain, SMTPPort: 465, SMTPSecurity: "tls",
		Username: email,
	}, nil
}

func resultFromPreset(email string, preset Preset, source string) Result {
	result := Result{
		Email: email, ProviderID: preset.ID, ProviderName: preset.Label,
		AuthType: preset.AuthType, OAuthProvider: preset.OAuthProvider, Source: source,
		IMAPHost: preset.IMAPHost, IMAPPort: preset.IMAPPort, IMAPSecurity: preset.IMAPSecurity,
		POP3Host: preset.POP3Host, POP3Port: preset.POP3Port, POP3Security: preset.POP3Security,
		SMTPHost: preset.SMTPHost, SMTPPort: preset.SMTPPort, SMTPSecurity: preset.SMTPSecurity,
		Username: email,
	}
	applyPresetHint(&result, preset)
	return result
}

func applyPresetHint(result *Result, preset Preset) {
	if preset.AppPasswordHint == "" && preset.AppPasswordURL == "" {
		return
	}
	result.AppPasswordHint = &AppPasswordHint{
		Provider: preset.AppPasswordHint, URL: preset.AppPasswordURL,
	}
}

func finalizeDiscovered(result *Result, email string) Result {
	result.Email = email
	result.Username = firstNonEmpty(result.Username, email)
	if result.AuthType == "" {
		result.AuthType = authPassword
	}
	if preset, ok := presetByID(result.ProviderID); ok {
		applyPresetHint(result, preset)
	}
	return *result
}

func presetFromMX(records []*net.MX) (Preset, bool) {
	// Records normally arrive sorted by preference, but sort defensively so a
	// lower-priority provider cannot win because of resolver ordering.
	sorted := make([]*net.MX, 0, len(records))
	for _, record := range records {
		if record != nil && strings.TrimSpace(record.Host) != "" {
			sorted = append(sorted, record)
		}
	}
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			if sorted[j].Pref < sorted[i].Pref {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}
	for _, record := range sorted {
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(record.Host), "."))
		switch {
		case host == "google.com" || strings.HasSuffix(host, ".google.com") ||
			strings.HasSuffix(host, ".googlemail.com"):
			if preset, ok := presetByID("gmail"); ok {
				return preset, true
			}
		case strings.HasSuffix(host, ".mail.protection.outlook.com") ||
			strings.HasSuffix(host, ".protection.outlook.com") ||
			strings.HasSuffix(host, ".outlook.com"):
			if preset, ok := presetByID("microsoft"); ok {
				return preset, true
			}
		}
	}
	return Preset{}, false
}

func validDomainName(domain string) bool {
	if domain == "" || len(domain) > 253 || !strings.Contains(domain, ".") ||
		strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, char := range label {
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
				return false
			}
		}
	}
	return true
}

type xmlClientConfig struct {
	XMLName xml.Name `xml:"clientConfig"`
	Server  struct {
		DisplayName     string      `xml:"displayName"`
		IncomingServers []xmlServer `xml:"incomingServer"`
		OutgoingServers []xmlServer `xml:"outgoingServer"`
	} `xml:"emailProvider"`
}

type xmlServer struct {
	Type       string `xml:"type,attr"`
	Hostname   string `xml:"hostname"`
	Port       int    `xml:"port"`
	SocketType string `xml:"socketType"`
	Username   string `xml:"username"`
}

type parsedServer struct {
	Host     string
	Port     int
	Security string
	Username string
}

// parseAutoconfig parses the Thunderbird-style clientConfig XML format.
func parseAutoconfig(body []byte, email string) (Result, bool) {
	var document xmlClientConfig
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	decoder.Strict = true
	if err := decoder.Decode(&document); err != nil {
		return Result{}, false
	}
	if document.XMLName.Local != "clientConfig" || len(document.Server.IncomingServers) == 0 {
		return Result{}, false
	}
	imapServers := rankedServers(document.Server.IncomingServers, "imap", email)
	pop3Servers := rankedServers(document.Server.IncomingServers, "pop3", email)
	smtpServers := rankedServers(document.Server.OutgoingServers, "smtp", email)
	if (len(imapServers) == 0 && len(pop3Servers) == 0) || len(smtpServers) == 0 {
		return Result{}, false
	}
	displayName := strings.TrimSpace(document.Server.DisplayName)
	if len(displayName) > 120 {
		displayName = displayName[:120]
	}
	result := Result{
		ProviderID: "custom", ProviderName: displayName, AuthType: authPassword,
		SMTPHost: smtpServers[0].Host, SMTPPort: smtpServers[0].Port, SMTPSecurity: smtpServers[0].Security,
		Username: email,
	}
	chosenUsername := ""
	if len(imapServers) > 0 {
		imap := imapServers[0]
		result.IMAPHost, result.IMAPPort, result.IMAPSecurity = imap.Host, imap.Port, imap.Security
		result.Username, chosenUsername = imap.Username, imap.Username
	}
	if len(pop3Servers) > 0 {
		pop3 := pop3Servers[0]
		result.POP3Host, result.POP3Port, result.POP3Security = pop3.Host, pop3.Port, pop3.Security
		if chosenUsername == "" {
			result.Username, chosenUsername = pop3.Username, pop3.Username
		}
	}
	// Prefer an SMTP server that expects the same username as the incoming server.
	for _, candidate := range smtpServers {
		if candidate.Username == chosenUsername {
			result.SMTPHost, result.SMTPPort, result.SMTPSecurity = candidate.Host, candidate.Port, candidate.Security
			break
		}
	}
	if result.IMAPHost != "" {
		if preset, ok := presetByHosts(result.IMAPHost, result.SMTPHost); ok {
			result.ProviderID = preset.ID
			result.ProviderName = preset.Label
			result.OAuthProvider = preset.OAuthProvider
			if preset.AuthType == authOAuth {
				result.AuthType = authOAuth
			}
		}
	}
	result.Email = email
	return result, true
}

func presetByHosts(imapHost, smtpHost string) (Preset, bool) {
	imapHost = strings.ToLower(strings.TrimSuffix(imapHost, "."))
	smtpHost = strings.ToLower(strings.TrimSuffix(smtpHost, "."))
	for _, preset := range presets {
		if preset.IMAPHost == "" || preset.SMTPHost == "" {
			continue
		}
		if preset.IMAPHost == imapHost && preset.SMTPHost == smtpHost {
			return preset, true
		}
	}
	// Microsoft routes Outlook.com personal accounts through smtp-mail.outlook.com.
	if imapHost == "outlook.office365.com" &&
		(smtpHost == "smtp.office365.com" || smtpHost == "smtp-mail.outlook.com") {
		if preset, ok := presetByID("microsoft"); ok {
			return preset, true
		}
	}
	// Gmail autoconfig often uses smtp.googlemail.com for legacy domains.
	if (imapHost == "imap.gmail.com" || imapHost == "imap.googlemail.com") &&
		(smtpHost == "smtp.gmail.com" || smtpHost == "smtp.googlemail.com") {
		if preset, ok := presetByID("gmail"); ok {
			return preset, true
		}
	}
	return Preset{}, false
}

func rankedServers(servers []xmlServer, requiredType, email string) []parsedServer {
	result := make([]parsedServer, 0, len(servers))
	for _, server := range servers {
		if !strings.EqualFold(strings.TrimSpace(server.Type), requiredType) {
			continue
		}
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(server.Hostname), "."))
		if host == "" {
			continue
		}
		security, ok := socketSecurity(server.SocketType, server.Port, requiredType)
		if !ok {
			continue
		}
		port := server.Port
		if port == 0 {
			port = defaultPort(requiredType, security)
		}
		if port < 1 || port > 65535 {
			continue
		}
		username := expandAutoConfigUsername(server.Username, email)
		result = append(result, parsedServer{Host: host, Port: port, Security: security, Username: username})
	}
	// RFC 8314: implicit TLS servers are preferred to STARTTLS regardless of
	// the order listed by the provider.
	ordered := make([]parsedServer, 0, len(result))
	for _, server := range result {
		if server.Security == "tls" {
			ordered = append(ordered, server)
		}
	}
	for _, server := range result {
		if server.Security == "starttls" {
			ordered = append(ordered, server)
		}
	}
	return ordered
}

func socketSecurity(socketType string, port int, protocol string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(socketType)) {
	case "ssl/tls", "ssl", "tls":
		return "tls", true
	case "starttls":
		return "starttls", true
	case "plain", "none", "plaintext":
		return "", false
	}
	switch port {
	case 993:
		if protocol == "imap" {
			return "tls", true
		}
	case 143:
		if protocol == "imap" {
			return "starttls", true
		}
	case 995:
		if protocol == "pop3" {
			return "tls", true
		}
	case 110:
		if protocol == "pop3" {
			return "starttls", true
		}
	case 465:
		if protocol == "smtp" {
			return "tls", true
		}
	case 587, 25:
		if protocol == "smtp" {
			return "starttls", true
		}
	}
	return "tls", true
}

func defaultPort(protocol, security string) int {
	switch protocol {
	case "imap":
		if security == "starttls" {
			return 143
		}
		return 993
	case "pop3":
		if security == "starttls" {
			return 110
		}
		return 995
	}
	if security == "starttls" {
		return 587
	}
	return 465
}

func expandAutoConfigUsername(template, email string) string {
	template = strings.TrimSpace(template)
	if template == "" {
		return email
	}
	at := strings.LastIndex(email, "@")
	localPart, domain := email, ""
	if at >= 0 {
		localPart, domain = email[:at], email[at+1:]
	}
	replacer := strings.NewReplacer(
		"%EMAILADDRESS%", email,
		"%EMAILLOCALPART%", localPart,
		"%EMAILDOMAIN%", domain,
		"%REALNAME%", localPart,
		"%USERNAME%", localPart,
	)
	expanded := replacer.Replace(template)
	if strings.Contains(expanded, "%") || expanded == "" {
		return email
	}
	return expanded
}

func (m *Manager) fetchAutoConfig(ctx context.Context, email, domain string) *Result {
	encodedDomain, err := idna.Lookup.ToASCII(domain)
	if err != nil {
		encodedDomain = domain
	}
	encodedEmail := url.QueryEscape(email)
	type candidate struct {
		url    string
		source string
	}
	candidates := []candidate{
		{
			url:    fmt.Sprintf("https://autoconfig.%s/mail/config-v1.1.xml?emailaddress=%s", encodedDomain, encodedEmail),
			source: sourceAutoConfig,
		},
		{
			url:    fmt.Sprintf("https://%s/.well-known/autoconfig/mail/config-v1.1.xml?emailaddress=%s", encodedDomain, encodedEmail),
			source: sourceAutoConfig,
		},
		{
			url:    fmt.Sprintf("https://autoconfig.thunderbird.net/v1.1/%s", encodedDomain),
			source: sourceISPDB,
		},
	}
	type fetched struct {
		index  int
		result Result
		ok     bool
	}
	results := make(chan fetched, len(candidates))
	for index, item := range candidates {
		go func(index int, item candidate) {
			body, ok := m.fetchAutoConfigDocument(ctx, item.url)
			if !ok {
				results <- fetched{index: index}
				return
			}
			result, ok := parseAutoconfig(body, email)
			if ok {
				result.Source = item.source
			}
			results <- fetched{index: index, result: result, ok: ok}
		}(index, item)
	}
	bestIndex := len(candidates)
	var best Result
	for range candidates {
		outcome := <-results
		if outcome.ok && outcome.index < bestIndex {
			bestIndex = outcome.index
			best = outcome.result
		}
	}
	if bestIndex == len(candidates) {
		return nil
	}
	return &best
}

func (m *Manager) fetchAutoConfigDocument(ctx context.Context, rawURL string) ([]byte, bool) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false
	}
	request.Header.Set("Accept", "application/xml, text/xml;q=0.9, */*;q=0.1")
	request.Header.Set("User-Agent", "OpenMailX-Autoconfig")
	response, err := m.client.Do(request)
	if err != nil {
		return nil, false
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAutoConfigSize+1))
	if err != nil || len(body) > maxAutoConfigSize {
		return nil, false
	}
	return body, true
}

func safeHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:             nil,
		ForceAttemptHTTP2: true,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, address := range addresses {
				if !isPublicIP(address.IP) {
					continue
				}
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(address.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, errors.New("autoconfiguration target is not a public address")
		},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   6 * time.Second,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("too many autoconfiguration redirects")
			}
			if request.URL.Scheme != "https" || request.URL.User != nil {
				return errors.New("autoconfiguration redirect is not a public HTTPS URL")
			}
			return nil
		},
	}
}

func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsUnspecified() &&
		!ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() &&
		!ip.IsInterfaceLocalMulticast() && !ip.IsMulticast()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
