//go:build fnos

package fnos

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/buildinfo"
	"github.com/openmailx/openmailx/internal/httpapi"
	"github.com/openmailx/openmailx/internal/platformcaps"
	"github.com/openmailx/openmailx/internal/service"
)

const gatewayPrefix = "/app/openmailx"

type gatewayIdentity struct {
	externalUserID string
	username       string
	administrator  bool
}

func readGatewayIdentity(request *http.Request) (gatewayIdentity, error) {
	userID := strings.TrimSpace(request.Header.Get("X-Trim-Userid"))
	username := strings.TrimSpace(request.Header.Get("X-Trim-Username"))
	administrator := strings.TrimSpace(request.Header.Get("X-Trim-Isadmin"))
	if userID == "" || username == "" || (administrator != "true" && administrator != "false") {
		return gatewayIdentity{}, apperrors.ErrUnauthorized
	}
	return gatewayIdentity{
		externalUserID: userID,
		username:       username,
		administrator:  administrator == "true",
	}, nil
}

func gatewayUIHandler(
	apiHandler http.Handler,
	apiServer *httpapi.Server,
	app *service.Service,
	bootstrapToken string,
	limiter *passwordLimiter,
	standaloneTCP *standaloneTCPController,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != gatewayPrefix && !strings.HasPrefix(request.URL.Path, gatewayPrefix+"/") {
			http.NotFound(w, request)
			return
		}
		if !validSameOrigin(request) {
			writeGatewayJSONError(w, http.StatusForbidden, "CROSS_SITE_REQUEST", "Cross-site requests are not allowed.")
			return
		}

		switch {
		case request.URL.Path == gatewayPrefix+"/healthz" && (request.Method == http.MethodGet || request.Method == http.MethodHead):
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = fmt.Fprintf(w, `{"status":"ok","service":"openmailx","version":%q}`, buildinfo.Version)
			return
		case request.URL.Path == gatewayPrefix+"/session-config.js" && request.Method == http.MethodGet:
			if _, err := readGatewayIdentity(request); err != nil {
				writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in through fnOS before opening OpenMailX.")
				return
			}
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = fmt.Fprintf(w, `window.__OPENMAILX_CONFIG__=%q;window.__OPENMAILX_VERSION__=%q;`, bootstrapToken, buildinfo.Version)
			return
		case request.URL.Path == gatewayPrefix+"/ui-api/fnos/password" && request.Method == http.MethodPost:
			serveGatewayPasswordChange(w, request, apiServer, app, limiter)
			return
		case request.URL.Path == gatewayPrefix+"/ui-api/fnos/standalone-tcp":
			if request.Method != http.MethodGet && request.Method != http.MethodPut {
				writeGatewayJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Use GET or PUT for standalone TCP settings.")
				return
			}
			serveGatewayStandaloneTCPConfig(w, request, standaloneTCP)
			return
		case strings.HasPrefix(request.URL.Path, gatewayPrefix+"/ui-api/"):
			serveGatewayUIAPI(w, request, apiHandler, apiServer, app, bootstrapToken)
			return
		}

		relative := strings.TrimPrefix(request.URL.Path, gatewayPrefix)
		if relative == "/api" || strings.HasPrefix(relative, "/api/") ||
			relative == "/mcp" || strings.HasPrefix(relative, "/mcp/") ||
			relative == "/oauth" || strings.HasPrefix(relative, "/oauth/") {
			http.NotFound(w, request)
			return
		}
		serveGatewayStatic(w, request, apiHandler, relative)
	})
}

func serveGatewayStandaloneTCPConfig(
	w http.ResponseWriter,
	request *http.Request,
	controller *standaloneTCPController,
) {
	identity, err := readGatewayIdentity(request)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in through fnOS before changing network settings.")
		return
	}
	if !identity.administrator {
		writeGatewayJSONError(w, http.StatusForbidden, "FNOS_ADMIN_REQUIRED", "Only fnOS administrators can change standalone TCP settings.")
		return
	}
	if controller == nil {
		writeGatewayJSONError(w, http.StatusNotFound, "NOT_FOUND", "Standalone TCP settings are unavailable.")
		return
	}
	if request.Method == http.MethodGet {
		writeGatewayJSON(w, http.StatusOK, controller.Status())
		return
	}

	var input struct {
		BindAddress *string `json:"bindAddress"`
		ServicePort *int    `json:"servicePort"`
	}
	request.Body = http.MaxBytesReader(w, request.Body, 16<<10)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeGatewayJSONError(w, http.StatusUnprocessableEntity, "INVALID_REQUEST", "Provide both bindAddress and servicePort.")
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeGatewayJSONError(w, http.StatusUnprocessableEntity, "INVALID_REQUEST", "The network configuration request is invalid.")
		return
	}
	if input.BindAddress == nil || input.ServicePort == nil {
		writeGatewayJSONError(w, http.StatusUnprocessableEntity, "INVALID_REQUEST", "Provide both bindAddress and servicePort.")
		return
	}
	status, err := controller.Configure(*input.BindAddress, *input.ServicePort)
	switch {
	case err == nil:
		writeGatewayJSON(w, http.StatusOK, status)
	case errors.Is(err, errInvalidStandaloneTCPConfig):
		writeGatewayJSONError(w, http.StatusUnprocessableEntity, "INVALID_NETWORK_CONFIG", "Use an IP address and a port from 1 to 65535, or leave both empty to disable the endpoint.")
	case errors.Is(err, errStandaloneTCPBind):
		writeGatewayJSONError(w, http.StatusConflict, "NETWORK_BIND_FAILED", "The requested TCP address is unavailable. The previous listener was kept unchanged.")
	case errors.Is(err, errStandaloneTCPPersist):
		writeGatewayJSONError(w, http.StatusInternalServerError, "NETWORK_CONFIG_SAVE_FAILED", "The network configuration could not be saved. The previous listener was kept unchanged.")
	default:
		writeGatewayJSONError(w, http.StatusServiceUnavailable, "NETWORK_CONFIG_UNAVAILABLE", "Standalone TCP settings are temporarily unavailable.")
	}
}

func serveGatewayStatic(w http.ResponseWriter, request *http.Request, api http.Handler, relative string) {
	cloned := cloneWithoutGatewayHeaders(request)
	cloned.Host = "127.0.0.1"
	cloned.Header.Del("Origin")
	if relative == "" {
		relative = "/"
	}
	cloned.URL.Path = relative
	cloned.URL.RawPath = ""
	writer := &gatewayStaticWriter{ResponseWriter: w}
	api.ServeHTTP(writer, cloned)
}

func serveGatewayUIAPI(
	w http.ResponseWriter,
	request *http.Request,
	apiHandler http.Handler,
	apiServer *httpapi.Server,
	app *service.Service,
	bootstrapToken string,
) {
	relative := strings.TrimPrefix(request.URL.Path, gatewayPrefix+"/ui-api")
	if apiServer != nil {
		probe := request.Clone(request.Context())
		probe.URL.Path = relative
		probe.URL.RawPath = ""
		if !apiServer.CheckRequestCapabilities(w, probe) {
			return
		}
		if !apiServer.EnforceCapability(w, probe, platformcaps.AuthGatewayIdentity) {
			return
		}
	}
	identity, err := readGatewayIdentity(request)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in through fnOS before using OpenMailX.")
		return
	}
	_, sessionToken, err := app.GatewaySession(request.Context(), identity.externalUserID, identity.username, identity.administrator)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "The fnOS identity could not be mapped to an OpenMailX account.")
		return
	}
	if relative == "/api/v1/auth/register" || relative == "/api/v1/auth/login" {
		writeGatewayJSONError(w, http.StatusForbidden, "GATEWAY_AUTH_REQUIRED", "fnOS manages sign-in for this installation.")
		return
	}
	if relative == "/api/v1/auth/logout" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	cloned := cloneWithoutGatewayHeaders(request)
	cloned.Host = "127.0.0.1"
	cloned.Header.Del("Origin")
	cloned.Header.Set("X-OpenMailX-Session", bootstrapToken)
	cloned.Header.Set("X-OpenMailX-User-Session", sessionToken)
	cloned.URL.Path = relative
	cloned.URL.RawPath = ""
	apiHandler.ServeHTTP(w, cloned)
}

func serveGatewayPasswordChange(
	w http.ResponseWriter,
	request *http.Request,
	apiServer *httpapi.Server,
	app *service.Service,
	limiter *passwordLimiter,
) {
	if apiServer != nil && !apiServer.EnforceCapability(w, request, platformcaps.AuthGatewayPasswordChange) {
		return
	}
	identity, err := readGatewayIdentity(request)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in through fnOS before changing the password.")
		return
	}
	if !limiter.Allow(identity.externalUserID) {
		w.Header().Set("Retry-After", "900")
		writeGatewayJSONError(w, http.StatusTooManyRequests, "PASSWORD_RATE_LIMITED", "Too many password change attempts. Try again later.")
		return
	}
	var input struct {
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
	}
	request.Body = http.MaxBytesReader(w, request.Body, 8<<10)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input.Password == "" || input.Password != input.ConfirmPassword {
		writeGatewayJSONError(w, http.StatusUnprocessableEntity, "PASSWORD_CONFIRMATION_MISMATCH", "Enter the same new password twice.")
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeGatewayJSONError(w, http.StatusUnprocessableEntity, "INVALID_REQUEST", "The password change request is invalid.")
		return
	}
	_, sessionToken, err := app.GatewaySession(request.Context(), identity.externalUserID, identity.username, identity.administrator)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "The fnOS identity could not be mapped to an OpenMailX account.")
		return
	}
	principal, err := app.AuthenticateUserSession(request.Context(), sessionToken)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "The OpenMailX session is no longer valid.")
		return
	}
	if err := app.ChangeGatewayPassword(request.Context(), principal, input.Password); err != nil {
		status := http.StatusUnprocessableEntity
		code := "PASSWORD_INVALID"
		message := "Use a password between 6 and 72 bytes."
		if errorsIsForbiddenOrUnauthorized(err) {
			status = http.StatusUnauthorized
			code = "UNAUTHORIZED"
			message = "The password could not be changed for this account."
		}
		writeGatewayJSONError(w, status, code, message)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"changed":true}`))
}

func standaloneTCPHandler(api http.Handler, mcp http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		for name := range request.Header {
			if strings.HasPrefix(strings.ToLower(name), "x-trim-") {
				request.Header.Del(name)
			}
		}
		path := request.URL.Path
		switch {
		case path == "/mcp" || strings.HasPrefix(path, "/mcp/"):
			cloned := request.Clone(request.Context())
			cloned.Host = "127.0.0.1"
			cloned.Header.Del("Origin")
			mcp.ServeHTTP(w, cloned)
		case strings.HasPrefix(path, "/api/v1/") &&
			!strings.HasPrefix(path, "/api/v1/auth/"):
			cloned := request.Clone(request.Context())
			cloned.Host = "127.0.0.1"
			cloned.Header.Del("Origin")
			api.ServeHTTP(w, cloned)
		default:
			http.NotFound(w, request)
		}
	})
}

func cloneWithoutGatewayHeaders(request *http.Request) *http.Request {
	cloned := request.Clone(request.Context())
	cloned.Header = request.Header.Clone()
	for name := range cloned.Header {
		if strings.HasPrefix(strings.ToLower(name), "x-trim-") {
			cloned.Header.Del(name)
		}
	}
	return cloned
}

func validSameOrigin(request *http.Request) bool {
	switch request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	fetchSite := strings.ToLower(strings.TrimSpace(request.Header.Get("Sec-Fetch-Site")))
	if fetchSite != "" && fetchSite != "same-origin" && fetchSite != "none" {
		return false
	}
	origin := strings.TrimSpace(request.Header.Get("Origin"))
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil || parsed.Host == "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	return sameAuthority(parsed.Host, parsed.Scheme, request.Host)
}

func sameAuthority(originHost, scheme, requestHost string) bool {
	originName, originPort := splitAuthority(originHost)
	requestName, requestPort := splitAuthority(requestHost)
	if originName == "" || !strings.EqualFold(originName, requestName) {
		return false
	}
	if originPort == "" {
		if scheme == "https" {
			originPort = "443"
		} else {
			originPort = "80"
		}
	}
	if requestPort == "" {
		requestPort = originPort
	}
	return originPort == requestPort
}

func splitAuthority(authority string) (string, string) {
	if host, port, err := net.SplitHostPort(authority); err == nil {
		return strings.ToLower(strings.TrimSuffix(host, ".")), port
	}
	return strings.ToLower(strings.Trim(strings.TrimSuffix(authority, "."), "[]")), ""
}

type gatewayStaticWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (writer *gatewayStaticWriter) WriteHeader(status int) {
	if !writer.wroteHeader {
		writer.wroteHeader = true
		writer.Header().Del("X-Frame-Options")
		csp := writer.Header().Get("Content-Security-Policy")
		writer.Header().Set("Content-Security-Policy", strings.ReplaceAll(csp, "frame-ancestors 'none'", "frame-ancestors 'self'"))
	}
	writer.ResponseWriter.WriteHeader(status)
}

func (writer *gatewayStaticWriter) Write(data []byte) (int, error) {
	if !writer.wroteHeader {
		writer.WriteHeader(http.StatusOK)
	}
	return writer.ResponseWriter.Write(data)
}

func (writer *gatewayStaticWriter) Flush() {
	if flusher, ok := writer.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func writeGatewayJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{"code": code, "message": message},
	})
}

func writeGatewayJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func errorsIsForbiddenOrUnauthorized(err error) bool {
	appError, ok := apperrors.As(err)
	return ok && (appError.Status == http.StatusForbidden || appError.Status == http.StatusUnauthorized)
}

type passwordLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
}

func newPasswordLimiter() *passwordLimiter {
	return &passwordLimiter{attempts: make(map[string][]time.Time)}
}

func (limiter *passwordLimiter) Allow(userID string) bool {
	now := time.Now()
	cutoff := now.Add(-15 * time.Minute)
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	recent := limiter.attempts[userID]
	kept := recent[:0]
	for _, attempt := range recent {
		if attempt.After(cutoff) {
			kept = append(kept, attempt)
		}
	}
	if len(kept) >= 5 {
		limiter.attempts[userID] = kept
		return false
	}
	limiter.attempts[userID] = append(kept, now)
	return true
}
