package httpapi

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
)

func newHTTPTestServerWithAllowedHosts(
	t *testing.T,
	oauthConfig mailoauth.Config,
	allowedHosts []string,
) (*service.Service, *httptest.Server) {
	t.Helper()
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x73}, 32))
	if err != nil {
		t.Fatalf("open encrypted store: %v", err)
	}
	app := service.NewWithOAuth(database, oauthConfig)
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
	_, server := newHTTPTestServerWithAllowedHosts(t, mailoauth.Config{}, []string{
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

func TestConfiguredOAuthCallbackOriginIsAllowedForWebApp(t *testing.T) {
	_, server := newHTTPTestServerWithAllowedHosts(t, mailoauth.Config{
		CallbackURL: "https://mail.example.com/oauth/callback",
	}, nil)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "mail.example.com"
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("configured callback origin status = %d, want 200", response.StatusCode)
	}

	request, err = http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "other.example.com"
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("unrelated host status = %d, want 403", response.StatusCode)
	}
}

func TestAllowedHostsAcceptHTTPSOriginOnSameHost(t *testing.T) {
	app, server := newHTTPTestServerWithAllowedHosts(t, mailoauth.Config{
		CallbackURL: "https://mail.example.com/oauth/callback",
	}, nil)
	_, userToken := registerHTTPAdmin(t, app)
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+"/api/v1/accounts",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "mail.example.com"
	request.Header.Set("Origin", "https://mail.example.com")
	setUserSession(request, userToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode == http.StatusForbidden && strings.Contains(string(body), "CROSS_SITE_REQUEST") {
		t.Fatalf("same-host HTTPS origin was rejected: %s", body)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("same-host HTTPS origin status = %d, body = %s", response.StatusCode, body)
	}
}

func TestAllowedHostsWildcardAdmitsAnyHost(t *testing.T) {
	_, server := newHTTPTestServerWithAllowedHosts(t, mailoauth.Config{}, []string{"*"})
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

func TestOAuthReturnOriginForAllowedHosts(t *testing.T) {
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x73}, 32))
	if err != nil {
		t.Fatal(err)
	}
	app := service.NewWithOAuth(database, mailoauth.Config{CallbackURL: "https://mail.example.com/oauth/callback"})
	t.Cleanup(func() { _ = app.Close() })
	api := New(app, testSessionToken, slog.New(slog.NewTextHandler(io.Discard, nil)))
	api.SetAllowedHosts([]string{"nas.local:8787"})

	request := httptest.NewRequest(http.MethodPost, "http://mail.example.com/api/v1/accounts/oauth/flows/x/current-tab", nil)
	request.Host = "mail.example.com"
	origin, err := api.oauthReturnOriginForRequest(request)
	if err != nil || origin != "https://mail.example.com" {
		t.Fatalf("callback-origin return origin = %q, %v", origin, err)
	}

	request = httptest.NewRequest(http.MethodPost, "http://nas.local:8787/api/v1/accounts/oauth/flows/x/current-tab", nil)
	request.Host = "nas.local:8787"
	origin, err = api.oauthReturnOriginForRequest(request)
	if err != nil || origin != "http://nas.local:8787" {
		t.Fatalf("docker return origin = %q, %v", origin, err)
	}

	request = httptest.NewRequest(http.MethodPost, "http://nas.local:8787/api/v1/accounts/oauth/flows/x/current-tab", nil)
	request.Host = "nas.local:8787"
	request.Header.Set("X-Forwarded-Proto", "https")
	origin, err = api.oauthReturnOriginForRequest(request)
	if err != nil || origin != "https://nas.local:8787" {
		t.Fatalf("forwarded https return origin = %q, %v", origin, err)
	}

	request = httptest.NewRequest(http.MethodPost, "http://attacker.example/api/v1/accounts/oauth/flows/x/current-tab", nil)
	request.Host = "attacker.example"
	if _, err := api.oauthReturnOriginForRequest(request); err == nil {
		t.Fatal("unlisted host was accepted as an OAuth return origin")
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
