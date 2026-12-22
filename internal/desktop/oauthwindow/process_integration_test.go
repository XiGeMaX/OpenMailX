package oauthwindow

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestAppWindowProcessCanBeTerminated(t *testing.T) {
	browserPath := os.Getenv("OPENMAILX_TEST_CHROMIUM_BROWSER")
	if browserPath == "" {
		t.Skip("set OPENMAILX_TEST_CHROMIUM_BROWSER to run the browser window integration test")
	}
	process, err := startAppWindow(
		browserPath,
		t.TempDir(),
		"data:text/html,<title>OpenMailX authorization window test</title>",
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { terminateProcess(process) })
	if !processAlive(process) {
		t.Fatal("browser window process exited before the test started")
	}
	if err := terminateProcessAndWait(process); err != nil {
		t.Fatal(err)
	}
}

func TestProtocolWindowInterceptsCallbackBeforeNetwork(t *testing.T) {
	browserPath := os.Getenv("OPENMAILX_TEST_CHROMIUM_BROWSER")
	if browserPath == "" {
		t.Skip("set OPENMAILX_TEST_CHROMIUM_BROWSER to run the protocol window integration test")
	}
	var callbackRequests atomic.Int32
	callbackServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		callbackRequests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer callbackServer.Close()

	redirectURI := callbackServer.URL + "/oauth/callback"
	authorizationServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := redirectURI + "?state=state&code=authorization-code"
		http.Redirect(w, r, target, http.StatusFound)
	}))
	defer authorizationServer.Close()
	authorizationURL := authorizationServer.URL + "/authorize?state=state&redirect_uri=" +
		url.QueryEscape(redirectURI)

	captured := make(chan string, 1)
	process, err := startOAuthWindow(
		browserPath,
		t.TempDir(),
		authorizationURL,
		func(callbackURL string) { captured <- callbackURL },
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = process.terminate() })

	select {
	case callbackURL := <-captured:
		if callbackURL != redirectURI+"?state=state&code=authorization-code" {
			t.Fatalf("captured callback URL = %q", callbackURL)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the intercepted authorization callback")
	}
	if got := callbackRequests.Load(); got != 0 {
		t.Fatalf("local callback endpoint received %d requests, want 0", got)
	}
}

func TestFirefoxProtocolWindowInterceptsCallbackBeforeNetwork(t *testing.T) {
	browserPath := os.Getenv("OPENMAILX_TEST_FIREFOX_BROWSER")
	if browserPath == "" {
		t.Skip("set OPENMAILX_TEST_FIREFOX_BROWSER to run the Firefox BiDi integration test")
	}
	var callbackRequests atomic.Int32
	callbackServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		callbackRequests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer callbackServer.Close()

	redirectURI := callbackServer.URL + "/oauth/callback"
	authorizationServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := redirectURI + "?state=state&code=authorization-code"
		http.Redirect(w, r, target, http.StatusFound)
	}))
	defer authorizationServer.Close()
	authorizationURL := authorizationServer.URL + "/authorize?state=state&redirect_uri=" +
		url.QueryEscape(redirectURI)

	captured := make(chan string, 1)
	process, err := startFirefoxOAuthWindow(
		browserPath,
		t.TempDir(),
		authorizationURL,
		func(callbackURL string) { captured <- callbackURL },
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = process.terminate() })

	select {
	case callbackURL := <-captured:
		if callbackURL != redirectURI+"?state=state&code=authorization-code" {
			t.Fatalf("captured callback URL = %q", callbackURL)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the Firefox intercepted authorization callback")
	}
	if got := callbackRequests.Load(); got != 0 {
		t.Fatalf("local callback endpoint received %d requests, want 0", got)
	}
}

func terminateProcessAndWait(process windowProcess) error {
	if err := process.terminate(); err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for processAlive(process) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if processAlive(process) {
		return os.ErrDeadlineExceeded
	}
	return nil
}
