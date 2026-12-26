package httpapi

import (
	"net"
	"net/url"
	"strings"
)

// SetAllowedHosts registers operator-approved host authorities that may reach
// this API in addition to loopback hosts and the configured OAuth callback
// authority. Entries use "host" or "host:port" form; a scheme and path are
// accepted and ignored. The single entry "*" allows every Host header and is
// meant for explicitly published deployments such as the Docker image.
func (s *Server) SetAllowedHosts(entries []string) {
	s.allowedHosts = normalizeAllowedHosts(entries)
}

func normalizeAllowedHosts(entries []string) []string {
	result := make([]string, 0, len(entries))
	for _, entry := range entries {
		value := strings.ToLower(strings.TrimSpace(entry))
		if index := strings.Index(value, "://"); index >= 0 {
			value = value[index+3:]
		}
		if index := strings.IndexAny(value, "/?#"); index >= 0 {
			value = value[:index]
		}
		value = strings.TrimSuffix(value, ".")
		if value == "" {
			continue
		}
		result = append(result, value)
	}
	return result
}

// allowedRequestHost reports whether a request Host header belongs to an
// allowed authority. Loopback hosts are handled separately by the guard.
func (s *Server) allowedRequestHost(hostport string) bool {
	hostport = strings.ToLower(strings.TrimSpace(hostport))
	if hostport == "" {
		return false
	}
	for _, entry := range s.allowedHosts {
		if entry == "*" || hostAuthorityMatches(entry, hostport) {
			return true
		}
	}
	if s.service != nil {
		if callback, err := url.Parse(s.service.MailOAuthCallbackURL()); err == nil && callback.Host != "" {
			if hostAuthorityMatches(strings.ToLower(callback.Host), hostport) {
				return true
			}
		}
	}
	return false
}

// hostAuthorityMatches compares a configured "host" or "host:port" authority
// with a request Host header. A host-only entry matches any port; a port entry
// also matches the Host header without a port when the port is a default HTTP
// or HTTPS port, because browsers omit default ports from the Host header.
func hostAuthorityMatches(entry, hostport string) bool {
	entryHost, entryPort := splitAuthority(entry)
	host, port := splitAuthority(hostport)
	if entryHost == "" || !strings.EqualFold(entryHost, host) {
		return false
	}
	if entryPort == "" {
		return true
	}
	if port == entryPort {
		return true
	}
	return port == "" && (entryPort == "80" || entryPort == "443")
}

func splitAuthority(authority string) (string, string) {
	authority = strings.TrimSpace(authority)
	if host, port, err := net.SplitHostPort(authority); err == nil {
		return strings.Trim(host, "[]"), port
	}
	return strings.Trim(authority, "[]"), ""
}
