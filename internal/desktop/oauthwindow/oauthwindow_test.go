package oauthwindow

import (
	"context"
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
	publicCallbackURL := strings.Replace(
		testGoogleAuthorizationURL,
		"http%3A%2F%2Flocalhost%3A43123%2Foauth%2Fcallback",
		"https%3A%2F%2Fmail.example.test%2Foauth%2Fcallback",
		1,
	)
	if err := ValidateAuthorizationURL(publicCallbackURL); err != nil {
		t.Errorf("ValidateAuthorizationURL(public callback) = %v", err)
	}
	ipv4CallbackURL := strings.Replace(
		testGoogleAuthorizationURL,
		"localhost",
		"127.0.0.1",
		1,
	)
	if err := ValidateAuthorizationURL(ipv4CallbackURL); err != nil {
		t.Errorf("ValidateAuthorizationURL(IPv4 loopback callback) = %v", err)
	}
	ipv6CallbackURL := strings.Replace(
		testGoogleAuthorizationURL,
		"localhost",
		"%5B%3A%3A1%5D",
		1,
	)
	if err := ValidateAuthorizationURL(ipv6CallbackURL); err != nil {
		t.Errorf("ValidateAuthorizationURL(IPv6 loopback callback) = %v", err)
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

func TestManagerOpensDedicatedProtocolWindow(t *testing.T) {
	var openedURL string
	var callbackHandler func(string)
	var closeHandler func()
	closed := false
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/browser" },
		startWindow: func(browserPath, profileDirectory, authorizationURL string, onCallback func(string), onClosed func()) (windowProcess, error) {
			openedURL = authorizationURL
			callbackHandler = onCallback
			closeHandler = onClosed
			return windowProcess{alive: func() bool { return true }}, nil
		},
	}

	mode, err := manager.Open(
		"state",
		testGoogleAuthorizationURL,
		func(string) {},
		func() { closed = true },
	)
	if err != nil || mode != ModeDedicatedWindow {
		t.Fatalf("open() = %q, %v, want %q", mode, err, ModeDedicatedWindow)
	}
	if openedURL != testGoogleAuthorizationURL || callbackHandler == nil || closeHandler == nil {
		t.Fatalf("protocol window URL = %q, callback handler ready = %v, close handler ready = %v", openedURL, callbackHandler != nil, closeHandler != nil)
	}
	closeHandler()
	if !closed {
		t.Fatal("Open() did not forward the managed window close handler")
	}
}

func TestProtocolCallbackResultDistinguishesWindowClose(t *testing.T) {
	t.Run("independent close cancels flow", func(t *testing.T) {
		closed, callback, terminated := 0, 0, 0
		handleProtocolCallbackResult(
			context.Background(),
			oauthCallbackResult{err: errors.New("browser closed")},
			func() error {
				terminated++
				return nil
			},
			func(string) { callback++ },
			func() { closed++ },
		)
		if closed != 1 || callback != 0 || terminated != 1 {
			t.Fatalf("close counts: closed=%d callback=%d terminated=%d", closed, callback, terminated)
		}
	})

	t.Run("explicit cancellation does not cancel twice", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		closed, callback, terminated := 0, 0, 0
		handleProtocolCallbackResult(
			ctx,
			oauthCallbackResult{err: context.Canceled},
			func() error {
				terminated++
				return nil
			},
			func(string) { callback++ },
			func() { closed++ },
		)
		if closed != 0 || callback != 0 || terminated != 0 {
			t.Fatalf("cancellation counts: closed=%d callback=%d terminated=%d", closed, callback, terminated)
		}
	})

	t.Run("successful callback cannot become cancellation", func(t *testing.T) {
		closed, callback, terminated := 0, 0, 0
		handleProtocolCallbackResult(
			context.Background(),
			oauthCallbackResult{url: "http://localhost/callback?code=code"},
			func() error {
				terminated++
				return nil
			},
			func(url string) {
				callback++
				if !strings.Contains(url, "code=code") {
					t.Fatalf("callback URL = %q", url)
				}
			},
			func() { closed++ },
		)
		if closed != 0 || callback != 1 || terminated != 1 {
			t.Fatalf("success counts: closed=%d callback=%d terminated=%d", closed, callback, terminated)
		}
	})
}

func TestManagerPrefersDefaultChromiumForInterceptedWindow(t *testing.T) {
	var openedBrowser string
	var profileDirectory string
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findDefaultBrowser: func() preferredBrowser {
			return preferredBrowser{kind: browserChromium, executable: "/default-chrome"}
		},
		findBrowser: func() string {
			t.Fatal("fallback Chromium lookup ran before the default browser")
			return ""
		},
		openDefault: func(string) error {
			t.Fatal("the default browser was sent outside the controlled window")
			return nil
		},
		startWindow: func(browserPath, profilePath, _ string, _ func(string), _ func()) (windowProcess, error) {
			openedBrowser = browserPath
			profileDirectory = profilePath
			return windowProcess{alive: func() bool { return true }}, nil
		},
	}

	mode, err := manager.Open("state", testGoogleAuthorizationURL, func(string) {}, nil)
	if err != nil || mode != ModeDedicatedWindow {
		t.Fatalf("open() = %q, %v, want %q", mode, err, ModeDedicatedWindow)
	}
	if openedBrowser != "/default-chrome" || !strings.Contains(profileDirectory, "chromium") {
		t.Fatalf("default Chromium = %q, profile = %q", openedBrowser, profileDirectory)
	}
}

func TestBrowserProfileLeafIsolatesDifferentExecutables(t *testing.T) {
	chrome := browserProfileLeaf("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
	edge := browserProfileLeaf("/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge")
	if chrome == edge {
		t.Fatalf("different Chromium executables shared profile %q", chrome)
	}
	if chrome != browserProfileLeaf("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome") {
		t.Fatal("browser profile directory is not stable for the same executable")
	}
	if strings.ContainsAny(chrome, `/\`) || strings.Contains(chrome, "..") {
		t.Fatalf("browser profile leaf is not a safe path component: %q", chrome)
	}
	if browserProfileLeaf("/opt/Chrome/chrome") == browserProfileLeaf("/opt/chrome/chrome") {
		t.Fatal("case-distinct executable paths shared a browser profile")
	}
}

func TestManagerPrefersDefaultFirefoxForInterceptedWindow(t *testing.T) {
	var openedBrowser string
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findDefaultBrowser: func() preferredBrowser {
			return preferredBrowser{kind: browserFirefox, executable: "/default-firefox"}
		},
		findBrowser: func() string {
			t.Fatal("fallback Chromium lookup ran before default Firefox")
			return ""
		},
		openDefault: func(string) error {
			t.Fatal("default Firefox was sent outside the controlled authorization window")
			return nil
		},
		startFirefoxWindow: func(browserPath, _ string, _ string, _ func(string), _ func()) (windowProcess, error) {
			openedBrowser = browserPath
			return windowProcess{alive: func() bool { return true }}, nil
		},
	}

	mode, err := manager.Open("state", testMicrosoftAuthorizationURL, func(string) {}, nil)
	if err != nil || mode != ModeDedicatedWindow {
		t.Fatalf("open() = %q, %v, want %q", mode, err, ModeDedicatedWindow)
	}
	if openedBrowser != "/default-firefox" {
		t.Fatalf("default Firefox = %q", openedBrowser)
	}
}

func TestManagerUsesUnknownDefaultBrowserBeforeChromiumFallback(t *testing.T) {
	var openedURL string
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findDefaultBrowser: func() preferredBrowser { return preferredBrowser{} },
		findBrowser: func() string {
			t.Fatal("fallback Chromium lookup ran before the system default browser")
			return ""
		},
		openDefault: func(authorizationURL string) error {
			openedURL = authorizationURL
			return nil
		},
	}

	mode, err := manager.Open("state", testGoogleAuthorizationURL, func(string) {}, nil)
	if err != nil || mode != ModeSystemBrowser {
		t.Fatalf("open() = %q, %v, want %q", mode, err, ModeSystemBrowser)
	}
	if openedURL != testGoogleAuthorizationURL {
		t.Fatalf("system default browser URL = %q", openedURL)
	}
}

func TestManagerFallsBackToNormalDefaultBrowserAfterProtocolFailure(t *testing.T) {
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findDefaultBrowser: func() preferredBrowser {
			return preferredBrowser{kind: browserFirefox, executable: "/broken-firefox"}
		},
		startFirefoxWindow: func(string, string, string, func(string), func()) (windowProcess, error) {
			return windowProcess{}, errors.New("Firefox remote session unavailable")
		},
		openDefault: func(string) error { return nil },
		findBrowser: func() string {
			t.Fatal("fallback Chromium lookup ran after the default browser opened")
			return ""
		},
	}

	mode, err := manager.Open("state", testGoogleAuthorizationURL, func(string) {}, nil)
	if err != nil || mode != ModeSystemBrowser {
		t.Fatalf("open() = %q, %v, want %q", mode, err, ModeSystemBrowser)
	}
}

func TestManagerClosesManagedWindow(t *testing.T) {
	terminated := false
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/browser" },
		startWindow: func(string, string, string, func(string), func()) (windowProcess, error) {
			return windowProcess{
				alive: func() bool { return !terminated },
				terminate: func() error {
					terminated = true
					return nil
				},
			}, nil
		},
	}
	if _, err := manager.Open("state", testGoogleAuthorizationURL, func(string) {}, nil); err != nil {
		t.Fatal(err)
	}
	manager.Close("state")
	if !terminated {
		t.Fatal("Close() did not terminate the managed authorization window")
	}
}

func TestManagerIgnoresCallbacksFromReplacedFlow(t *testing.T) {
	var oldClose func()
	var oldCallback func(string)
	closedCount := 0
	callbackCount := 0
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/browser" },
		startWindow: func(_ string, _ string, _ string, callback func(string), closed func()) (windowProcess, error) {
			if oldClose == nil {
				oldCallback = callback
				oldClose = closed
				return windowProcess{
					alive:     func() bool { return true },
					terminate: func() error { return nil },
				}, nil
			}
			return windowProcess{alive: func() bool { return true }}, nil
		},
	}

	if _, err := manager.Open(
		"state",
		testGoogleAuthorizationURL,
		func(string) { callbackCount++ },
		func() { closedCount++ },
	); err != nil {
		t.Fatal(err)
	}
	secondAuthorizationURL := strings.Replace(testGoogleAuthorizationURL, "state=state", "state=second", 1)
	if _, err := manager.Open(
		"second",
		secondAuthorizationURL,
		func(string) { callbackCount++ },
		func() { closedCount++ },
	); err != nil {
		t.Fatal(err)
	}

	oldClose()
	oldCallback(testGoogleAuthorizationURL)
	if closedCount != 0 || callbackCount != 0 {
		t.Fatalf("replaced window callbacks ran: closed=%d callback=%d", closedCount, callbackCount)
	}
}

func TestManagerDoesNotReplaceClosedWindowForSameFlow(t *testing.T) {
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/browser" },
		startWindow: func(_ string, _ string, _ string, _ func(string), _ func()) (windowProcess, error) {
			return windowProcess{alive: func() bool { return false }}, nil
		},
	}
	if _, err := manager.Open(
		"state",
		testGoogleAuthorizationURL,
		func(string) {},
		nil,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Open(
		"state",
		testGoogleAuthorizationURL,
		func(string) {},
		nil,
	); err == nil {
		t.Fatal("Open() replaced a closed authorization window for the same flow")
	}
}

func TestManagerRejectsMissingProtocolBrowser(t *testing.T) {
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "" },
	}

	if _, err := manager.Open("state", testMicrosoftAuthorizationURL, func(string) {}, nil); err == nil {
		t.Fatal("Open() succeeded without a compatible Chromium browser")
	}
}

func TestManagerReportsProtocolWindowLaunchFailure(t *testing.T) {
	manager := NewManager(t.TempDir())
	manager.launcher = launcher{
		findBrowser: func() string { return "/broken-browser" },
		startWindow: func(string, string, string, func(string), func()) (windowProcess, error) {
			return windowProcess{}, errors.New("fallback unavailable")
		},
	}

	if _, err := manager.Open("state", testGoogleAuthorizationURL, func(string) {}, nil); err == nil {
		t.Fatal("Open() succeeded without launching the protocol window")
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
	if _, err := manager.Open("different-flow", testGoogleAuthorizationURL, func(string) {}, nil); err == nil {
		t.Fatal("Open() accepted an authorization window for a different flow")
	}
}

func TestCallbackURLMatchesOnlyConfiguredRedirect(t *testing.T) {
	const redirectURI = "http://localhost:43123/oauth/callback"
	if !callbackURLMatches(redirectURI+"?state=state&code=code", redirectURI) {
		t.Fatal("exact loopback callback did not match")
	}
	for _, candidate := range []string{
		"http://localhost:43124/oauth/callback?state=state&code=code",
		"http://127.0.0.1:43123/oauth/callback?state=state&code=code",
		"http://localhost:43123/oauth/other?state=state&code=code",
		"https://localhost:43123/oauth/callback?state=state&code=code",
	} {
		if callbackURLMatches(candidate, redirectURI) {
			t.Fatalf("callback URL %q unexpectedly matched %q", candidate, redirectURI)
		}
	}
}

func TestCallbackURLPatternsIncludeCanonicalDefaultPort(t *testing.T) {
	patterns, err := callbackURLPatterns("https://mail.example.test:443/oauth/callback")
	if err != nil {
		t.Fatal(err)
	}
	if len(patterns) != 2 {
		t.Fatalf("callback patterns = %+v, want explicit and canonical default-port patterns", patterns)
	}
	want := map[string]bool{
		"https://mail.example.test:443/oauth/callback*": true,
		"https://mail.example.test/oauth/callback*":     true,
	}
	for _, pattern := range patterns {
		delete(want, pattern["urlPattern"])
	}
	if len(want) != 0 {
		t.Fatalf("callback patterns = %+v, missing %v", patterns, want)
	}
}

func TestFirefoxCallbackURLPatternUsesOnlyConfiguredCallback(t *testing.T) {
	pattern, err := firefoxCallbackURLPattern("http://127.0.0.1:43123/oauth/callback")
	if err != nil {
		t.Fatal(err)
	}
	if pattern["type"] != "pattern" ||
		pattern["protocol"] != "http" ||
		pattern["hostname"] != "127.0.0.1" ||
		pattern["port"] != "43123" ||
		pattern["pathname"] != "/oauth/callback" {
		t.Fatalf("Firefox callback pattern = %+v", pattern)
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
