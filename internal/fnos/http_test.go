//go:build fnos

package fnos

import (
	"net/http"
	"net/http/httptest"
	"testing"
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
			handler := gatewayUIHandler(api, nil, "bootstrap-token", newPasswordLimiter())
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
	handler := gatewayUIHandler(api, nil, "bootstrap-token", newPasswordLimiter())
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
