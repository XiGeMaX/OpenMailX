package httpapi

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
)

func newHTTPTestServerWithAllowedHosts(
	t *testing.T,
	allowedHosts []string,
) (*service.Service, *httptest.Server) {
	t.Helper()
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x73}, 32))
	if err != nil {
		t.Fatalf("open encrypted store: %v", err)
	}
	app := service.New(database)
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	api := New(app, testSessionToken, logger)
	api.SetAllowedHosts(allowedHosts)
	server := httptest.NewServer(api.Handler())
	t.Cleanup(server.Close)
	return app, server
}

func TestAllowedHostsAdmitPublishedWebAndDockerHosts(t *testing.T) {
	_, server := newHTTPTestServerWithAllowedHosts(t, []string{
		"nas.local:8787",
		"https://mail.example.com",
	})
	for _, host := range []string{"nas.local:8787", "mail.example.com", "mail.example.com:443", "mail.example.com:8443"} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/healthz", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Host = host
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("allowed host %q status = %d, want 200", host, response.StatusCode)
		}
	}
	for _, host := range []string{"attacker.example", "nas.local", "nas.local:9999"} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/healthz", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Host = host
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			t.Fatalf("unlisted host %q status = %d, want 403", host, response.StatusCode)
		}
	}
}

func TestAllowedHostsWildcardAdmitsAnyHost(t *testing.T) {
	_, server := newHTTPTestServerWithAllowedHosts(t, []string{"*"})
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "192.168.1.50:8787"
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("wildcard allowed host status = %d, want 200", response.StatusCode)
	}
}

func TestHostAuthorityMatches(t *testing.T) {
	for _, test := range []struct {
		entry    string
		hostport string
		want     bool
	}{
		{"mail.example.com", "mail.example.com", true},
		{"mail.example.com", "mail.example.com:443", true},
		{"mail.example.com:443", "mail.example.com", true},
		{"mail.example.com:443", "mail.example.com:443", true},
		{"mail.example.com:8443", "mail.example.com:8443", true},
		{"mail.example.com:8443", "mail.example.com", false},
		{"mail.example.com:8443", "mail.example.com:443", false},
		{"nas.local:8787", "nas.local:8787", true},
		{"nas.local:8787", "nas.local", false},
		{"[::1]:8787", "[::1]:8787", true},
		{"mail.example.com", "other.example.com", false},
	} {
		if got := hostAuthorityMatches(test.entry, test.hostport); got != test.want {
			t.Fatalf("hostAuthorityMatches(%q, %q) = %v, want %v", test.entry, test.hostport, got, test.want)
		}
	}
}
