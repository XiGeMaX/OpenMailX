package httpapi

import (
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/service"
)

// NoLoopbackOAuthCallbackHeader tells the API that its loopback Host was
// synthesized by an internal proxy and cannot receive a browser callback.
const NoLoopbackOAuthCallbackHeader = "X-OpenMailX-No-Loopback-OAuth-Callback"

func (s *Server) handleListMailOAuthProviders(
	w http.ResponseWriter,
	r *http.Request,
	principal model.Principal,
) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": s.service.ListMailOAuthProviders()})
}

func (s *Server) handleStartMailOAuth(
	w http.ResponseWriter,
	r *http.Request,
	principal model.Principal,
) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.OAuthAccountInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.startMailOAuth(r, principal, "", input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleReauthorizeMailOAuth(
	w http.ResponseWriter,
	r *http.Request,
	principal model.Principal,
) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.OAuthAccountInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.startMailOAuth(r, principal, r.PathValue("accountID"), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) startMailOAuth(
	r *http.Request,
	principal model.Principal,
	accountID string,
	input service.OAuthAccountInput,
) (service.OAuthStartResult, error) {
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if provider != mailoauth.Microsoft {
		return service.OAuthStartResult{}, apperrors.WithDetails(
			apperrors.ErrInvalid,
			map[string]string{"field": "provider"},
		)
	}
	authorizationMode := strings.ToLower(strings.TrimSpace(input.AuthorizationMode))
	if authorizationMode == "" {
		authorizationMode = "auto"
	}
	switch authorizationMode {
	case "auto", "authorization_code", "device_code":
	default:
		return service.OAuthStartResult{}, apperrors.WithDetails(
			apperrors.New(
				422,
				"VALIDATION_ERROR",
				"authorizationMode must be auto, authorization_code, or device_code.",
			),
			map[string]string{"field": "authorizationMode"},
		)
	}
	if !s.service.MailOAuthProviderConfigured(provider) {
		return service.OAuthStartResult{}, apperrors.WithDetails(
			apperrors.New(409, "OAUTH_NOT_CONFIGURED", "Microsoft OAuth is not configured for this service."),
			map[string]string{"provider": provider},
		)
	}
	switch authorizationMode {
	case "device_code":
		// The web interface defaults to the device authorization grant: the
		// browser shows a one-time code, opens Microsoft's verification page
		// and the server polls the token endpoint until the user approves.
		return s.service.StartMailOAuthDeviceCode(r.Context(), principal, provider, accountID, input)
	case "authorization_code":
		// Plan B for browsers: the user opens the shared authorization URL
		// and pastes the returned code back into the waiting panel.
		return s.service.StartMailOAuthManual(
			r.Context(),
			principal,
			provider,
			accountID,
			input,
			mailoauth.ManualAuthorizationCodeRedirectURI,
		)
	}
	// auto: prefer a real callback, and only fall back to the manual paste
	// flow when this entry cannot receive one.
	if callbackURL := s.service.MailOAuthCallbackURL(); callbackURL != "" {
		return s.service.StartMailOAuth(r.Context(), principal, provider, accountID, input, callbackURL)
	}
	if strings.TrimSpace(r.Header.Get(NoLoopbackOAuthCallbackHeader)) != "1" {
		loopbackURL, loopbackErr := oauthCallbackURL(r.Host)
		if loopbackErr == nil {
			return s.service.StartMailOAuth(r.Context(), principal, provider, accountID, input, loopbackURL)
		}
	}
	return s.service.StartMailOAuthManual(
		r.Context(),
		principal,
		provider,
		accountID,
		input,
		mailoauth.ManualAuthorizationCodeRedirectURI,
	)
}

func (s *Server) handleMailOAuthStatus(
	w http.ResponseWriter,
	r *http.Request,
	principal model.Principal,
) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.GetMailOAuthStatus(r.Context(), principal, r.PathValue("flowID"))
	writeResult(w, result, err)
}

func (s *Server) handleCompleteMailOAuthAuthorizationCode(
	w http.ResponseWriter,
	r *http.Request,
	principal model.Principal,
) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.CompleteOAuthAuthorizationCodeInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CompleteMailOAuthAuthorizationCode(
		r.Context(), principal, r.PathValue("flowID"), input,
	)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCancelMailOAuth(
	w http.ResponseWriter,
	r *http.Request,
	principal model.Principal,
) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	err := s.service.CancelMailOAuth(r.Context(), principal, r.PathValue("flowID"))
	writeResult(w, map[string]bool{"cancelled": true}, err)
}

func (s *Server) handleMailOAuthCallback(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	err := s.service.CompleteMailOAuth(
		r.Context(),
		query.Get("state"),
		query.Get("code"),
		query.Get("error"),
	)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set(
		"Content-Security-Policy",
		"default-src 'none'; style-src 'unsafe-inline'; script-src 'sha256-jqxtvDkBbRAl9Hpqv68WdNOieepg8tJSYu1xIy7zT34='",
	)
	if err != nil {
		status := http.StatusBadRequest
		message := "The mailbox authorization could not be completed."
		if appErr, ok := apperrors.As(err); ok {
			if appErr.Status >= 400 && appErr.Status < 600 {
				status = appErr.Status
			}
			message = appErr.Message
		}
		writeOAuthCallbackPage(w, status, false, message)
		return
	}
	writeOAuthCallbackPage(
		w,
		http.StatusOK,
		true,
		"Authorization completed. OpenMailX verified IMAP and SMTP and saved this mailbox. You can close this tab and return to OpenMailX.",
	)
}

func writeOAuthCallbackPage(w http.ResponseWriter, status int, success bool, message string) {
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>OpenMailX</title><style>
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f2f1ed;color:#18212f;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
main{max-width:520px;margin:24px;padding:32px;background:#fff;border:1px solid #d7d9dd;border-radius:8px;box-shadow:0 10px 30px rgba(24,33,47,.08)}
.mark{width:32px;height:32px;display:grid;place-items:center;border-radius:50%%;background:%s;color:#fff;font-weight:700}
h1{margin:18px 0 8px;font-size:22px}p{margin:0;line-height:1.6;color:#586070}
</style></head><body><main><div class="mark">%s</div><h1>%s</h1><p>%s</p></main><script>window.close()</script></body></html>`,
		statusColor(success), statusMark(success), statusTitle(success), html.EscapeString(message))
}

func statusColor(success bool) string {
	if success {
		return "#2c8b68"
	}
	return "#c33f35"
}

func statusMark(success bool) string {
	if success {
		return "✓"
	}
	return "!"
}

func statusTitle(success bool) string {
	if success {
		return "邮箱授权完成"
	}
	return "邮箱授权未完成"
}

func (s *Server) configuredOAuthCallbackRequest(r *http.Request) bool {
	if s.service == nil || r.Method != http.MethodGet || r.URL.Path != "/oauth/callback" {
		return false
	}
	callback, err := url.Parse(s.service.MailOAuthCallbackURL())
	if err != nil || callback.Host == "" {
		return false
	}
	request, err := url.Parse(callback.Scheme + "://" + strings.TrimSpace(r.Host))
	if err != nil || request.User != nil || request.Host == "" ||
		request.Path != "" || request.RawQuery != "" || request.Fragment != "" {
		return false
	}
	return strings.EqualFold(
		strings.TrimSuffix(callback.Hostname(), "."),
		strings.TrimSuffix(request.Hostname(), "."),
	) && oauthAuthorityPort(callback) == oauthAuthorityPort(request)
}

func oauthAuthorityPort(value *url.URL) string {
	if port := value.Port(); port != "" {
		return port
	}
	switch strings.ToLower(value.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

func oauthCallbackURL(hostHeader string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(hostHeader))
	if err != nil || port == "" {
		return "", errors.New("loopback callback requires an explicit port")
	}
	if parsedPort, parseErr := strconv.Atoi(port); parseErr != nil || parsedPort < 1 || parsedPort > 65535 {
		return "", errors.New("loopback callback port is invalid")
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	switch host {
	case "localhost", "127.0.0.1", "::1":
	default:
		return "", errors.New("callback host must be loopback")
	}
	// Microsoft Entra ignores the port only when matching a localhost redirect
	// URI (RFC 8252 loopback exception). A 127.0.0.1 or [::1] redirect URI must
	// match a registered value exactly, port included, and the desktop API
	// listens on a fresh random loopback port on every launch. Always send the
	// localhost form of the request's own port so every loopback port matches a
	// registered http://localhost/.../oauth/callback.
	return "http://" + net.JoinHostPort("localhost", port) + "/oauth/callback", nil
}
