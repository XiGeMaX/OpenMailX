//go:build fnos

package fnos

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/httpapi"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/platformcaps"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
)

func TestGatewayHandlerBlocksPrivilegedRoutes(t *testing.T) {
	t.Parallel()

	for _, path := range []string{
		"/app/openmailx/api",
		"/app/openmailx/api/v1/accounts",
		"/app/openmailx/mcp",
		"/app/openmailx/mcp/tools",
		"/app/openmailx/oauth/callback",
		"/api/v1/accounts",
		"/mcp",
		"/oauth/callback",
		"/app/openmailx-other/",
		"/",
	} {
		path := path
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			called := false
			api := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				called = true
			})
			handler := gatewayUIHandler(api, nil, nil, "bootstrap-token", newPasswordLimiter(), nil)
			request := httptest.NewRequest(http.MethodGet, "https://nas.example"+path, nil)
			request.Host = "nas.example"
			recorder := httptest.NewRecorder()

			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNotFound)
			}
			if called {
				t.Fatal("privileged path was forwarded to the application handler")
			}
		})
	}
}

func TestGatewayHandlerServesUIUnderPrefixWithoutGatewayHeaders(t *testing.T) {
	t.Parallel()

	var gotPath string
	var gotUserID string
	api := http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		gotPath = request.URL.Path
		gotUserID = request.Header.Get("X-Trim-Userid")
		w.WriteHeader(http.StatusNoContent)
	})
	handler := gatewayUIHandler(api, nil, nil, "bootstrap-token", newPasswordLimiter(), nil)
	request := httptest.NewRequest(http.MethodGet, "https://nas.example/app/openmailx/settings", nil)
	request.Host = "nas.example"
	request.Header.Set("X-Trim-Userid", "1000")
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
	if gotPath != "/settings" {
		t.Fatalf("forwarded path = %q, want %q", gotPath, "/settings")
	}
	if gotUserID != "" {
		t.Fatalf("gateway identity header leaked to the UI handler: %q", gotUserID)
	}
}

func TestGatewayRequiresIdentityForBrowserOAuthBeforeForwarding(t *testing.T) {
	t.Parallel()

	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{
		StandaloneTCP: platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigMissing},
	})
	apiServer := httpapi.NewWithCapabilities(
		nil,
		"bootstrap-token",
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		capabilities,
	)
	called := false
	apiHandler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	})
	handler := gatewayUIHandler(apiHandler, apiServer, nil, "bootstrap-token", newPasswordLimiter(), nil)
	request := httptest.NewRequest(
		http.MethodPost,
		"https://nas.example/app/openmailx/ui-api/api/v1/accounts/oauth/gmail/start",
		nil,
	)
	request.Host = "nas.example"
	request.Header.Set("Origin", "https://nas.example")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	if called {
		t.Fatal("unauthenticated OAuth request was forwarded to the application handler")
	}
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&failure); err != nil {
		t.Fatalf("decode gateway failure: %v", err)
	}
	if failure.Error.Code != "UNAUTHORIZED" {
		t.Fatalf("gateway failure = %+v", failure.Error)
	}
}

func TestGatewayMarksForwardedOAuthRequestsAsNonLoopback(t *testing.T) {
	t.Parallel()

	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	apiServer := httpapi.NewWithCapabilities(
		nil,
		"bootstrap-token",
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		capabilities,
	)
	var (
		called        bool
		forwardedHost string
		callbackFlag  string
	)
	apiHandler := http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		called = true
		forwardedHost = request.Host
		callbackFlag = request.Header.Get(httpapi.NoLoopbackOAuthCallbackHeader)
	})
	handler := gatewayUIHandler(apiHandler, apiServer, nil, "bootstrap-token", newPasswordLimiter(), nil)
	request := httptest.NewRequest(
		http.MethodPost,
		"https://nas.example/app/openmailx/ui-api/api/v1/accounts/oauth/microsoft/start",
		nil,
	)
	request.Host = "nas.example"
	request.Header.Set("Origin", "https://nas.example")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	request.Header.Set(httpapi.NoLoopbackOAuthCallbackHeader, "0")
	request.Header.Set("X-OpenMailX-User-Session", "user-session")
	setGatewayIdentity(request, "true")
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK || !called {
		t.Fatalf("forwarded OAuth request = %d, called = %v, body = %s", recorder.Code, called, recorder.Body.String())
	}
	if forwardedHost != "127.0.0.1" || callbackFlag != "1" {
		t.Fatalf("forwarded Host = %q, callback marker = %q", forwardedHost, callbackFlag)
	}
}

func TestStandaloneTCPRoutesOAuthCallbackAndMarksItNonLoopback(t *testing.T) {
	t.Parallel()

	var (
		called       bool
		callbackFlag string
	)
	api := http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		called = true
		callbackFlag = request.Header.Get(httpapi.NoLoopbackOAuthCallbackHeader)
	})
	handler := standaloneTCPHandler(api, http.NotFoundHandler())
	request := httptest.NewRequest(
		http.MethodGet,
		"https://mail.example.test/oauth/callback?state=state&code=code",
		nil,
	)
	request.Header.Set(httpapi.NoLoopbackOAuthCallbackHeader, "0")
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK || !called {
		t.Fatalf("standalone OAuth callback = %d, called = %v", recorder.Code, called)
	}
	if callbackFlag != "1" {
		t.Fatalf("standalone callback marker = %q, want 1", callbackFlag)
	}
}

func TestGatewayEntryRequiresIdentityAndOffersExplicitChoices(t *testing.T) {
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	apiServer := httpapi.NewWithCapabilities(
		nil,
		"bootstrap-token",
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		capabilities,
	)
	handler := gatewayUIHandler(http.NotFoundHandler(), apiServer, nil, "bootstrap-token", newPasswordLimiter(), nil)

	unauthenticated := httptest.NewRequest(
		http.MethodGet,
		"https://nas.example/app/openmailx/ui-api/fnos/entry",
		nil,
	)
	unauthenticated.Host = "nas.example"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, unauthenticated)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("entry without identity status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}

	request := httptest.NewRequest(
		http.MethodGet,
		"https://nas.example/app/openmailx/ui-api/fnos/entry",
		nil,
	)
	setGatewayIdentity(request, "true")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("gateway entry status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	var entry struct {
		LoginRequired bool `json:"loginRequired"`
		Identity      struct {
			Username      string `json:"username"`
			Administrator bool   `json:"administrator"`
		} `json:"identity"`
		Capabilities []platformcaps.Capability `json:"capabilities"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&entry); err != nil {
		t.Fatal(err)
	}
	if !entry.LoginRequired || entry.Identity.Username != "owner" || !entry.Identity.Administrator {
		t.Fatalf("gateway entry = %+v", entry)
	}
	foundExplicitLogin := false
	foundPINReset := false
	for _, capability := range entry.Capabilities {
		foundExplicitLogin = foundExplicitLogin ||
			(capability.ID == platformcaps.AuthGatewayExplicitLogin && capability.Available)
		foundPINReset = foundPINReset ||
			(capability.ID == platformcaps.AuthGatewayPINReset && capability.Available)
	}
	if !foundExplicitLogin || !foundPINReset {
		t.Fatalf("gateway login capabilities = %+v", entry.Capabilities)
	}
}

func TestGatewayUIAPIDoesNotCreateImplicitUserSession(t *testing.T) {
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	apiServer := httpapi.NewWithCapabilities(
		nil,
		"bootstrap-token",
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		capabilities,
	)
	called := false
	apiHandler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	})
	handler := gatewayUIHandler(apiHandler, apiServer, nil, "bootstrap-token", newPasswordLimiter(), nil)
	request := httptest.NewRequest(
		http.MethodGet,
		"https://nas.example/app/openmailx/ui-api/api/v1/bootstrap",
		nil,
	)
	setGatewayIdentity(request, "true")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusUnauthorized, recorder.Body.String())
	}
	if called {
		t.Fatal("gateway forwarded workspace data without an explicit local user session")
	}
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&failure); err != nil {
		t.Fatal(err)
	}
	if failure.Error.Code != "GATEWAY_LOGIN_REQUIRED" {
		t.Fatalf("error code = %q, want GATEWAY_LOGIN_REQUIRED", failure.Error.Code)
	}
}

func TestGatewayExplicitLoginAndPINResetEndpoints(t *testing.T) {
	app := newGatewayTestService(t)
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	apiServer := httpapi.NewWithCapabilities(
		app,
		"bootstrap-token",
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		capabilities,
	)
	handler := gatewayUIHandler(http.NotFoundHandler(), apiServer, app, "bootstrap-token", newPasswordLimiter(), nil)

	loginRequest := httptest.NewRequest(
		http.MethodPost,
		"https://nas.example/app/openmailx/ui-api/fnos/login",
		nil,
	)
	loginRequest.Host = "nas.example"
	loginRequest.Header.Set("Origin", "https://nas.example")
	loginRequest.Header.Set("Sec-Fetch-Site", "same-origin")
	setGatewayIdentity(loginRequest, "true")
	loginRecorder := httptest.NewRecorder()
	handler.ServeHTTP(loginRecorder, loginRequest)
	if loginRecorder.Code != http.StatusOK {
		t.Fatalf("explicit login status = %d, want %d; body=%s", loginRecorder.Code, http.StatusOK, loginRecorder.Body.String())
	}
	var session model.AuthSession
	if err := json.NewDecoder(loginRecorder.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	if session.SessionToken == "" {
		t.Fatal("explicit gateway login returned no local user session")
	}

	principal, err := app.AuthenticateUserSession(t.Context(), session.SessionToken)
	if err != nil {
		t.Fatalf("authenticate explicit login: %v", err)
	}
	if _, err := app.ConfigurePIN(t.Context(), principal, service.ConfigurePINInput{
		PIN:            "4826",
		TimeoutSeconds: 300,
	}); err != nil {
		t.Fatalf("configure PIN: %v", err)
	}
	if _, err := app.LockPIN(t.Context(), principal); err != nil {
		t.Fatalf("lock PIN: %v", err)
	}

	resetRequest := httptest.NewRequest(
		http.MethodPost,
		"https://nas.example/app/openmailx/ui-api/fnos/pin/reset",
		strings.NewReader(`{"pin":"135790"}`),
	)
	resetRequest.Host = "nas.example"
	resetRequest.Header.Set("Origin", "https://nas.example")
	resetRequest.Header.Set("Sec-Fetch-Site", "same-origin")
	resetRequest.Header.Set("X-OpenMailX-User-Session", session.SessionToken)
	setGatewayIdentity(resetRequest, "true")
	resetRecorder := httptest.NewRecorder()
	handler.ServeHTTP(resetRecorder, resetRequest)
	if resetRecorder.Code != http.StatusOK {
		t.Fatalf("gateway PIN reset status = %d, want %d; body=%s", resetRecorder.Code, http.StatusOK, resetRecorder.Body.String())
	}
	var pinStatus model.PINStatus
	if err := json.NewDecoder(resetRecorder.Body).Decode(&pinStatus); err != nil {
		t.Fatal(err)
	}
	if pinStatus.Locked {
		t.Fatalf("PIN status after gateway reset = %+v", pinStatus)
	}
}

func TestGatewayExplicitLoginCreatesIndependentDesktopAndMobileSessions(t *testing.T) {
	app := newGatewayTestService(t)
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	apiServer := httpapi.NewWithCapabilities(
		app,
		"bootstrap-token",
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		capabilities,
	)
	handler := gatewayUIHandler(http.NotFoundHandler(), apiServer, app, "bootstrap-token", newPasswordLimiter(), nil)

	requests := []struct {
		name   string
		origin string
	}{
		{name: "desktop web", origin: "https://nas.example"},
		{name: "mobile WebView without Origin"},
		{name: "mobile WebView with opaque Origin", origin: "null"},
	}
	sessionTokens := make(map[string]string, len(requests))
	for _, test := range requests {
		request := httptest.NewRequest(
			http.MethodPost,
			"https://nas.example/app/openmailx/ui-api/fnos/login",
			nil,
		)
		request.Host = "nas.example"
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		request.Header.Set("X-OpenMailX-Session", "bootstrap-token")
		if test.origin != "" {
			request.Header.Set("Origin", test.origin)
		}
		setGatewayIdentity(request, "true")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s login status = %d, want %d; body=%s", test.name, recorder.Code, http.StatusOK, recorder.Body.String())
		}
		var session model.AuthSession
		if err := json.NewDecoder(recorder.Body).Decode(&session); err != nil {
			t.Fatalf("decode %s login: %v", test.name, err)
		}
		if other, exists := sessionTokens[session.SessionToken]; exists {
			t.Fatalf("%s login reused the session token from %s", test.name, other)
		}
		sessionTokens[session.SessionToken] = test.name
		if _, err := app.AuthenticateUserSession(t.Context(), session.SessionToken); err != nil {
			t.Fatalf("authenticate %s login: %v", test.name, err)
		}
	}
}

func TestGatewayRejectsMobileLoginWithoutBootstrapToken(t *testing.T) {
	app := newGatewayTestService(t)
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	apiServer := httpapi.NewWithCapabilities(
		app,
		"bootstrap-token",
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		capabilities,
	)
	handler := gatewayUIHandler(http.NotFoundHandler(), apiServer, app, "bootstrap-token", newPasswordLimiter(), nil)

	request := httptest.NewRequest(
		http.MethodPost,
		"https://nas.example/app/openmailx/ui-api/fnos/login",
		nil,
	)
	request.Host = "nas.example"
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	request.Header.Set("Origin", "null")
	setGatewayIdentity(request, "true")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("mobile login without bootstrap token status = %d, want %d; body=%s", recorder.Code, http.StatusForbidden, recorder.Body.String())
	}
}

func TestGatewayPasswordChangeKeepsOnlyTheRequestedBrowserSession(t *testing.T) {
	app := newGatewayTestService(t)
	first, err := app.GatewayLogin(t.Context(), "1000", "owner", true)
	if err != nil {
		t.Fatalf("first gateway login: %v", err)
	}
	second, err := app.GatewayLogin(t.Context(), "1000", "owner", true)
	if err != nil {
		t.Fatalf("second gateway login: %v", err)
	}
	if first.SessionToken == second.SessionToken {
		t.Fatal("two browser logins received the same session token")
	}
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	apiServer := httpapi.NewWithCapabilities(
		app,
		"bootstrap-token",
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		capabilities,
	)
	handler := gatewayUIHandler(http.NotFoundHandler(), apiServer, app, "bootstrap-token", newPasswordLimiter(), nil)

	request := httptest.NewRequest(
		http.MethodPost,
		"https://nas.example/app/openmailx/ui-api/fnos/password",
		strings.NewReader(`{"password":"new-password-42","confirmPassword":"new-password-42"}`),
	)
	request.Host = "nas.example"
	request.Header.Set("Origin", "https://nas.example")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	request.Header.Set("X-OpenMailX-User-Session", first.SessionToken)
	setGatewayIdentity(request, "true")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("gateway password change status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if _, err := app.AuthenticateUserSession(t.Context(), first.SessionToken); err != nil {
		t.Fatalf("current browser session was revoked: %v", err)
	}
	if _, err := app.AuthenticateUserSession(t.Context(), second.SessionToken); err == nil {
		t.Fatal("another browser session remained valid after password change")
	}
	if _, err := app.Login(t.Context(), service.LoginInput{
		Username: first.User.Username, Password: "new-password-42",
	}); err != nil {
		t.Fatalf("login with changed gateway password: %v", err)
	}
}

func TestGatewayAllowsAlternateLocalLoginAndForwardsItsSession(t *testing.T) {
	app := newGatewayTestService(t)
	registered, err := app.Register(t.Context(), service.RegisterInput{
		Name:     "Local Owner",
		Username: "local.owner",
		Password: "local-password-123",
	})
	if err != nil {
		t.Fatalf("register local account: %v", err)
	}
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{})
	apiServer := httpapi.NewWithCapabilities(
		app,
		"bootstrap-token",
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		capabilities,
	)
	handler := gatewayUIHandler(apiServer.Handler(), apiServer, app, "bootstrap-token", newPasswordLimiter(), nil)

	loginRequest := httptest.NewRequest(
		http.MethodPost,
		"https://nas.example/app/openmailx/ui-api/api/v1/auth/login",
		strings.NewReader(`{"username":"local.owner","password":"local-password-123"}`),
	)
	loginRequest.Host = "nas.example"
	loginRequest.Header.Set("Content-Type", "application/json")
	loginRequest.Header.Set("Origin", "https://nas.example")
	loginRequest.Header.Set("Sec-Fetch-Site", "same-origin")
	setGatewayIdentity(loginRequest, "false")
	loginRecorder := httptest.NewRecorder()
	handler.ServeHTTP(loginRecorder, loginRequest)
	if loginRecorder.Code != http.StatusOK {
		t.Fatalf("alternate local login status = %d, want %d; body=%s", loginRecorder.Code, http.StatusOK, loginRecorder.Body.String())
	}
	var session model.AuthSession
	if err := json.NewDecoder(loginRecorder.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	if session.User.ID != registered.User.ID || session.SessionToken == "" {
		t.Fatalf("alternate local login session = %+v, want user %s", session, registered.User.ID)
	}

	statusRequest := httptest.NewRequest(
		http.MethodGet,
		"https://nas.example/app/openmailx/ui-api/api/v1/auth/status",
		nil,
	)
	statusRequest.Host = "nas.example"
	statusRequest.Header.Set("X-OpenMailX-User-Session", session.SessionToken)
	setGatewayIdentity(statusRequest, "false")
	statusRecorder := httptest.NewRecorder()
	handler.ServeHTTP(statusRecorder, statusRequest)
	if statusRecorder.Code != http.StatusOK {
		t.Fatalf("forwarded local session status = %d, want %d; body=%s", statusRecorder.Code, http.StatusOK, statusRecorder.Body.String())
	}
	var authStatus model.AuthStatus
	if err := json.NewDecoder(statusRecorder.Body).Decode(&authStatus); err != nil {
		t.Fatal(err)
	}
	if !authStatus.Authenticated || authStatus.User == nil || authStatus.User.ID != registered.User.ID {
		t.Fatalf("forwarded local session auth status = %+v", authStatus)
	}
}

func newGatewayTestService(t *testing.T) *service.Service {
	t.Helper()
	key := bytes.Repeat([]byte{0x37}, 32)
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), key)
	if err != nil {
		t.Fatalf("open encrypted test service: %v", err)
	}
	app := service.New(database)
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})
	return app
}

func TestGatewayStandaloneTCPConfigRequiresAdministrator(t *testing.T) {
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{
		StandaloneTCP: platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigMissing},
	})
	controller := newStandaloneTCPController(
		t.TempDir()+"/network.json",
		http.NotFoundHandler(),
		http.NotFoundHandler(),
		capabilities,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	controller.Start()
	t.Cleanup(func() {
		shutdownContext, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = controller.Shutdown(shutdownContext)
	})
	handler := gatewayUIHandler(
		http.NotFoundHandler(),
		nil,
		nil,
		"bootstrap-token",
		newPasswordLimiter(),
		controller,
	)

	nonAdmin := httptest.NewRequest(
		http.MethodGet,
		"https://nas.example/app/openmailx/ui-api/fnos/standalone-tcp",
		nil,
	)
	setGatewayIdentity(nonAdmin, "false")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, nonAdmin)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("non-administrator status = %d, want %d", recorder.Code, http.StatusForbidden)
	}

	port := unusedTCPPort(t)
	nonAdminConfigure := httptest.NewRequest(
		http.MethodPut,
		"https://nas.example/app/openmailx/ui-api/fnos/standalone-tcp",
		strings.NewReader(`{"bindAddress":"127.0.0.1","servicePort":`+strconv.Itoa(port)+`}`),
	)
	nonAdminConfigure.Host = "nas.example"
	nonAdminConfigure.Header.Set("Origin", "https://nas.example")
	nonAdminConfigure.Header.Set("Sec-Fetch-Site", "same-origin")
	setGatewayIdentity(nonAdminConfigure, "false")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, nonAdminConfigure)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("non-administrator configure status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
	if status := controller.Status(); status.Enabled || status.Available {
		t.Fatalf("non-administrator changed status: %+v", status)
	}

	configure := httptest.NewRequest(
		http.MethodPut,
		"https://nas.example/app/openmailx/ui-api/fnos/standalone-tcp",
		strings.NewReader(`{"bindAddress":"127.0.0.1","servicePort":`+strconv.Itoa(port)+`}`),
	)
	configure.Host = "nas.example"
	configure.Header.Set("Origin", "https://nas.example")
	configure.Header.Set("Sec-Fetch-Site", "same-origin")
	setGatewayIdentity(configure, "true")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, configure)
	if recorder.Code != http.StatusOK {
		t.Fatalf("administrator configure status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	var configured standaloneTCPStatus
	if err := json.NewDecoder(recorder.Body).Decode(&configured); err != nil {
		t.Fatal(err)
	}
	if !configured.Enabled || !configured.Available || configured.ServicePort != port {
		t.Fatalf("configured status = %+v", configured)
	}
	capability, _ := capabilities.Get(platformcaps.APIStandaloneTCP)
	if !capability.Enabled || !capability.Available || capability.Reason != "" {
		t.Fatalf("capability after configure = %+v", capability)
	}
}

func setGatewayIdentity(request *http.Request, administrator string) {
	request.Header.Set("X-Trim-Userid", "1000")
	request.Header.Set("X-Trim-Username", "owner")
	request.Header.Set("X-Trim-Isadmin", administrator)
}
