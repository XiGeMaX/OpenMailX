package maildiscovery

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func autoConfigResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/xml"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestKnownProviderPresetsAndDiscovery(t *testing.T) {
	presets := Presets()
	if len(presets) < 9 {
		t.Fatalf("preset count = %d, want at least 9", len(presets))
	}
	manager := New(Options{LookupMX: func(context.Context, string) ([]*net.MX, error) {
		t.Fatal("known provider discovery must not resolve MX")
		return nil, nil
	}})
	for _, test := range []struct {
		email      string
		providerID string
		authType   string
		imapHost   string
		smtpHost   string
	}{
		{"person@gmail.com", "gmail", authPassword, "imap.gmail.com", "smtp.gmail.com"},
		{"person@outlook.com", "microsoft", authOAuth2, "outlook.office365.com", "smtp.office365.com"},
		{"person@icloud.com", "icloud", authPassword, "imap.mail.me.com", "smtp.mail.me.com"},
		{"person@qq.com", "qq", authPassword, "imap.qq.com", "smtp.qq.com"},
	} {
		result, err := manager.Discover(context.Background(), test.email)
		if err != nil {
			t.Fatalf("discover %s: %v", test.email, err)
		}
		if result.ProviderID != test.providerID || result.AuthType != test.authType ||
			result.IMAPHost != test.imapHost || result.SMTPHost != test.smtpHost ||
			result.Source != sourceKnown || result.Username != test.email {
			t.Fatalf("discover %s = %+v", test.email, result)
		}
		if test.providerID == "microsoft" && result.OAuthProvider != "microsoft" {
			t.Fatalf("Microsoft discovery missing OAuth provider: %+v", result)
		}
	}
}

func TestCustomDomainMXDetectsGoogleAndMicrosoft(t *testing.T) {
	var requests atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return nil, errors.New("unexpected HTTP request")
	})}
	for _, test := range []struct {
		host     string
		provider string
		authType string
	}{
		{"aspmx.l.google.com.", "gmail", authPassword},
		{"contoso-com.mail.protection.outlook.com.", "microsoft", authOAuth2},
	} {
		manager := New(Options{
			HTTPClient: client,
			LookupMX: func(context.Context, string) ([]*net.MX, error) {
				return []*net.MX{{Host: test.host, Pref: 10}}, nil
			},
		})
		result, err := manager.Discover(context.Background(), "person@contoso.example")
		if err != nil {
			t.Fatal(err)
		}
		if result.ProviderID != test.provider || result.Source != sourceMX ||
			result.AuthType != test.authType {
			t.Fatalf("MX %s discovery = %+v", test.host, result)
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("MX provider discovery made %d autoconfig requests", requests.Load())
	}
}

func TestAutoConfigIsPreferredAndParsedSafely(t *testing.T) {
	const body = `<clientConfig version="1.1">
  <emailProvider id="example.org">
    <displayName>Example Mail</displayName>
    <incomingServer type="imap">
      <hostname>imap.example.org</hostname><port>143</port>
      <socketType>STARTTLS</socketType><username>%EMAILLOCALPART%@example.org</username>
    </incomingServer>
    <incomingServer type="imap">
      <hostname>imap2.example.org</hostname><port>993</port>
      <socketType>SSL/TLS</socketType><username>%EMAILADDRESS%</username>
    </incomingServer>
    <incomingServer type="imap">
      <hostname>plain.example.org</hostname><port>143</port>
      <socketType>plain</socketType><username>%EMAILADDRESS%</username>
    </incomingServer>
    <outgoingServer type="smtp">
      <hostname>smtp.example.org</hostname><port>587</port>
      <socketType>STARTTLS</socketType><username>other@example.org</username>
    </outgoingServer>
    <outgoingServer type="smtp">
      <hostname>smtp2.example.org</hostname><port>465</port>
      <socketType>SSL/TLS</socketType><username>%EMAILADDRESS%</username>
    </outgoingServer>
  </emailProvider>
</clientConfig>`
	requests := atomic.Int32{}
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests.Add(1)
		if request.URL.Host == "autoconfig.example.org" {
			return autoConfigResponse(body), nil
		}
		return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	manager := New(Options{
		HTTPClient: client,
		LookupMX: func(context.Context, string) ([]*net.MX, error) {
			return []*net.MX{{Host: "mx.example.org", Pref: 10}}, nil
		},
	})
	result, err := manager.Discover(context.Background(), "person@example.org")
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 3 {
		t.Fatalf("autoconfig requests = %d, want 3", requests.Load())
	}
	if result.Source != sourceAutoConfig || result.ProviderName != "Example Mail" ||
		result.IMAPHost != "imap2.example.org" || result.IMAPPort != 993 ||
		result.IMAPSecurity != "tls" || result.SMTPHost != "smtp2.example.org" ||
		result.SMTPPort != 465 || result.SMTPSecurity != "tls" ||
		result.Username != "person@example.org" {
		t.Fatalf("autoconfig discovery = %+v", result)
	}
}

func TestExpandedAutoConfigUsernameAndProviderRecognition(t *testing.T) {
	const body = `<clientConfig><emailProvider>
    <displayName>Google Workspace</displayName>
    <incomingServer type="imap"><hostname>imap.gmail.com</hostname><port>993</port>
      <socketType>SSL/TLS</socketType><username>%EMAILLOCALPART%@example.org</username>
    </incomingServer>
    <outgoingServer type="smtp"><hostname>smtp.gmail.com</hostname><port>465</port>
      <socketType>SSL/TLS</socketType><username>%EMAILLOCALPART%@example.org</username>
    </outgoingServer>
  </emailProvider></clientConfig>`
	result, ok := parseAutoconfig([]byte(body), "person@example.org")
	if !ok {
		t.Fatal("valid autoconfig was rejected")
	}
	if result.Username != "person@example.org" || result.ProviderID != "gmail" ||
		result.AuthType != authPassword {
		t.Fatalf("parsed Google autoconfig = %+v", result)
	}
}

func TestMalformedAndIncompleteAutoconfigIsRejected(t *testing.T) {
	for _, body := range []string{
		`<clientConfig><emailProvider><displayName>Broken`,
		`<otherRoot><emailProvider></emailProvider></otherRoot>`,
		`<clientConfig><emailProvider><displayName>No servers</displayName></emailProvider></clientConfig>`,
		`<clientConfig><emailProvider><incomingServer type="imap"><hostname>imap.example.org</hostname><port>not-a-port</port><socketType>SSL/TLS</socketType></incomingServer><outgoingServer type="smtp"><hostname>smtp.example.org</hostname><port>465</port><socketType>SSL/TLS</socketType></outgoingServer></emailProvider></clientConfig>`,
		`<clientConfig><emailProvider><incomingServer type="imap"><hostname>imap.example.org</hostname><port>143</port><socketType>plain</socketType></incomingServer><outgoingServer type="smtp"><hostname>smtp.example.org</hostname><port>465</port><socketType>SSL/TLS</socketType></outgoingServer></emailProvider></clientConfig>`,
	} {
		if _, ok := parseAutoconfig([]byte(body), "person@example.org"); ok {
			t.Fatalf("malformed autoconfig was accepted: %s", body)
		}
	}
}

func TestFallbackGuessWhenDiscoverySourcesFail(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})}
	manager := New(Options{
		HTTPClient: client,
		LookupMX: func(context.Context, string) ([]*net.MX, error) {
			return nil, errors.New("dns unavailable")
		},
	})
	result, err := manager.Discover(context.Background(), "person@example.org")
	if err != nil {
		t.Fatal(err)
	}
	if result.Source != sourceGuess || result.ProviderID != "custom" ||
		result.IMAPHost != "imap.example.org" || result.SMTPHost != "smtp.example.org" ||
		result.IMAPSecurity != "tls" || result.AuthType != authPassword {
		t.Fatalf("fallback discovery = %+v", result)
	}
}

func TestDiscoveryRejectsInvalidEmail(t *testing.T) {
	manager := New(Options{})
	for _, email := range []string{"", "not-an-email", "person@localhost", "person@-example.org", "Name <person@example.org>"} {
		if _, err := manager.Discover(context.Background(), email); err == nil {
			t.Fatalf("invalid email %q was accepted", email)
		}
	}
}

func TestDiscoverySupportsPunycodeDomains(t *testing.T) {
	manager := New(Options{
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("offline")
		})},
		LookupMX: func(context.Context, string) ([]*net.MX, error) {
			return nil, errors.New("dns unavailable")
		},
	})
	result, err := manager.Discover(context.Background(), "person@example.中国")
	if err != nil {
		t.Fatalf("IDN discovery failed: %v", err)
	}
	if result.IMAPHost != "imap.example.xn--fiqs8s" || result.SMTPHost != "smtp.example.xn--fiqs8s" {
		t.Fatalf("IDN discovery result = %+v", result)
	}
}

func TestSafeHTTPClientRefusesPrivateDestinations(t *testing.T) {
	server := &http.Server{Handler: http.NotFoundHandler()}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	client := safeHTTPClient()
	if _, err := client.Get("http://" + listener.Addr().String()); err == nil {
		t.Fatal("safe autoconfig client connected to a loopback destination")
	}
}

func TestMXProviderOnlyUsesPreferenceOrder(t *testing.T) {
	records := []*net.MX{
		{Host: "contoso-com.mail.protection.outlook.com.", Pref: 20},
		{Host: "aspmx.l.google.com.", Pref: 10},
	}
	preset, ok := presetFromMX(records)
	if !ok || preset.ID != "gmail" {
		t.Fatalf("MX preference order chose %+v, want gmail", preset)
	}
}
