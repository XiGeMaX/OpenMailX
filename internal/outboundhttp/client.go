package outboundhttp

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

type Options struct {
	Timeout        time.Duration
	AllowedSchemes []string
	MaxRedirects   int
}

var (
	nonPublicIPv4 = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("255.255.255.255/32"),
	}
	nonPublicIPv6 = []netip.Prefix{
		netip.MustParsePrefix("100::/64"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
	}
	wellKnownNAT64 = netip.MustParsePrefix("64:ff9b::/96")
)

func NewPublicClient(options Options) *http.Client {
	allowedSchemes := make(map[string]bool)
	for _, scheme := range options.AllowedSchemes {
		if normalized := strings.ToLower(strings.TrimSpace(scheme)); normalized != "" {
			allowedSchemes[normalized] = true
		}
	}
	if len(allowedSchemes) == 0 {
		allowedSchemes["http"] = true
		allowedSchemes["https"] = true
	}
	maxRedirects := options.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = 5
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:             nil,
		ForceAttemptHTTP2: true,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
		DialContext: publicDialContext(dialer),
	}
	return &http.Client{
		Transport: transport,
		Timeout:   options.Timeout,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			return validateRequestURL(request.URL.Scheme, request.URL.Hostname(), request.URL.User, allowedSchemes)
		},
	}
}

func publicDialContext(dialer *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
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
			if !IsPublicIP(address.IP) {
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
		return nil, errors.New("external destination is not a public address")
	}
}

func validateRequestURL(scheme, host string, user *url.Userinfo, allowedSchemes map[string]bool) error {
	if !allowedSchemes[strings.ToLower(scheme)] || host == "" || user != nil {
		return errors.New("external URL is not allowed")
	}
	return nil
}

func IsPublicIP(ip net.IP) bool {
	address, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	address = address.Unmap()
	if !address.IsValid() || !address.IsGlobalUnicast() || address.IsPrivate() ||
		address.IsLoopback() || address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() ||
		address.IsInterfaceLocalMulticast() || address.IsMulticast() || address.IsUnspecified() {
		return false
	}
	prefixes := nonPublicIPv6
	if address.Is4() {
		prefixes = nonPublicIPv4
	}
	for _, prefix := range prefixes {
		if prefix.Contains(address) {
			return false
		}
	}
	if wellKnownNAT64.Contains(address) {
		bytes := address.As16()
		embedded := netip.AddrFrom4([4]byte{bytes[12], bytes[13], bytes[14], bytes[15]})
		return IsPublicIP(net.IP(embedded.AsSlice()))
	}
	return true
}
