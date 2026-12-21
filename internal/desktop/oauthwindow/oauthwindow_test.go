package oauthwindow

import (
	"errors"
	"strings"
	"testing"
)

const (
	testGoogleAuthorizationURL    = "https://accounts.google.com/o/oauth2/v2/auth?response_type=code&client_id=client&redirect_uri=http%3A%2F%2Flocalhost%3A43123%2Foauth%2Fcallback&state=state&code_challenge=challenge&code_challenge_method=S256"
	testMicrosoftAuthorizationURL = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize?response_type=code&client_id=client&redirect_uri=http%3A%2F%2Flocalhost%3A43123%2Foauth%2Fcallback&state=state&code_challenge=challenge&code_challenge_method=S256"
)

func TestValidateAuthorizationURL(t *testing.T) {
	for _, rawURL := range []string{testGoogleAuthorizationURL, testMicrosoftAuthorizationURL} {
		if err := ValidateAuthorizationURL(rawURL); err != nil {
			t.Errorf("ValidateAuthorizationURL(%q) = %v", rawURL, err)
		}
	}

	tests := map[string]string{
		"untrusted host":               strings.Replace(testGoogleAuthorizationURL, "accounts.google.com", "accounts.google.com.attacker.example", 1),
		"plain HTTP":                   strings.Replace(testGoogleAuthorizationURL, "https://", "http://", 1),
		"wrong endpoint":               strings.Replace(testGoogleAuthorizationURL, "/o/oauth2/v2/auth", "/o/oauth2/v2/device", 1),
		"extra Microsoft path segment": strings.Replace(testMicrosoftAuthorizationURL, "/common/oauth2", "/common/extra/oauth2", 1),
		"remote callback":              strings.Replace(testGoogleAuthorizationURL, "localhost", "attacker.example", 1),
		"callback path":                strings.Replace(testGoogleAuthorizationURL, "%2Foauth%2Fcallback", "%2Foauth%2Fother", 1),
		"missing PKCE":                 strings.Replace(testGoogleAuthorizationURL, "&code_challenge=challenge", "", 1),
	}
	for name, rawURL := range tests {
		t.Run(name, func(t *testing.T) {
			if err := ValidateAuthorizationURL(rawURL); err == nil {
				t.Fatalf("ValidateAuthorizationURL(%q) accepted an invalid URL", rawURL)
			}
		})
	}
}

func TestManagerPrefersStandaloneBrowserWindow(t *testing.T) {
	var startedPath, startedProfile, startedURL string
	defaultCalled := false
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/browser" },
		startWindow: func(browserPath, profileDirectory, authorizationURL string) (windowProcess, error) {
			startedPath = browserPath
			startedProfile = profileDirectory
			startedURL = authorizationURL
			return windowProcess{alive: func() bool { return true }}, nil
		},
		openDefault: func(string) error {
			defaultCalled = true
			return nil
		},
	}

	mode, err := manager.Open("state", testGoogleAuthorizationURL)
	if err != nil || mode != ModeDedicatedWindow {
		t.Fatalf("open() = %q, %v, want %q", mode, err, ModeDedicatedWindow)
	}
	if startedPath != "/browser" || startedProfile != manager.profileDirectory ||
		startedURL != testGoogleAuthorizationURL || defaultCalled {
		t.Fatalf("standalone launch = %q %q %q, default called = %v", startedPath, startedProfile, startedURL, defaultCalled)
	}
}

func TestManagerClosesManagedWindow(t *testing.T) {
	terminated := false
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/browser" },
		startWindow: func(string, string, string) (windowProcess, error) {
			return windowProcess{
				alive: func() bool { return !terminated },
				terminate: func() error {
					terminated = true
					return nil
				},
			}, nil
		},
	}
	if _, err := manager.Open("state", testGoogleAuthorizationURL); err != nil {
		t.Fatal(err)
	}
	manager.Close("state")
	if !terminated {
		t.Fatal("Close() did not terminate the managed authorization window")
	}
}

func TestManagerFallsBackToSystemBrowser(t *testing.T) {
	var fallbackURL string
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/broken-browser" },
		startWindow: func(string, string, string) (windowProcess, error) {
			return windowProcess{}, errors.New("unavailable")
		},
		openDefault: func(authorizationURL string) error {
			fallbackURL = authorizationURL
			return nil
		},
	}

	mode, err := manager.Open("state", testMicrosoftAuthorizationURL)
	if err != nil || mode != ModeSystemBrowser || fallbackURL != testMicrosoftAuthorizationURL {
		t.Fatalf("open() = %q, %q, %v", mode, fallbackURL, err)
	}
}

func TestManagerRejectsMismatchedFlow(t *testing.T) {
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string {
			t.Fatal("browser lookup ran for a mismatched authorization flow")
			return ""
		},
	}
	if _, err := manager.Open("different-flow", testGoogleAuthorizationURL); err == nil {
		t.Fatal("Open() accepted an authorization window for a different flow")
	}
}
