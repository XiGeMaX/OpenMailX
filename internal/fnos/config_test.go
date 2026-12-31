//go:build fnos

package fnos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/platformcaps"
)

func TestLoadNetworkConfigFailsClosed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		contents    string
		wantEnabled bool
		wantError   bool
	}{
		{name: "disabled", contents: `{"bind_address":"","service_port":0}`},
		{name: "valid", contents: `{"bind_address":"127.0.0.1","service_port":8787}`, wantEnabled: true},
		{name: "partial", contents: `{"bind_address":"127.0.0.1","service_port":0}`, wantError: true},
		{name: "bad port", contents: `{"bind_address":"127.0.0.1","service_port":70000}`, wantError: true},
		{name: "bad address", contents: `{"bind_address":"example nas","service_port":8787}`, wantError: true},
		{name: "malformed", contents: `{"bind_address":`, wantError: true},
	}
	for _, test := range cases {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "network.json")
			if err := os.WriteFile(path, []byte(test.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			_, enabled, err := LoadNetworkConfig(path)
			if (err != nil) != test.wantError {
				t.Fatalf("LoadNetworkConfig() error = %v, wantError %v", err, test.wantError)
			}
			if enabled != test.wantEnabled {
				t.Fatalf("LoadNetworkConfig() enabled = %v, want %v", enabled, test.wantEnabled)
			}
		})
	}
}

func TestLoadNetworkConfigMissingIsDisabled(t *testing.T) {
	t.Parallel()
	_, enabled, err := LoadNetworkConfig(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil || enabled {
		t.Fatalf("missing config = enabled %v, error %v", enabled, err)
	}
}

func TestWriteNetworkConfigReplacesSymlinkAtomically(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "network.json")
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if err := writeNetworkConfig(path, networkConfig{BindAddress: "127.0.0.1", ServicePort: 8787}); err != nil {
		t.Fatalf("writeNetworkConfig(): %v", err)
	}
	if contents, err := os.ReadFile(outside); err != nil || string(contents) != "keep" {
		t.Fatalf("symlink target was changed: contents=%q err=%v", contents, err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatalf("configuration mode = %v, want regular 0600", info.Mode())
	}
	config, enabled, err := LoadNetworkConfig(path)
	if err != nil || !enabled || config.BindAddress != "127.0.0.1" || config.ServicePort != 8787 {
		t.Fatalf("written configuration = %#v, enabled %v, error %v", config, enabled, err)
	}
}

func TestWriteNetworkConfigRejectsInvalidInputWithoutChangingFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "network.json")
	if err := os.WriteFile(path, []byte(`{"bind_address":"127.0.0.1","service_port":8787}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeNetworkConfig(path, networkConfig{BindAddress: "example nas", ServicePort: 8787}); err == nil {
		t.Fatal("invalid configuration was written")
	}
	contents, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(contents), `"127.0.0.1"`) {
		t.Fatalf("existing configuration was changed: contents=%q err=%v", contents, err)
	}
}

func TestStandaloneTCPControllerFailuresKeepWorkingListener(t *testing.T) {
	path := filepath.Join(t.TempDir(), "network.json")
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{
		StandaloneTCP: platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigMissing},
	})
	controller := newStandaloneTCPController(
		path,
		handler,
		handler,
		capabilities,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	t.Cleanup(func() {
		shutdownContext, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = controller.Shutdown(shutdownContext)
	})
	controller.Start()
	initial := controller.Status()
	if initial.Enabled || initial.Available || initial.Reason != platformcaps.ReasonConfigMissing {
		t.Fatalf("initial status = %+v", initial)
	}
	initialCapability, _ := capabilities.Get(platformcaps.APIStandaloneTCP)
	if initialCapability.Enabled || initialCapability.Available ||
		initialCapability.Reason != platformcaps.ReasonConfigMissing {
		t.Fatalf("initial capability = %+v", initialCapability)
	}

	firstPort := unusedTCPPort(t)
	status, err := controller.Configure("127.0.0.1", firstPort)
	if err != nil {
		t.Fatalf("initial Configure(): %v", err)
	}
	if !status.Enabled || !status.Available || status.BindAddress != "127.0.0.1" || status.ServicePort != firstPort {
		t.Fatalf("initial status = %+v", status)
	}
	assertStandaloneTCPReachable(t, firstPort)

	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	secondPort := occupied.Addr().(*net.TCPAddr).Port
	if _, err := controller.Configure("127.0.0.1", secondPort); !errors.Is(err, errStandaloneTCPBind) {
		t.Fatalf("Configure() bind error = %v, want %v", err, errStandaloneTCPBind)
	}
	status = controller.Status()
	if !status.Enabled || !status.Available || status.ServicePort != firstPort {
		t.Fatalf("failed update changed status: %+v", status)
	}
	config, enabled, err := LoadNetworkConfig(path)
	if err != nil || !enabled || config.ServicePort != firstPort {
		t.Fatalf("failed update changed file: config=%#v enabled=%v err=%v", config, enabled, err)
	}
	assertStandaloneTCPReachable(t, firstPort)

	disabled, err := controller.Configure("", 0)
	if err != nil {
		t.Fatalf("disable Configure(): %v", err)
	}
	if disabled.Enabled || disabled.Available || disabled.Reason != platformcaps.ReasonConfigMissing {
		t.Fatalf("disabled status = %+v", disabled)
	}
	capability, _ := capabilities.Get(platformcaps.APIStandaloneTCP)
	if capability.Enabled || capability.Available || capability.Reason != platformcaps.ReasonConfigMissing {
		t.Fatalf("disabled capability = %+v", capability)
	}
	config, enabled, err = LoadNetworkConfig(path)
	if err != nil || enabled || config.ServicePort != 0 {
		t.Fatalf("disabled file = %#v enabled=%v err=%v", config, enabled, err)
	}
	if connection, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(firstPort)), 150*time.Millisecond); err == nil {
		_ = connection.Close()
		t.Fatal("standalone listener still accepted connections after disable")
	}
}

func TestStandaloneTCPControllerSaveFailureKeepsWorkingListener(t *testing.T) {
	path := filepath.Join(t.TempDir(), "network.json")
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{
		StandaloneTCP: platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigMissing},
	})
	controller := newStandaloneTCPController(
		path,
		handler,
		handler,
		capabilities,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	t.Cleanup(func() {
		shutdownContext, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = controller.Shutdown(shutdownContext)
	})
	controller.Start()

	firstPort := unusedTCPPort(t)
	if _, err := controller.Configure("127.0.0.1", firstPort); err != nil {
		t.Fatalf("initial Configure(): %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	secondPort := unusedTCPPort(t)
	if _, err := controller.Configure("127.0.0.1", secondPort); !errors.Is(err, errStandaloneTCPPersist) {
		t.Fatalf("Configure() save error = %v, want %v", err, errStandaloneTCPPersist)
	}
	status := controller.Status()
	if !status.Enabled || !status.Available || status.ServicePort != firstPort {
		t.Fatalf("failed save changed status: %+v", status)
	}
	assertStandaloneTCPReachable(t, firstPort)
	if connection, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(secondPort)), 150*time.Millisecond); err == nil {
		_ = connection.Close()
		t.Fatal("failed save left the replacement listener open")
	}
}

func unusedTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func assertStandaloneTCPReachable(t *testing.T, port int) {
	t.Helper()
	response, err := http.Get("http://" + net.JoinHostPort("127.0.0.1", fmt.Sprint(port)) + "/api/v1/bootstrap")
	if err != nil {
		t.Fatalf("standalone listener is unreachable: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("standalone response status = %d, want %d", response.StatusCode, http.StatusNoContent)
	}
}

func TestGatewayIdentityValidation(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequest("GET", "/", nil)
	request.Header.Set("X-Trim-Userid", "1000")
	request.Header.Set("X-Trim-Username", "owner")
	request.Header.Set("X-Trim-Isadmin", "true")
	identity, err := readGatewayIdentity(request)
	if err != nil || identity.externalUserID != "1000" || !identity.administrator {
		t.Fatalf("readGatewayIdentity() = %#v, %v", identity, err)
	}
	request.Header.Set("X-Trim-Isadmin", "1")
	if _, err := readGatewayIdentity(request); err == nil {
		t.Fatal("ambiguous administrator value was accepted")
	}
}

func TestSameOriginBoundary(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequest("POST", "https://nas.example/app/openmailx/ui-api/api/v1/accounts", nil)
	request.Host = "nas.example"
	request.Header.Set("Origin", "https://nas.example")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	if !validSameOrigin(request) {
		t.Fatal("same-origin change request was rejected")
	}
	request.Header.Set("Origin", "https://attacker.example")
	if validSameOrigin(request) {
		t.Fatal("cross-origin change request was accepted")
	}
	request.Header.Set("Origin", "https://nas.example")
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	if validSameOrigin(request) {
		t.Fatal("cross-site fetch metadata was accepted")
	}
}

func TestGatewayRequestBoundary(t *testing.T) {
	t.Parallel()

	newRequest := func(origin string) *http.Request {
		request := httptest.NewRequest("POST", "https://nas.example/app/openmailx/ui-api/fnos/login", nil)
		request.Host = "nas.example"
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		request.Header.Set("X-OpenMailX-Session", "bootstrap-token")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		return request
	}

	for _, origin := range []string{"", "null"} {
		request := newRequest(origin)
		if !validGatewayRequest(request, "bootstrap-token") {
			t.Fatalf("WebView request with Origin %q and bootstrap token was rejected", origin)
		}
		request.Header.Del("X-OpenMailX-Session")
		if validGatewayRequest(request, "bootstrap-token") {
			t.Fatalf("WebView request with Origin %q and no bootstrap token was accepted", origin)
		}
	}

	// The fnOS mobile App loads the gateway page as an opaque-origin document:
	// its WebView reports Origin: null and cross-site fetch metadata even for
	// the page's own writes. The bootstrap token is the only proof that page
	// can send, so it has to be considered before the fetch metadata.
	mobile := newRequest("null")
	mobile.Header.Set("Sec-Fetch-Site", "cross-site")
	if !validGatewayRequest(mobile, "bootstrap-token") {
		t.Fatal("opaque-origin mobile WebView request with the bootstrap token was rejected")
	}
	mobile.Header.Del("X-OpenMailX-Session")
	if validGatewayRequest(mobile, "bootstrap-token") {
		t.Fatal("opaque-origin mobile WebView request without the bootstrap token was accepted")
	}

	request := newRequest("")
	request.Header.Set("X-OpenMailX-Session", "wrong-token")
	if validGatewayRequest(request, "bootstrap-token") {
		t.Fatal("WebView request with a wrong bootstrap token was accepted")
	}

	// A page on another origin cannot read session-config.js, so it has no
	// bootstrap token to present.
	request = newRequest("https://attacker.example")
	request.Header.Del("X-OpenMailX-Session")
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	if validGatewayRequest(request, "bootstrap-token") {
		t.Fatal("cross-site request was accepted")
	}

	request = newRequest("https://attacker.example")
	request.Header.Del("X-OpenMailX-Session")
	if validGatewayRequest(request, "bootstrap-token") {
		t.Fatal("foreign Origin without the bootstrap token was accepted")
	}

	request = newRequest("")
	request.Header.Del("X-OpenMailX-Session")
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	if validGatewayRequest(request, "bootstrap-token") {
		t.Fatal("cross-site fetch metadata was accepted")
	}
}

func TestGatewayRequestBoundaryTrustsForwardedBrowserAuthority(t *testing.T) {
	t.Parallel()

	newForwardedRequest := func(origin string) *http.Request {
		request := httptest.NewRequest("POST", "http://gateway/app/openmailx/ui-api/fnos/login", nil)
		// fnOS forwards the socket-facing host and passes the address the
		// device actually opened in the X-Forwarded-* headers.
		request.Host = "gateway"
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		request.Header.Set("X-Forwarded-Host", "192.168.5.128")
		request.Header.Set("X-Forwarded-Proto", "http")
		request.Header.Set("X-Forwarded-Port", "25928")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		return request
	}

	if !validGatewayRequest(newForwardedRequest("http://192.168.5.128:25928"), "bootstrap-token") {
		t.Fatal("same-origin gateway request behind X-Forwarded-* was rejected")
	}
	if validGatewayRequest(newForwardedRequest("https://attacker.example"), "bootstrap-token") {
		t.Fatal("foreign Origin was accepted because of X-Forwarded-* headers")
	}
	if validGatewayRequest(newForwardedRequest("https://192.168.5.128:25928"), "bootstrap-token") {
		t.Fatal("Origin scheme that contradicts X-Forwarded-Proto was accepted")
	}
	if validGatewayRequest(newForwardedRequest("http://192.168.5.128:9443"), "bootstrap-token") {
		t.Fatal("Origin port that contradicts X-Forwarded-Port was accepted")
	}

	forwardedWithPort := newForwardedRequest("https://nas.example:8443")
	forwardedWithPort.Header.Set("X-Forwarded-Host", "nas.example:8443")
	forwardedWithPort.Header.Set("X-Forwarded-Proto", "https")
	forwardedWithPort.Header.Del("X-Forwarded-Port")
	if !validGatewayRequest(forwardedWithPort, "bootstrap-token") {
		t.Fatal("X-Forwarded-Host that already carries a port was rejected")
	}

	hostOnly := newForwardedRequest("http://nas.example")
	hostOnly.Header.Del("X-Forwarded-Host")
	hostOnly.Header.Del("X-Forwarded-Proto")
	hostOnly.Header.Del("X-Forwarded-Port")
	hostOnly.Header.Set("X-Forwarded-Host", "nas.example")
	if !validGatewayRequest(hostOnly, "bootstrap-token") {
		t.Fatal("X-Forwarded-Host without a port was rejected")
	}

	malformed := newForwardedRequest("http://nas.example")
	malformed.Header.Set("X-Forwarded-Host", "nas.example/settings")
	if validGatewayRequest(malformed, "bootstrap-token") {
		t.Fatal("malformed X-Forwarded-Host was accepted")
	}
}

func TestPasswordLimiter(t *testing.T) {
	t.Parallel()
	limiter := newPasswordLimiter()
	for attempt := 0; attempt < 5; attempt++ {
		if !limiter.Allow("1000") {
			t.Fatalf("attempt %d was rate limited too early", attempt+1)
		}
	}
	if limiter.Allow("1000") {
		t.Fatal("sixth password attempt was accepted")
	}
	if !limiter.Allow("1001") {
		t.Fatal("one user's attempts blocked another user")
	}
	limiter.mu.Lock()
	limiter.attempts["1000"] = []time.Time{time.Now().Add(-16 * time.Minute)}
	limiter.mu.Unlock()
	if !limiter.Allow("1000") {
		t.Fatal("expired attempts were not released")
	}
}

func TestClearDirectoryTreeDoesNotFollowEscapingSymlink(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "owned")
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "remove.txt"), []byte("remove"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clearDirectoryTree(root); err != nil {
		t.Fatalf("clearDirectoryTree(): %v", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("owned root was not emptied: entries=%d err=%v", len(entries), err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "keep" {
		t.Fatalf("symlink target was modified: data=%q err=%v", data, err)
	}
}

func TestUninstallDefaultsToKeep(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	paths := Paths{
		PkgEtc:  filepath.Join(base, "etc"),
		PkgVar:  filepath.Join(base, "var"),
		PkgTmp:  filepath.Join(base, "tmp"),
		PkgHome: filepath.Join(base, "home"),
	}
	for _, directory := range []string{paths.PkgEtc, paths.PkgVar, paths.PkgTmp, paths.PkgHome} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	data := filepath.Join(paths.PkgHome, "mail.db")
	if err := os.WriteFile(data, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UninstallCallback(paths); err != nil {
		t.Fatalf("UninstallCallback() without state: %v", err)
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatalf("default uninstall changed persistent data: %v", err)
	}
}
