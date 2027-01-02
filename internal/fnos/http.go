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
	"github.com/openmailx/openmailx/internal/security"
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
		if !validGatewayRequest(request, bootstrapToken) {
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
		case request.URL.Path == gatewayPrefix+"/ui-api/fnos/entry" && request.Method == http.MethodGet:
			serveGatewayEntry(w, request, apiServer)
			return
		case request.URL.Path == gatewayPrefix+"/ui-api/fnos/login" && request.Method == http.MethodPost:
			serveGatewayLogin(w, request, apiServer, app)
			return
		case request.URL.Path == gatewayPrefix+"/ui-api/fnos/pin/reset" && request.Method == http.MethodPost:
			serveGatewayPINReset(w, request, apiServer, app)
			return
		case request.URL.Path == gatewayPrefix+"/ui-api/fnos/pin/unlock" && request.Method == http.MethodPost:
			serveGatewayPINUnlock(w, request, apiServer, app)
			return
		case request.URL.Path == gatewayPrefix+"/ui-api/fnos/standalone-tcp":
			if request.Method != http.MethodGet && request.Method != http.MethodPut {
				writeGatewayJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Use GET or PUT for standalone TCP settings.")
				return
			}
			serveGatewayStandaloneTCPConfig(w, request, standaloneTCP)
			return
		case strings.HasPrefix(request.URL.Path, gatewayPrefix+"/ui-api/"):
			serveGatewayUIAPI(w, request, apiHandler, apiServer, bootstrapToken)
			return
		}

		relative := strings.TrimPrefix(request.URL.Path, gatewayPrefix)
		if relative == "/api" || strings.HasPrefix(relative, "/api/") ||
			relative == "/mcp" || strings.HasPrefix(relative, "/mcp/") {
			http.NotFound(w, request)
			return
		}
		serveGatewayStatic(w, request, apiHandler, relative)
	})
}

func serveGatewayEntry(w http.ResponseWriter, request *http.Request, apiServer *httpapi.Server) {
	if apiServer != nil && !apiServer.EnforceCapability(w, request, platformcaps.AuthGatewayIdentity) {
		return
	}
	identity, err := readGatewayIdentity(request)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in through fnOS before opening OpenMailX.")
		return
	}
	capabilities := []platformcaps.Capability{}
	if apiServer != nil {
		capabilities = apiServer.Capabilities()
	}
	writeGatewayJSON(w, http.StatusOK, map[string]any{
		"loginRequired": true,
		"identity": map[string]any{
			"username":      identity.username,
			"administrator": identity.administrator,
		},
		"capabilities": capabilities,
	})
}

func serveGatewayLogin(
	w http.ResponseWriter,
	request *http.Request,
	apiServer *httpapi.Server,
	app *service.Service,
) {
	if apiServer != nil && !apiServer.EnforceCapability(w, request, platformcaps.AuthGatewayExplicitLogin) {
		return
	}
	identity, err := readGatewayIdentity(request)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in through fnOS before opening OpenMailX.")
		return
	}
	if app == nil {
		writeGatewayJSONError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "OpenMailX is not ready to sign in.")
		return
	}
	session, err := app.GatewayLogin(
		request.Context(),
		identity.externalUserID,
		identity.username,
		identity.administrator,
	)
	if err != nil {
		writeGatewayAppError(w, err, "GATEWAY_LOGIN_FAILED", "The fnOS identity could not be mapped to an OpenMailX account.")
		return
	}
	writeGatewayJSON(w, http.StatusOK, session)
}

func serveGatewayPINReset(
	w http.ResponseWriter,
	request *http.Request,
	apiServer *httpapi.Server,
	app *service.Service,
) {
	if apiServer != nil && !apiServer.EnforceCapability(w, request, platformcaps.AuthGatewayPINReset) {
		return
	}
	identity, err := readGatewayIdentity(request)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in through fnOS before resetting the PIN.")
		return
	}
	if app == nil {
		writeGatewayJSONError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "OpenMailX is not ready to reset the PIN.")
		return
	}
	var input struct {
		PIN string `json:"pin"`
	}
	request.Body = http.MaxBytesReader(w, request.Body, 8<<10)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeGatewayJSONError(w, http.StatusUnprocessableEntity, "INVALID_PIN_SETTINGS", "Use 4 to 8 digits for the new PIN.", map[string]string{"field": "pin"})
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeGatewayJSONError(w, http.StatusUnprocessableEntity, "INVALID_PIN_SETTINGS", "Use 4 to 8 digits for the new PIN.", map[string]string{"field": "pin"})
		return
	}
	status, err := app.ResetGatewayPIN(
		request.Context(),
		identity.externalUserID,
		strings.TrimSpace(request.Header.Get("X-OpenMailX-User-Session")),
		input.PIN,
	)
	if err != nil {
		writeGatewayAppError(w, err, "GATEWAY_PIN_RESET_FAILED", "The PIN could not be reset for the current fnOS account.")
		return
	}
	writeGatewayJSON(w, http.StatusOK, status)
}

// serveGatewayPINUnlock lets the PIN screen release the inactivity lock with
// the fnOS identity the unified gateway has already authenticated instead of
// asking for the PIN again. AuthGatewayPINReset is the capability for fnOS
// gateway PIN operations; one-click unlock shares it with the PIN reset.
func serveGatewayPINUnlock(
	w http.ResponseWriter,
	request *http.Request,
	apiServer *httpapi.Server,
	app *service.Service,
) {
	if apiServer != nil && !apiServer.EnforceCapability(w, request, platformcaps.AuthGatewayPINReset) {
		return
	}
	identity, err := readGatewayIdentity(request)
	if err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in through fnOS before unlocking the workspace.")
		return
	}
	if app == nil {
		writeGatewayJSONError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "OpenMailX is not ready to unlock the workspace.")
		return
	}
	status, err := app.UnlockGatewayPIN(
		request.Context(),
		identity.externalUserID,
		strings.TrimSpace(request.Header.Get("X-OpenMailX-User-Session")),
	)
	if err != nil {
		writeGatewayAppError(w, err, "GATEWAY_PIN_UNLOCK_FAILED", "The workspace could not be unlocked for the current fnOS account.")
		return
	}
	writeGatewayJSON(w, http.StatusOK, status)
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
	cloned.Header.Del(httpapi.NoLoopbackOAuthCallbackHeader)
	cloned.Header.Set(httpapi.NoLoopbackOAuthCallbackHeader, "1")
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
	if _, err := readGatewayIdentity(request); err != nil {
		writeGatewayJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in through fnOS before using OpenMailX.")
		return
	}
	if relative == "/api/v1/auth/register" {
		writeGatewayJSONError(w, http.StatusForbidden, "GATEWAY_AUTH_REQUIRED", "fnOS manages sign-in for this installation.")
		return
	}
	cloned := cloneWithoutGatewayHeaders(request)
	cloned.Host = "127.0.0.1"
	cloned.Header.Del("Origin")
	cloned.Header.Set("X-OpenMailX-Session", bootstrapToken)
	if !strings.HasPrefix(relative, "/api/v1/auth/") &&
		strings.TrimSpace(cloned.Header.Get("X-OpenMailX-User-Session")) == "" {
		writeGatewayJSONError(w, http.StatusUnauthorized, "GATEWAY_LOGIN_REQUIRED", "Choose how to sign in through the fnOS unified gateway.")
		return
	}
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
	if err := app.ChangeGatewayPasswordForIdentity(
		request.Context(),
		identity.externalUserID,
		strings.TrimSpace(request.Header.Get("X-OpenMailX-User-Session")),
		input.Password,
	); err != nil {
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
		case path == "/oauth/callback":
			api.ServeHTTP(w, standaloneLoopbackRequest(request, path))
		case strings.HasPrefix(path, "/api/v1/") &&
			!strings.HasPrefix(path, "/api/v1/auth/"):
			api.ServeHTTP(w, standaloneLoopbackRequest(request, path))
		case path == "/api" || strings.HasPrefix(path, "/api/"):
			http.NotFound(w, request)
		case path == gatewayPrefix || strings.HasPrefix(path, gatewayPrefix+"/"):
			// The web app's assets and API calls use the same gateway prefix
			// as the fnOS desktop entry so one frontend build serves both.
			serveStandaloneWeb(w, request, api)
		case request.Method == http.MethodGet || request.Method == http.MethodHead:
			// Opening the listener address in a browser loads the web app.
			api.ServeHTTP(w, standaloneLoopbackRequest(request, path))
		default:
			http.NotFound(w, request)
		}
	})
}

// standaloneLoopbackRequest turns an internet-facing listener request into
// the loopback request form the HTTP API expects. The fnOS gateway injects
// its identity and session with headers that never appear on a TCP socket;
// here a browser holds the same bootstrap token the web profile uses.
func standaloneLoopbackRequest(request *http.Request, path string) *http.Request {
	cloned := cloneWithoutGatewayHeaders(request)
	cloned.Host = "127.0.0.1"
	cloned.Header.Del(httpapi.NoLoopbackOAuthCallbackHeader)
	cloned.Header.Set(httpapi.NoLoopbackOAuthCallbackHeader, "1")
	cloned.Header.Del("Origin")
	cloned.URL.Path = path
	cloned.URL.RawPath = ""
	return cloned
}

// serveStandaloneWeb serves the same web app the fnOS gateway embeds for
// browsers that reach the optional TCP listener directly. There is no fnOS
// identity on this transport, so the page signs in with OpenMailX accounts
// and the browser talks to /app/openmailx/ui-api/... like it does inside the
// fnOS desktop window.
func serveStandaloneWeb(w http.ResponseWriter, request *http.Request, api http.Handler) {
	relative := strings.TrimPrefix(request.URL.Path, gatewayPrefix)
	if relative == "" {
		relative = "/"
	}
	switch {
	case relative == "/ui-api/fnos/entry":
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			http.NotFound(w, request)
			return
		}
		// The browser entry does not come through the fnOS gateway, so it
		// must not be offered the gateway identity login choice.
		writeGatewayJSON(w, http.StatusOK, map[string]any{
			"loginRequired": false,
			"identity":      map[string]any{"username": "", "administrator": false},
			"capabilities":  []any{},
		})
	case strings.HasPrefix(relative, "/ui-api/fnos/"):
		writeGatewayJSONError(w, http.StatusNotFound, "NOT_FOUND", "The fnOS gateway API is not available on the standalone TCP listener.")
	case strings.HasPrefix(relative, "/ui-api/"):
		api.ServeHTTP(w, standaloneLoopbackRequest(request, strings.TrimPrefix(relative, "/ui-api")))
	case relative == "/api" || strings.HasPrefix(relative, "/api/") ||
		relative == "/mcp" || strings.HasPrefix(relative, "/mcp/"):
		http.NotFound(w, request)
	default:
		api.ServeHTTP(w, standaloneLoopbackRequest(request, relative))
	}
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
	return validOrigin(request, origin)
}

// validGatewayRequest decides whether an unsafe request that arrived through
// the trusted fnOS gateway may run.
//
// The per-process bootstrap token is checked first: it is handed out only by
// session-config.js, which only a document on the fnOS gateway origin can
// read, so a request that carries it was built by the OpenMailX page. fnOS
// mobile App WebViews do not always describe that page in Origin and
// Sec-Fetch-Site — they may send Origin: null, no Origin at all, or fetch
// metadata that marks the page's own writes as cross-site — so the token is
// the proof that still holds on those devices.
//
// Without the token the request must still look same-origin to the browser:
// fetch metadata may only be same-origin/none, and an explicit Origin must
// name an authority the gateway is known to be serving the page from.
func validGatewayRequest(request *http.Request, bootstrapToken string) bool {
	switch request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if validGatewayBootstrapToken(request, bootstrapToken) {
		return true
	}
	fetchSite := strings.ToLower(strings.TrimSpace(request.Header.Get("Sec-Fetch-Site")))
	if fetchSite != "" && fetchSite != "same-origin" && fetchSite != "none" {
		return false
	}
	origin := strings.TrimSpace(request.Header.Get("Origin"))
	if origin == "" || strings.EqualFold(origin, "null") {
		return false
	}
	return validOrigin(request, origin)
}

func validGatewayBootstrapToken(request *http.Request, bootstrapToken string) bool {
	return bootstrapToken != "" &&
		security.TokenMatches(request.Header.Get("X-OpenMailX-Session"), security.HashToken(bootstrapToken))
}

func validOrigin(request *http.Request, origin string) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil || parsed.Host == "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	for _, authority := range gatewayOriginAuthorities(request) {
		if authority.scheme != "" && !strings.EqualFold(authority.scheme, parsed.Scheme) {
			continue
		}
		if sameAuthority(parsed.Host, parsed.Scheme, authority.host) {
			return true
		}
	}
	return false
}

// originAuthority is one browser-visible authority a gateway request may name
// in its Origin header. An empty scheme means the scheme is unknown, so the
// Origin scheme alone decides the default port.
type originAuthority struct {
	scheme string
	host   string
}

// gatewayOriginAuthorities lists the browser-visible authorities the Origin
// header of a gateway request may legitimately name.
//
// The fnOS unified gateway proxies to the app socket with its own Host value
// (fnOS sends "gateway") while the browser still sends the Origin of the
// address the user opened on this device. The gateway forwards that
// browser-visible host, scheme and port in X-Forwarded-Host, X-Forwarded-Proto
// and X-Forwarded-Port. Only the trusted gateway can reach the Unix socket, so
// these headers carry the same trust level as the X-Trim-* identity headers.
// The optional TCP listener never calls this code path.
func gatewayOriginAuthorities(request *http.Request) []originAuthority {
	authorities := []originAuthority{{host: request.Host}}
	forwardedHost := firstForwardedValue(request.Header.Get("X-Forwarded-Host"))
	forwardedProto := strings.ToLower(firstForwardedValue(request.Header.Get("X-Forwarded-Proto")))
	forwardedPort := firstForwardedValue(request.Header.Get("X-Forwarded-Port"))
	if forwardedProto != "http" && forwardedProto != "https" {
		forwardedProto = ""
	}
	if forwardedHost == "" && forwardedProto == "" && forwardedPort == "" {
		return authorities
	}
	if forwardedHost == "" {
		forwardedHost = request.Host
	}
	if !validForwardedHost(forwardedHost) {
		return authorities
	}
	if forwardedPort != "" && !authorityHasPort(forwardedHost) {
		forwardedHost = appendAuthorityPort(forwardedHost, forwardedPort)
	}
	authorities = append(authorities, originAuthority{scheme: forwardedProto, host: forwardedHost})
	return authorities
}

func firstForwardedValue(value string) string {
	if index := strings.IndexByte(value, ','); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(value)
}

func validForwardedHost(authority string) bool {
	parsed, err := url.Parse("//" + strings.TrimSpace(authority))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Path != "" ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return false
	}
	return true
}

func authorityHasPort(authority string) bool {
	parsed, err := url.Parse("//" + strings.TrimSpace(authority))
	return err == nil && parsed.Port() != ""
}

func appendAuthorityPort(authority, port string) string {
	parsed, err := url.Parse("//" + strings.TrimSpace(authority))
	if err != nil || parsed.Hostname() == "" {
		return authority
	}
	return net.JoinHostPort(parsed.Hostname(), port)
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

func writeGatewayJSONError(w http.ResponseWriter, status int, code, message string, details ...any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	payload := map[string]any{"code": code, "message": message}
	if len(details) > 0 && details[0] != nil {
		payload["details"] = details[0]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": payload,
	})
}

func writeGatewayAppError(w http.ResponseWriter, err error, fallbackCode, fallbackMessage string) {
	if appError, ok := apperrors.As(err); ok {
		writeGatewayJSONError(w, appError.Status, appError.Code, appError.Message, appError.Details)
		return
	}
	writeGatewayJSONError(w, http.StatusInternalServerError, fallbackCode, fallbackMessage)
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
