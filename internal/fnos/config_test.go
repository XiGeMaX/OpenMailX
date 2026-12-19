//go:build fnos

package fnos

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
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
