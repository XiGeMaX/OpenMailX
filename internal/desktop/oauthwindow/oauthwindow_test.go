package oauthwindow

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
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

func TestManagerPrefersSystemDefaultBrowser(t *testing.T) {
	var openedURL string
	fallbackCalled := false
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string {
			fallbackCalled = true
			return "/browser"
		},
		startWindow: func(string, string, string) (windowProcess, error) {
			fallbackCalled = true
			return windowProcess{}, nil
		},
		openDefault: func(authorizationURL string) error {
			openedURL = authorizationURL
			return nil
		},
	}

	mode, err := manager.Open("state", testGoogleAuthorizationURL)
	if err != nil || mode != ModeSystemBrowser {
		t.Fatalf("open() = %q, %v, want %q", mode, err, ModeSystemBrowser)
	}
	if openedURL != testGoogleAuthorizationURL || fallbackCalled {
		t.Fatalf("system browser URL = %q, fallback called = %v", openedURL, fallbackCalled)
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

func TestManagerFallsBackToStandaloneBrowserWindow(t *testing.T) {
	var fallbackURL string
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/broken-browser" },
		startWindow: func(browserPath, profileDirectory, authorizationURL string) (windowProcess, error) {
			fallbackURL = authorizationURL
			return windowProcess{alive: func() bool { return true }}, nil
		},
		openDefault: func(string) error {
			return errors.New("default browser unavailable")
		},
	}

	mode, err := manager.Open("state", testMicrosoftAuthorizationURL)
	if err != nil || mode != ModeDedicatedWindow || fallbackURL != testMicrosoftAuthorizationURL {
		t.Fatalf("open() = %q, %q, %v", mode, fallbackURL, err)
	}
}

func TestManagerReportsFailureWhenBothBrowsersFail(t *testing.T) {
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/broken-browser" },
		startWindow: func(string, string, string) (windowProcess, error) {
			return windowProcess{}, errors.New("fallback unavailable")
		},
		openDefault: func(string) error {
			return errors.New("default unavailable")
		},
	}

	if _, err := manager.Open("state", testGoogleAuthorizationURL); err == nil {
		t.Fatal("Open() succeeded without launching either browser")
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

func TestBrowserLauncherHelperProcess(t *testing.T) {
	if os.Getenv("OPENMAILX_BROWSER_HELPER") != "1" {
		return
	}
	switch os.Getenv("OPENMAILX_BROWSER_MODE") {
	case "fail":
		os.Exit(2)
	case "wait":
		time.Sleep(300 * time.Millisecond)
	}
	os.Exit(0)
}

func browserHelperCommand(mode string) *exec.Cmd {
	command := exec.Command(os.Args[0], "-test.run=^TestBrowserLauncherHelperProcess$")
	command.Env = append(
		os.Environ(),
		"OPENMAILX_BROWSER_HELPER=1",
		"OPENMAILX_BROWSER_MODE="+mode,
	)
	return command
}

func TestStartBrowserCommandReportsFastFailure(t *testing.T) {
	if err := startBrowserCommand(browserHelperCommand("fail"), time.Second); err == nil {
		t.Fatal("browser launcher success was reported before a fast non-zero exit was observed")
	}
}

func TestStartBrowserCommandAcceptsQuickZeroExit(t *testing.T) {
	if err := startBrowserCommand(browserHelperCommand("exit"), time.Second); err != nil {
		t.Fatalf("successful browser launcher exit returned an error: %v", err)
	}
}

func TestStartBrowserCommandAcceptsRunningLauncher(t *testing.T) {
	if err := startBrowserCommand(browserHelperCommand("wait"), 20*time.Millisecond); err != nil {
		t.Fatalf("running browser launcher returned an error: %v", err)
	}
}

func TestLaunchFirstBrowserRetriesFastFailures(t *testing.T) {
	attempts := 0
	err := launchFirstBrowser(
		[]string{"missing", "fails", "succeeds"},
		testGoogleAuthorizationURL,
		func(candidate string) (string, error) {
			if candidate == "missing" {
				return "", exec.ErrNotFound
			}
			return "/" + candidate, nil
		},
		func(provider, _ string) *exec.Cmd {
			attempts++
			if provider == "/fails" {
				return browserHelperCommand("fail")
			}
			return browserHelperCommand("exit")
		},
		time.Second,
	)
	if err != nil {
		t.Fatalf("browser candidate fallback: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("browser launch attempts = %d, want 2", attempts)
	}
}
