package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/openmailx/openmailx/internal/desktop/oauthwindow"
)

func TestServeAddressFallsBackWhenPortIsOccupiedUnlessStrict(t *testing.T) {
	err := &net.OpError{
		Op:  "listen",
		Net: "tcp",
		Err: os.NewSyscallError("bind", syscall.EADDRINUSE),
	}
	if !shouldFallbackServeAddress(false, err) {
		t.Fatal("occupied serve address did not trigger fallback")
	}
	if shouldFallbackServeAddress(true, err) {
		t.Fatal("strict port mode unexpectedly fell back")
	}
	if !shouldFallbackServeAddress(false, errors.Join(errors.New("startup"), err)) {
		t.Fatal("wrapped address-in-use error did not trigger fallback")
	}
	if shouldFallbackServeAddress(false, errors.New("profile locked")) {
		t.Fatal("unrelated startup error triggered a port fallback")
	}
}

func TestAppBootstrapRetriesAfterStartupFailure(t *testing.T) {
	var attempts int
	app := &App{
		starter: func(context.Context) (*runtime, error) {
			attempts++
			if attempts < 3 {
				return nil, errProfileLocked
			}
			return &runtime{
				apiAddress:   "127.0.0.1:43210",
				sessionToken: "session-token",
			}, nil
		},
	}

	app.startup(context.Background())
	locked := app.Bootstrap()
	if locked.ErrorCode != "PROFILE_LOCKED" {
		t.Fatalf("Bootstrap().ErrorCode = %q, want PROFILE_LOCKED", locked.ErrorCode)
	}
	if locked.APIBase != "" || locked.SessionToken != "" {
		t.Fatalf("Bootstrap() exposed partial runtime after startup failure: %+v", locked)
	}

	ready := app.Bootstrap()
	if ready.ErrorCode != "" {
		t.Fatalf("Bootstrap().ErrorCode = %q, want empty", ready.ErrorCode)
	}
	if ready.APIBase != "http://127.0.0.1:43210" || ready.SessionToken != "session-token" {
		t.Fatalf("Bootstrap() = %+v, want completed runtime", ready)
	}
	if attempts != 3 {
		t.Fatalf("starter attempts = %d, want 3", attempts)
	}
	app.shutdown(context.Background())
}

func TestAppBootstrapStartsRuntimeOnceConcurrently(t *testing.T) {
	var starts atomic.Int32
	app := &App{
		ctx: context.Background(),
		starter: func(context.Context) (*runtime, error) {
			starts.Add(1)
			return &runtime{
				apiAddress:   "127.0.0.1:43211",
				sessionToken: "shared-token",
			}, nil
		},
	}

	const callers = 24
	responses := make(chan BootstrapResponse, callers)
	var wait sync.WaitGroup
	wait.Add(callers)
	for range callers {
		go func() {
			defer wait.Done()
			responses <- app.Bootstrap()
		}()
	}
	wait.Wait()
	close(responses)

	if got := starts.Load(); got != 1 {
		t.Fatalf("starter calls = %d, want 1", got)
	}
	for response := range responses {
		if response.ErrorCode != "" || response.SessionToken != "shared-token" {
			t.Fatalf("Bootstrap() = %+v, want shared ready runtime", response)
		}
	}
	app.shutdown(context.Background())
}

func TestAppOpenMailOAuthWindowUsesDesktopAdapter(t *testing.T) {
	var openedURL string
	app := &App{
		ctx:     context.Background(),
		runtime: &runtime{apiAddress: "127.0.0.1:43212"},
		openMailOAuthWindow: func(flowID, rawURL string) (oauthwindow.Mode, error) {
			openedURL = rawURL
			return oauthwindow.ModeDedicatedWindow, nil
		},
	}
	const flowID = "flow-state"
	authorizationURL := "https://accounts.google.com/o/oauth2/v2/auth?response_type=code&client_id=client&redirect_uri=http%3A%2F%2Flocalhost%3A43123%2Foauth%2Fcallback&state=" + flowID + "&code_challenge=challenge&code_challenge_method=S256"

	mode, err := app.OpenMailOAuthWindow(flowID, authorizationURL)
	if err != nil || mode != string(oauthwindow.ModeDedicatedWindow) || openedURL != authorizationURL {
		t.Fatalf("OpenMailOAuthWindow() = %q, %q, %v", mode, openedURL, err)
	}
}

func TestExternalBrowserURLOnlyAllowsAuthorizationPages(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "https://accounts.google.com/o/oauth2/v2/auth?response_type=code", want: true},
		{raw: "https://login.microsoftonline.com/common/oauth2/v2.0/authorize", want: true},
		{raw: "https://myaccount.google.com/apppasswords", want: true},
		{raw: "https://mail.google.com/mail/u/0/#settings/fwdandpop", want: true},
		{raw: "https://microsoft.com/devicelogin", want: true},
		{raw: "https://login.microsoft.com/device", want: true},
		{raw: "https://myaccount.google.com/apppasswords?redirect=unexpected", want: false},
		{raw: "https://mail.google.com/mail/u/0/#settings/general", want: false},
		{raw: "https://microsoft.com/", want: false},
		{raw: "https://microsoft.com/devicelogin?code=unexpected", want: false},
		{raw: "https://attacker.example/devicelogin", want: false},
		{raw: "https://user@microsoft.com/devicelogin", want: false},
	}
	for _, test := range tests {
		parsed, err := url.Parse(test.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := validExternalBrowserURL(parsed); got != test.want {
			t.Fatalf("validExternalBrowserURL(%q) = %v, want %v", test.raw, got, test.want)
		}
	}
}

func TestSafeDownloadFilename(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "plain", raw: "report.pdf", want: "report.pdf"},
		{name: "unix traversal", raw: "../../invoice.pdf", want: "invoice.pdf"},
		{name: "windows traversal", raw: `C:\Users\mail\contract.txt`, want: "contract.txt"},
		{name: "cross-platform invalid characters", raw: "bad<name>?.txt", want: "bad_name__.txt"},
		{name: "trailing dots and spaces", raw: "  report.  ", want: "report"},
		{name: "empty", raw: "...", want: "download"},
		{name: "windows reserved device", raw: "CON.txt", want: "download"},
		{name: "windows reserved device with multiple extensions", raw: "CON.tar.gz", want: "download"},
		{name: "windows numbered device", raw: "com1.log", want: "download"},
		{name: "similarly named file", raw: "CONSOLE.txt", want: "CONSOLE.txt"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := safeDownloadFilename(test.raw, "download"); got != test.want {
				t.Fatalf("safeDownloadFilename(%q) = %q, want %q", test.raw, got, test.want)
			}
		})
	}
}

func TestDesktopInstanceIDIsStablePerProfile(t *testing.T) {
	root := t.TempDir()
	first := desktopInstanceID(filepath.Join(root, "profile"))
	second := desktopInstanceID(filepath.Join(root, ".", "profile"))
	other := desktopInstanceID(filepath.Join(root, "other-profile"))

	if first != second {
		t.Fatalf("desktop instance ID differs after path normalization: %q != %q", first, second)
	}
	if first == other {
		t.Fatalf("distinct profiles shared desktop instance ID %q", first)
	}
}

func TestAcquireProfileLockExcludesSameProfile(t *testing.T) {
	dataDir := t.TempDir()
	first, err := acquireProfileLock(dataDir)
	if err != nil {
		t.Fatalf("acquire first profile lock: %v", err)
	}
	t.Cleanup(func() { _ = first.Unlock() })

	if second, err := acquireProfileLock(dataDir); !errors.Is(err, errProfileLocked) {
		if second != nil {
			_ = second.Unlock()
		}
		t.Fatalf("second profile lock error = %v, want errProfileLocked", err)
	}
	other, err := acquireProfileLock(filepath.Join(t.TempDir(), "other"))
	if err != nil {
		t.Fatalf("acquire other profile lock: %v", err)
	}
	if err := other.Unlock(); err != nil {
		t.Fatalf("release other profile lock: %v", err)
	}
	if err := first.Unlock(); err != nil {
		t.Fatalf("release first profile lock: %v", err)
	}
	retry, err := acquireProfileLock(dataDir)
	if err != nil {
		t.Fatalf("reacquire profile lock after release: %v", err)
	}
	if err := retry.Unlock(); err != nil {
		t.Fatalf("release reacquired profile lock: %v", err)
	}
}
