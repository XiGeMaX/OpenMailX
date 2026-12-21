//go:build fnos

package fnos

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openmailx/openmailx/internal/httpapi"
	"github.com/openmailx/openmailx/internal/platformcaps"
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
			handler := gatewayUIHandler(api, nil, nil, "bootstrap-token", newPasswordLimiter())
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
	handler := gatewayUIHandler(api, nil, nil, "bootstrap-token", newPasswordLimiter())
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

func TestGatewayRejectsUnsupportedOAuthBeforeIdentityMapping(t *testing.T) {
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
	handler := gatewayUIHandler(apiHandler, apiServer, nil, "bootstrap-token", newPasswordLimiter())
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

	if recorder.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNotImplemented)
	}
	if called {
		t.Fatal("unsupported OAuth request was forwarded to the application handler")
	}
	var failure struct {
		Error struct {
			Code    string            `json:"code"`
			Details map[string]string `json:"details"`
		} `json:"error"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&failure); err != nil {
		t.Fatalf("decode capability failure: %v", err)
	}
	if failure.Error.Code != "CAPABILITY_UNAVAILABLE" ||
		failure.Error.Details["reason"] != string(platformcaps.ReasonTransportUnsupported) {
		t.Fatalf("capability failure = %+v", failure.Error)
	}
}
