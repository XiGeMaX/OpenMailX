package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/buildinfo"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/platformcaps"
	"github.com/openmailx/openmailx/internal/security"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/web"
)

type Server struct {
	service        *service.Service
	sessionToken   string
	allowedOrigins map[string]bool
	allowedHosts   []string
	capabilities   *platformcaps.Registry
	logger         *slog.Logger
	instanceID     string
	handlerOnce    sync.Once
	handler        http.Handler
}

const applicationContentSecurityPolicy = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: http: https:; connect-src 'self' http://127.0.0.1:* http://localhost:* ws://127.0.0.1:* ws://localhost:*; font-src 'self' data:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"

// NoLoopbackOAuthCallbackHeader tells the API that its loopback Host was
// synthesized by an internal proxy and cannot receive a browser callback.
const NoLoopbackOAuthCallbackHeader = "X-OpenMailX-No-Loopback-OAuth-Callback"

func New(app *service.Service, sessionToken string, logger *slog.Logger) *Server {
	return NewWithCapabilities(
		app,
		sessionToken,
		logger,
		platformcaps.New(platformcaps.ProfileDefaultWeb, platformcaps.Conditions{}),
	)
}

func NewWithCapabilities(
	app *service.Service,
	sessionToken string,
	logger *slog.Logger,
	capabilities *platformcaps.Registry,
) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	if capabilities == nil {
		capabilities = platformcaps.New(platformcaps.ProfileDefaultWeb, platformcaps.Conditions{})
	}
	return &Server{
		service:      app,
		sessionToken: sessionToken,
		allowedOrigins: map[string]bool{
			"wails://wails":           true,
			"http://wails.localhost":  true,
			"https://wails.localhost": true,
		},
		capabilities: capabilities,
		logger:       logger,
	}
}

// SetInstanceID identifies this specific server process in runtime discovery
// and /healthz responses. It must be called before Handler is first requested.
func (s *Server) SetInstanceID(instanceID string) {
	s.instanceID = strings.TrimSpace(instanceID)
}

func (s *Server) Handler() http.Handler {
	s.handlerOnce.Do(func() {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /healthz", s.handleHealth)
		mux.HandleFunc("GET /session-config.js", s.handleSessionConfig)
		mux.HandleFunc("GET /oauth/callback", s.handleMailOAuthCallback)

		mux.Handle("GET /api/v1/auth/status", s.withLocalSession(s.handleAuthStatus))
		mux.Handle("POST /api/v1/auth/register", s.withLocalSession(s.handleRegister))
		mux.Handle("POST /api/v1/auth/login", s.withLocalSession(s.handleLogin))
		mux.Handle("POST /api/v1/auth/password/reset", s.withLocalSession(s.handleResetPassword))
		mux.Handle("POST /api/v1/auth/logout", s.withLocalSession(s.handleLogout))
		mux.Handle("GET /api/v1/auth/recovery-code", s.withUserSession(s.handleRecoveryCodeStatus))
		mux.Handle("POST /api/v1/auth/recovery-code", s.withUserSession(s.handleGenerateRecoveryCode))
		mux.Handle("GET /api/v1/auth/pin/status", s.withUserSession(s.handlePINStatus))
		mux.Handle("POST /api/v1/auth/pin/configure", s.withUserSession(s.handleConfigurePIN))
		mux.Handle("POST /api/v1/auth/pin/disable", s.withUserSession(s.handleDisablePIN))
		mux.Handle("POST /api/v1/auth/pin/lock", s.withUserSession(s.handleLockPIN))
		mux.Handle("POST /api/v1/auth/pin/unlock", s.withUserSession(s.handleUnlockPIN))
		mux.Handle("POST /api/v1/auth/pin/reset", s.withUserSession(s.handleResetPIN))
		mux.Handle("POST /api/v1/auth/pin/activity", s.withUserSession(s.handlePINActivity))
		mux.Handle("GET /api/v1/users", s.withAuth(s.handleListUsers))
		mux.Handle("PATCH /api/v1/users/{userID}", s.withAuth(s.handleUpdateUser))
		mux.Handle("POST /api/v1/users/{userID}/approve", s.withAuth(s.handleApproveUser))
		mux.Handle("POST /api/v1/users/{userID}/reject", s.withAuth(s.handleRejectUser))
		mux.Handle("GET /api/v1/invitations", s.withAuth(s.handleListInvitations))
		mux.Handle("POST /api/v1/invitations", s.withAuth(s.handleCreateInvitation))
		mux.Handle("PATCH /api/v1/invitations/{invitationID}", s.withAuth(s.handleUpdateInvitation))
		mux.Handle("DELETE /api/v1/invitations/{invitationID}", s.withAuth(s.handleRevokeInvitation))

		mux.Handle("GET /api/v1/bootstrap", s.withAuth(s.handleBootstrap))
		if buildinfo.IsBeta(buildinfo.Version) {
			mux.Handle("POST /api/v1/demo/seed", s.withAuth(s.handleDemoSeed))
		}
		mux.Handle("GET /api/v1/accounts", s.withAuth(s.handleListAccounts))
		mux.Handle("POST /api/v1/accounts", s.withAuth(s.handleCreateAccount))
		mux.Handle("GET /api/v1/accounts/presets", s.withAuth(s.handleListMailPresets))
		mux.Handle("POST /api/v1/accounts/discover", s.withAuth(s.handleDiscoverMailbox))
		mux.Handle("DELETE /api/v1/accounts/{accountID}", s.withAuth(s.handleDeleteAccount))
		mux.Handle("PATCH /api/v1/accounts/{accountID}", s.withAuth(s.handleUpdateAccount))
		mux.Handle("GET /api/v1/accounts/oauth/providers", s.withAuth(s.handleListMailOAuthProviders))
		mux.Handle("POST /api/v1/accounts/oauth/{provider}/start", s.withAuth(s.handleStartMailOAuth))
		mux.Handle("GET /api/v1/accounts/oauth/flows/{flowID}", s.withAuth(s.handleMailOAuthStatus))
		mux.Handle("POST /api/v1/accounts/oauth/flows/{flowID}/authorization-code", s.withAuth(s.handleCompleteMailOAuthAuthorizationCode))
		mux.Handle("DELETE /api/v1/accounts/oauth/flows/{flowID}", s.withAuth(s.handleCancelMailOAuth))
		mux.Handle("POST /api/v1/accounts/oauth/flows/{flowID}/current-tab", s.withAuth(s.handleMarkMailOAuthCurrentTab))
		mux.Handle("POST /api/v1/accounts/{accountID}/connection/oauth/{provider}/start", s.withAuth(s.handleReauthorizeMailOAuth))
		mux.Handle("POST /api/v1/accounts/imap", s.withAuth(s.handleCreateIMAPAccount))
		mux.Handle("POST /api/v1/accounts/imap/test", s.withAuth(s.handleTestIMAPConnection))
		mux.Handle("GET /api/v1/accounts/{accountID}/connection", s.withAuth(s.handleGetConnection))
		mux.Handle("PATCH /api/v1/accounts/{accountID}/connection", s.withAuth(s.handleUpdateConnection))
		mux.Handle("DELETE /api/v1/accounts/{accountID}/connection", s.withAuth(s.handleDisconnectConnection))
		mux.Handle("POST /api/v1/accounts/{accountID}/connection/reconnect", s.withAuth(s.handleReconnectConnection))
		mux.Handle("POST /api/v1/accounts/{accountID}/sync", s.withAuth(s.handleRequestSync))
		mux.Handle("GET /api/v1/accounts/{accountID}/folders", s.withAuth(s.handleListFolders))
		mux.Handle("GET /api/v1/threads", s.withAuth(s.handleListThreads))
		mux.Handle("POST /api/v1/threads/mark-all-read", s.withAuth(s.handleMarkAllThreadsRead))
		mux.Handle("GET /api/v1/threads/{threadID}", s.withAuth(s.handleGetThread))
		mux.Handle("PATCH /api/v1/threads/{threadID}", s.withAuth(s.handleUpdateThread))
		mux.Handle("DELETE /api/v1/threads/{threadID}", s.withAuth(s.handleDeleteThread))
		mux.Handle("POST /api/v1/threads/{threadID}/restore", s.withAuth(s.handleRestoreThread))
		mux.Handle("DELETE /api/v1/mail/trash", s.withAuth(s.handleEmptyTrash))
		mux.Handle("GET /api/v1/mail/spam-filter", s.withAuth(s.handleGetSpamFilter))
		mux.Handle("PUT /api/v1/mail/spam-filter", s.withAuth(s.handleUpdateSpamFilter))
		mux.Handle("GET /api/v1/search", s.withAuth(s.handleSearch))
		mux.Handle("POST /api/v1/drafts", s.withAuth(s.handleCreateDraft))
		mux.Handle("GET /api/v1/outbox", s.withAuth(s.handleListOutbox))
		mux.Handle("POST /api/v1/outbox", s.withAuth(s.handleSend))
		mux.Handle("POST /api/v1/outbox/{outboxID}/retry", s.withAuth(s.handleRetryOutbox))
		mux.Handle("DELETE /api/v1/outbox/{outboxID}", s.withAuth(s.handleCancelOutbox))
		mux.Handle("GET /api/v1/attachments/{attachmentID}/download", s.withAuth(s.handleDownloadAttachment))
		mux.Handle("GET /api/v1/attachments/collection/options", s.withAuth(s.handleAttachmentCollectionOptions))
		mux.Handle("POST /api/v1/attachments/collection/query", s.withAuth(s.handleAttachmentCollectionQuery))
		mux.Handle("POST /api/v1/attachments/collection/archive", s.withAuth(s.handleAttachmentCollectionArchive))
		mux.Handle("GET /api/v1/calendars", s.withAuth(s.handleListCalendars))
		mux.Handle("GET /api/v1/events", s.withAuth(s.handleListEvents))
		mux.Handle("POST /api/v1/events", s.withAuth(s.handleCreateEvent))
		mux.Handle("PATCH /api/v1/events/{eventID}", s.withAuth(s.handleUpdateEvent))
		mux.Handle("DELETE /api/v1/events/{eventID}", s.withAuth(s.handleDeleteEvent))
		mux.Handle("GET /api/v1/calendar-subscriptions", s.withAuth(s.handleListCalendarSubscriptions))
		mux.Handle("POST /api/v1/calendar-subscriptions", s.withAuth(s.handleCreateCalendarSubscription))
		mux.Handle("PATCH /api/v1/calendar-subscriptions/{subscriptionID}", s.withAuth(s.handleUpdateCalendarSubscription))
		mux.Handle("DELETE /api/v1/calendar-subscriptions/{subscriptionID}", s.withAuth(s.handleDeleteCalendarSubscription))
		mux.Handle("POST /api/v1/calendar-subscriptions/{subscriptionID}/sync", s.withAuth(s.handleSyncCalendarSubscription))
		mux.Handle("GET /api/v1/contacts", s.withAuth(s.handleListContacts))
		mux.Handle("GET /api/v1/address-books", s.withAuth(s.handleListAddressBooks))
		mux.Handle("POST /api/v1/contacts", s.withAuth(s.handleCreateContact))
		mux.Handle("PATCH /api/v1/contacts/{contactID}", s.withAuth(s.handleUpdateContact))
		mux.Handle("DELETE /api/v1/contacts/{contactID}", s.withAuth(s.handleDeleteContact))
		mux.Handle("GET /api/v1/task-lists", s.withAuth(s.handleListTaskLists))
		mux.Handle("GET /api/v1/tasks", s.withAuth(s.handleListTasks))
		mux.Handle("POST /api/v1/tasks", s.withAuth(s.handleCreateTask))
		mux.Handle("PATCH /api/v1/tasks/{taskID}", s.withAuth(s.handleUpdateTask))
		mux.Handle("DELETE /api/v1/tasks/{taskID}", s.withAuth(s.handleDeleteTask))
		mux.Handle("GET /api/v1/mcp-grants", s.withAuth(s.handleListGrants))
		mux.Handle("POST /api/v1/mcp-grants", s.withAuth(s.handleCreateGrant))
		mux.Handle("DELETE /api/v1/mcp-grants/{grantID}", s.withAuth(s.handleRevokeGrant))
		mux.Handle("GET /api/v1/api-tokens", s.withAuth(s.handleListTokens))
		mux.Handle("POST /api/v1/api-tokens", s.withAuth(s.handleCreateToken))
		mux.Handle("DELETE /api/v1/api-tokens/{tokenID}", s.withAuth(s.handleRevokeToken))
		mux.Handle("GET /api/v1/approvals", s.withAuth(s.handleListApprovals))
		mux.Handle("POST /api/v1/approvals/{approvalID}/decision", s.withAuth(s.handleApprovalDecision))
		mux.Handle("GET /api/v1/ai-assistant/config", s.withAuth(s.handleGetAIAssistantConfig))
		mux.Handle("PUT /api/v1/ai-assistant/config", s.withAuth(s.handleUpdateAIAssistantConfig))
		mux.Handle("POST /api/v1/ai-assistant/test", s.withAuth(s.handleTestAIAssistant))
		mux.Handle("POST /api/v1/ai-assistant/actions", s.withAuth(s.handleAIAssistantAction))
		mux.Handle("POST /api/v1/ai-assistant/daily-summary", s.withAuth(s.handleAIAssistantDailySummary))
		mux.Handle("GET /api/v1/translation/config", s.withAuth(s.handleGetTranslationConfig))
		mux.Handle("PUT /api/v1/translation/config", s.withAuth(s.handleUpdateTranslationConfig))
		mux.Handle("POST /api/v1/translation/test", s.withAuth(s.handleTestTranslationProvider))
		mux.Handle("POST /api/v1/translation/actions", s.withAuth(s.handleTranslate))
		mux.Handle("GET /api/v1/settings", s.withAuth(s.handleListSettings))
		mux.Handle("PATCH /api/v1/settings/{key}", s.withAuth(s.handleUpdateSetting))
		mux.Handle("GET /api/v1/notification-channels", s.withAuth(s.handleListNotificationChannels))
		mux.Handle("POST /api/v1/notification-channels", s.withAuth(s.handleCreateNotificationChannel))
		mux.Handle("PATCH /api/v1/notification-channels/{channelID}", s.withAuth(s.handleUpdateNotificationChannel))
		mux.Handle("DELETE /api/v1/notification-channels/{channelID}", s.withAuth(s.handleDeleteNotificationChannel))
		mux.Handle("POST /api/v1/notification-channels/{channelID}/test", s.withAuth(s.handleTestNotificationChannel))
		mux.Handle("GET /api/v1/notification-deliveries", s.withAuth(s.handleListNotificationDeliveries))
		mux.Handle("GET /api/v1/backups", s.withAuth(s.handleListBackups))
		mux.Handle("POST /api/v1/backups", s.withAuth(s.handleCreateBackup))
		mux.Handle("POST /api/v1/backups/{filename}/verify", s.withAuth(s.handleVerifyBackup))
		mux.Handle("GET /api/v1/backups/{filename}/download", s.withAuth(s.handleDownloadBackup))
		mux.Handle("GET /api/v1/audit", s.withAuth(s.handleAudit))
		mux.Handle("GET /api/v1/events/stream", s.withAuth(s.handleEventStream))
		mux.HandleFunc("/", s.handleStatic)

		s.handler = s.localRequestGuard(s.recover(s.requestLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !s.CheckRequestCapabilities(w, r) {
				return
			}
			mux.ServeHTTP(w, r)
		}))))
	})
	return s.handler
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	payload := map[string]any{"status": "ok", "service": "openmailx", "version": buildinfo.Version}
	if s.instanceID != "" {
		payload["instanceId"] = s.instanceID
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleSessionConfig(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = fmt.Fprintf(w, `window.__OPENMAILX_CONFIG__=%q;window.__OPENMAILX_VERSION__=%q;`, s.sessionToken, buildinfo.Version)
}

type contextKey string

const principalKey contextKey = "principal"
const userSessionHeader = "X-OpenMailX-User-Session"
const pinUnlockedUntilHeader = "X-OpenMailX-Pin-Unlocked-Until"

func (s *Server) withLocalSession(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(r.Header.Get("X-OpenMailX-Session"))
		if token == "" || !security.TokenMatches(token, security.HashToken(s.sessionToken)) {
			writeError(w, r, apperrors.ErrUnauthorized)
			return
		}
		next(w, r)
	})
}

func (s *Server) withAuth(next func(http.ResponseWriter, *http.Request, model.Principal)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		localToken := strings.TrimSpace(r.Header.Get("X-OpenMailX-Session"))
		userToken := strings.TrimSpace(r.Header.Get(userSessionHeader))
		authorization := strings.TrimSpace(r.Header.Get("Authorization"))
		bearerToken := ""
		if strings.HasPrefix(strings.ToLower(authorization), "bearer ") {
			bearerToken = strings.TrimSpace(authorization[7:])
		}
		var principal model.Principal
		switch {
		case localToken != "" && security.TokenMatches(localToken, security.HashToken(s.sessionToken)) && userToken != "":
			var err error
			principal, err = s.service.AuthenticateUserSession(r.Context(), userToken)
			if err != nil {
				writeError(w, r, err)
				return
			}
		case strings.HasPrefix(bearerToken, "omx_mcp_"):
			writeError(w, r, apperrors.New(401, "WRONG_CREDENTIAL_KIND", "MCP credentials cannot call the REST API."))
			return
		case strings.HasPrefix(bearerToken, "omx_"):
			var err error
			principal, err = s.service.AuthenticateApiToken(r.Context(), bearerToken)
			if err != nil {
				writeError(w, r, err)
				return
			}
		default:
			writeError(w, r, apperrors.ErrUnauthorized)
			return
		}
		if principal.Kind == "user" {
			unlockedUntil, err := s.service.TouchPINUnlocked(r.Context(), principal)
			if err != nil {
				writeError(w, r, err)
				return
			}
			if unlockedUntil != nil {
				w.Header().Set(pinUnlockedUntilHeader, unlockedUntil.UTC().Format(time.RFC3339Nano))
			}
		}
		ctx := context.WithValue(r.Context(), principalKey, principal)
		next(w, r.WithContext(ctx), principal)
	})
}

func (s *Server) withUserSession(next func(http.ResponseWriter, *http.Request, model.Principal)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		localToken := strings.TrimSpace(r.Header.Get("X-OpenMailX-Session"))
		userToken := strings.TrimSpace(r.Header.Get(userSessionHeader))
		if localToken == "" || !security.TokenMatches(localToken, security.HashToken(s.sessionToken)) || userToken == "" {
			writeError(w, r, apperrors.ErrUnauthorized)
			return
		}
		principal, err := s.service.AuthenticateUserSession(r.Context(), userToken)
		if err != nil {
			writeError(w, r, err)
			return
		}
		ctx := context.WithValue(r.Context(), principalKey, principal)
		next(w, r.WithContext(ctx), principal)
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	result, err := s.service.AuthStatus(r.Context(), strings.TrimSpace(r.Header.Get(userSessionHeader)))
	writeResult(w, result, err)
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var input service.RegisterInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.Register(r.Context(), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var input service.LoginInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.Login(r.Context(), input)
	writeResult(w, result, err)
}

func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	var input service.ResetPasswordInput
	if !readJSON(w, r, &input) {
		return
	}
	if err := s.service.ResetPasswordWithRecovery(r.Context(), input); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRecoveryCodeStatus(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.GetRecoveryCodeStatus(r.Context(), principal)
	writeResult(w, result, err)
}

func (s *Server) handleGenerateRecoveryCode(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.GenerateRecoveryCodeInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.GenerateRecoveryCode(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.service.Logout(r.Context(), strings.TrimSpace(r.Header.Get(userSessionHeader))); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePINStatus(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.GetPINStatus(r.Context(), principal)
	writeResult(w, result, err)
}

func (s *Server) handleConfigurePIN(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.ConfigurePINInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.ConfigurePIN(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleDisablePIN(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.UnlockPINInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.DisablePIN(r.Context(), principal, input.PIN)
	writeResult(w, result, err)
}

func (s *Server) handleLockPIN(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.LockPIN(r.Context(), principal)
	writeResult(w, result, err)
}

func (s *Server) handleUnlockPIN(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.UnlockPINInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UnlockPIN(r.Context(), principal, input.PIN)
	writeResult(w, result, err)
}

func (s *Server) handleResetPIN(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.ResetPINInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.ResetPIN(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handlePINActivity(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	unlockedUntil, err := s.service.TouchPINUnlocked(r.Context(), principal)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if unlockedUntil != nil {
		w.Header().Set(pinUnlockedUntilHeader, unlockedUntil.UTC().Format(time.RFC3339Nano))
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListUsers(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.UpdateUserInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateUser(r.Context(), principal, r.PathValue("userID"), input)
	writeResult(w, result, err)
}

func (s *Server) handleApproveUser(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ApproveUser(r.Context(), principal, r.PathValue("userID"))
	writeResult(w, result, err)
}

func (s *Server) handleRejectUser(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.RejectUser(r.Context(), principal, r.PathValue("userID"))
	writeResult(w, result, err)
}

func (s *Server) handleListInvitations(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListInvitations(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleCreateInvitation(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.CreateInvitationInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateInvitation(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleUpdateInvitation(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.UpdateInvitationInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateInvitation(r.Context(), principal, r.PathValue("invitationID"), input)
	writeResult(w, result, err)
}

func (s *Server) handleRevokeInvitation(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.RevokeInvitation(r.Context(), principal, r.PathValue("invitationID"))
	writeResult(w, result, err)
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.Bootstrap(r.Context(), principal)
	result.Capabilities = s.capabilities.List()
	writeResult(w, result, err)
}

// Capabilities returns the current platform contract for fnOS entry-point
// discovery that must happen before an OpenMailX user session exists.
func (s *Server) Capabilities() []platformcaps.Capability {
	if s == nil || s.capabilities == nil {
		return []platformcaps.Capability{}
	}
	return s.capabilities.List()
}

// EnforceCapability writes the shared capability error contract when an operation
// is unavailable on this platform or runtime.
func (s *Server) EnforceCapability(w http.ResponseWriter, r *http.Request, id platformcaps.ID) bool {
	capability, ok := s.capabilities.Get(id)
	if ok && capability.Available {
		return true
	}
	reason := capability.Reason
	if !ok {
		reason = platformcaps.ReasonCapabilityUnknown
	} else if reason == "" {
		reason = platformcaps.ReasonRuntimeUnavailable
	}
	writeError(w, r, apperrors.WithDetails(
		apperrors.New(
			http.StatusNotImplemented,
			"CAPABILITY_UNAVAILABLE",
			"This capability is not available in the current platform configuration.",
		),
		map[string]string{
			"capability": string(id),
			"reason":     string(reason),
		},
	))
	return false
}

// CheckRequestCapabilities enforces capability contracts before authentication,
// identity mapping, request parsing, or other side effects.
func (s *Server) CheckRequestCapabilities(w http.ResponseWriter, r *http.Request) bool {
	id, required := capabilityForRequest(r.Method, r.URL.Path)
	if !required {
		return true
	}
	return s.EnforceCapability(w, r, id)
}

func capabilityForRequest(method, path string) (platformcaps.ID, bool) {
	if method == http.MethodGet && path == "/oauth/callback" {
		return platformcaps.OAuthBrowserLogin, true
	}
	if method != http.MethodPost {
		return "", false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 6 &&
		parts[0] == "api" &&
		parts[1] == "v1" &&
		parts[2] == "accounts" &&
		parts[3] == "oauth" &&
		parts[4] != "" &&
		parts[5] == "start" {
		return platformcaps.OAuthBrowserLogin, true
	}
	if len(parts) == 8 &&
		parts[0] == "api" &&
		parts[1] == "v1" &&
		parts[2] == "accounts" &&
		parts[3] != "" &&
		parts[4] == "connection" &&
		parts[5] == "oauth" &&
		parts[6] != "" &&
		parts[7] == "start" {
		return platformcaps.OAuthBrowserLogin, true
	}
	if len(parts) == 7 &&
		parts[0] == "api" &&
		parts[1] == "v1" &&
		parts[2] == "accounts" &&
		parts[3] == "oauth" &&
		parts[4] == "flows" &&
		parts[5] != "" &&
		parts[6] == "authorization-code" {
		return platformcaps.OAuthBrowserLogin, true
	}
	if len(parts) == 7 &&
		parts[0] == "api" &&
		parts[1] == "v1" &&
		parts[2] == "accounts" &&
		parts[3] == "oauth" &&
		parts[4] == "flows" &&
		parts[5] != "" &&
		parts[6] == "current-tab" {
		return platformcaps.OAuthLoopbackCallback, true
	}
	return "", false
}

func (s *Server) handleDemoSeed(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	if err := s.service.SeedDemoFor(r.Context(), principal); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]bool{"seeded": true})
}

func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListAccounts(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleCreateAccount(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input model.Account
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateAccount(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if err := s.service.DeleteLocalWorkspace(r.Context(), principal, r.PathValue("accountID")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUpdateAccount(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.UpdateAccountInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateAccount(
		r.Context(),
		principal,
		r.PathValue("accountID"),
		input,
	)
	writeResult(w, result, err)
}

func (s *Server) handleListMailOAuthProviders(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	items := s.service.ListMailOAuthProviders()
	for index := range items {
		items[index].AuthorizationCodeAvailable = oauthAuthorizationCodeAvailable(items[index].ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func oauthAuthorizationCodeAvailable(providerID string) bool {
	return providerID == mailoauth.Gmail || providerID == mailoauth.Microsoft
}

type discoverMailboxInput struct {
	Email string `json:"email"`
}

func (s *Server) handleListMailPresets(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	writeList(w, s.service.MailPresets(), nil)
}

func (s *Server) handleDiscoverMailbox(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input discoverMailboxInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.DiscoverMailbox(r.Context(), principal, input.Email)
	writeResult(w, result, err)
}

func (s *Server) handleStartMailOAuth(w http.ResponseWriter, r *http.Request, principal model.Principal) {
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

func (s *Server) handleReauthorizeMailOAuth(w http.ResponseWriter, r *http.Request, principal model.Principal) {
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
	if provider != mailoauth.Gmail && provider != mailoauth.Microsoft {
		return service.OAuthStartResult{}, apperrors.WithDetails(
			apperrors.ErrInvalid,
			map[string]string{"field": "provider"},
		)
	}
	authorizationMode := strings.ToLower(strings.TrimSpace(input.AuthorizationMode))
	if authorizationMode == "" {
		authorizationMode = "auto"
	}
	if provider == mailoauth.Microsoft &&
		authorizationMode != "auto" &&
		authorizationMode != "device_code" &&
		authorizationMode != "authorization_code" {
		return service.OAuthStartResult{}, apperrors.WithDetails(
			apperrors.New(422, "VALIDATION_ERROR", "Choose a supported Microsoft authorization mode."),
			map[string]string{"field": "authorizationMode"},
		)
	}
	if !s.service.MailOAuthProviderConfigured(provider) {
		return service.OAuthStartResult{}, apperrors.WithDetails(
			apperrors.New(409, "OAUTH_NOT_CONFIGURED", "OAuth is not configured for this mail provider."),
			map[string]string{"provider": provider},
		)
	}
	if provider == mailoauth.Microsoft && authorizationMode == "device_code" {
		return s.service.StartMailOAuthDevice(
			r.Context(),
			principal,
			provider,
			accountID,
			input,
		)
	}
	if callbackURL := s.service.MailOAuthCallbackURL(); callbackURL != "" {
		return s.service.StartMailOAuth(r.Context(), principal, provider, accountID, input, callbackURL)
	}
	if strings.TrimSpace(r.Header.Get(NoLoopbackOAuthCallbackHeader)) != "1" {
		loopbackURL, loopbackErr := oauthCallbackURL(r.Host)
		if loopbackErr == nil {
			return s.service.StartMailOAuth(r.Context(), principal, provider, accountID, input, loopbackURL)
		}
	}
	// Without an inbound callback both Gmail and Microsoft use the
	// authorization-code return flow: the browser keeps the code in its
	// address bar and the user pastes it back into the waiting panel. This is
	// the same experience on desktop, web, Docker and fnOS entry points.
	manualRedirectURI := mailoauth.ManualAuthorizationCodeRedirectURI
	if provider == mailoauth.Gmail {
		manualRedirectURI = mailoauth.GmailManualAuthorizationCodeRedirectURI
	}
	return s.service.StartMailOAuthManual(
		r.Context(),
		principal,
		provider,
		accountID,
		input,
		manualRedirectURI,
	)
}

func (s *Server) handleMailOAuthStatus(w http.ResponseWriter, r *http.Request, principal model.Principal) {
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

func (s *Server) handleCancelMailOAuth(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	err := s.service.CancelMailOAuth(r.Context(), principal, r.PathValue("flowID"))
	writeResult(w, map[string]bool{"cancelled": true}, err)
}

func (s *Server) handleMarkMailOAuthCurrentTab(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	returnOrigin, err := s.oauthReturnOriginForRequest(r)
	if err != nil {
		writeError(w, r, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "returnOrigin"}))
		return
	}
	if err := s.service.MarkMailOAuthCurrentTab(r.Context(), principal, r.PathValue("flowID"), returnOrigin); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// oauthReturnOriginForRequest resolves where the browser should land after an
// OAuth callback for the current-tab flow. Loopback entry points keep their
// existing http origin; operator-allowed hosts (reverse proxy domains and
// explicitly published web/Docker hosts) keep their own origin so the web app
// resumes in the tab that started the authorization.
func (s *Server) oauthReturnOriginForRequest(r *http.Request) (string, error) {
	if loopbackRequestHost(r.Host) {
		return oauthReturnOrigin(r.Host)
	}
	hostport := strings.TrimSpace(r.Host)
	if !s.allowedRequestHost(hostport) {
		return "", errors.New("OAuth return origin must be loopback or an allowed host")
	}
	scheme := "http"
	if s.service != nil {
		if callback, err := url.Parse(s.service.MailOAuthCallbackURL()); err == nil &&
			strings.EqualFold(callback.Scheme, "https") &&
			hostAuthorityMatches(strings.ToLower(callback.Host), strings.ToLower(hostport)) {
			scheme = "https"
		}
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		scheme = "https"
	}
	return scheme + "://" + hostport, nil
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
	// Keep the loopback host the API actually received its request on. The
	// desktop and headless API bind 127.0.0.1; redirecting to localhost can
	// resolve to ::1 first on systems that register both loopback families and
	// leave the browser talking to nothing. Preserving the request host keeps
	// the OAuth redirect and the listener on the same address family.
	return "http://" + net.JoinHostPort(host, port) + "/oauth/callback", nil
}

func oauthReturnOrigin(hostHeader string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(hostHeader))
	if err != nil || port == "" {
		return "", errors.New("OAuth return origin requires a loopback port")
	}
	parsedPort, err := strconv.Atoi(port)
	if err != nil || parsedPort < 1 || parsedPort > 65535 {
		return "", errors.New("OAuth return origin port is invalid")
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	switch host {
	case "localhost", "127.0.0.1", "::1":
	default:
		return "", errors.New("OAuth return origin must be loopback")
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(parsedPort)), nil
}

func (s *Server) handleMailOAuthCallback(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	returnOrigin := s.service.MailOAuthCallbackReturnOrigin(query.Get("state"))
	err := s.service.CompleteMailOAuth(r.Context(), query.Get("state"), query.Get("code"), query.Get("error"))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	if returnOrigin != "" {
		destination := returnOrigin + "/?oauth=completed"
		if err != nil {
			destination = returnOrigin + "/?oauth=failed"
		}
		w.Header().Set("Location", destination)
		w.WriteHeader(http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'sha256-jqxtvDkBbRAl9Hpqv68WdNOieepg8tJSYu1xIy7zT34='")
	if err != nil {
		status := http.StatusBadRequest
		if appErr, ok := apperrors.As(err); ok && appErr.Status >= 400 && appErr.Status < 600 {
			status = appErr.Status
		}
		message := "The mailbox authorization could not be completed."
		if appErr, ok := apperrors.As(err); ok {
			message = appErr.Message
		}
		writeOAuthCallbackPage(w, status, false, message)
		return
	}
	writeOAuthCallbackPage(w, http.StatusOK, true, "Authorization completed. OpenMailX verified IMAP and SMTP and saved this mailbox. You can close this tab and return to OpenMailX.")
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

func (s *Server) handleCreateIMAPAccount(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.IMAPConnectionInput
	if !readJSON(w, r, &input) {
		return
	}
	account, connection, err := s.service.CreateIMAPAccount(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"account": account, "connection": connection})
}

func (s *Server) handleTestIMAPConnection(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.ConnectionTestInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.TestIMAPConnection(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleGetConnection(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.GetIMAPConnection(r.Context(), principal, r.PathValue("accountID"))
	writeResult(w, result, err)
}

func (s *Server) handleUpdateConnection(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.IMAPConnectionInput
	if !readJSON(w, r, &input) {
		return
	}
	account, connection, err := s.service.UpdateIMAPConnection(r.Context(), principal, r.PathValue("accountID"), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": account, "connection": connection})
}

func (s *Server) handleReconnectConnection(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	s.handleUpdateConnection(w, r, principal)
}

func (s *Server) handleDisconnectConnection(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.DisconnectIMAPAccount(r.Context(), principal, r.PathValue("accountID"))
	writeResult(w, result, err)
}

func (s *Server) handleRequestSync(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.RequestAccountSync(r.Context(), principal, r.PathValue("accountID"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func (s *Server) handleListFolders(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListFolders(r.Context(), principal, r.PathValue("accountID"))
	writeList(w, result, err)
}

func (s *Server) handleListThreads(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	query := r.URL.Query()
	result, err := s.service.ListThreads(r.Context(), principal, service.ThreadListInput{
		AccountID: query.Get("accountId"),
		FolderID:  query.Get("folderId"),
		Role:      query.Get("role"),
		Query:     query.Get("q"),
		View:      query.Get("view"),
		Cursor:    query.Get("cursor"),
		Limit:     parsePositive(query.Get("limit"), 40),
	})
	writeResult(w, result, err)
}

func (s *Server) handleMarkAllThreadsRead(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.MarkAllThreadsReadInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.MarkAllThreadsRead(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleGetThread(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.GetThread(r.Context(), principal, r.PathValue("threadID"))
	writeResult(w, result, err)
}

func (s *Server) handleUpdateThread(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.UpdateThreadInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateThread(r.Context(), principal, r.PathValue("threadID"), input)
	writeResult(w, result, err)
}

func (s *Server) handleDeleteThread(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.DeleteThread(r.Context(), principal, r.PathValue("threadID"))
	writeResult(w, result, err)
}

func (s *Server) handleRestoreThread(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.RestoreThread(r.Context(), principal, r.PathValue("threadID"))
	writeResult(w, result, err)
}

func (s *Server) handleEmptyTrash(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.EmptyTrash(r.Context(), principal, strings.TrimSpace(r.URL.Query().Get("accountId")))
	writeResult(w, result, err)
}

func (s *Server) handleGetSpamFilter(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.GetSpamFilter(r.Context(), principal)
	writeResult(w, result, err)
}

func (s *Server) handleUpdateSpamFilter(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.SpamFilterSettings
	if !readJSONLimit(w, r, &input, 64<<10) {
		return
	}
	result, err := s.service.UpdateSpamFilter(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.Search(r.Context(), principal, r.URL.Query().Get("q"), r.URL.Query().Get("accountId"), parsePositive(r.URL.Query().Get("limit"), 40))
	writeResult(w, result, err)
}

func (s *Server) handleCreateDraft(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.CreateDraftInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateDraft(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleListOutbox(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListOutbox(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.SendInput
	if !readJSONLimit(w, r, &input, 32<<20) {
		return
	}
	input.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	result, err := s.service.Send(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	if result.SendAt.After(time.Now().Add(2 * time.Second)) {
		status = http.StatusAccepted
	}
	writeJSON(w, status, result)
}

func (s *Server) handleRetryOutbox(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.RetryOutbox(r.Context(), principal, r.PathValue("outboxID"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func (s *Server) handleCancelOutbox(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.CancelOutbox(r.Context(), principal, r.PathValue("outboxID"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleDownloadAttachment(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	attachment, err := s.service.DownloadAttachment(r.Context(), principal, r.PathValue("attachmentID"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": attachment.Filename})
	if disposition == "" {
		disposition = `attachment; filename="attachment"`
	}
	w.Header().Set("Content-Type", attachment.MimeType)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.Itoa(len(attachment.Content)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(attachment.Content)
}

func (s *Server) handleAttachmentCollectionOptions(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.AttachmentCollectionOptions(r.Context(), principal)
	writeResult(w, result, err)
}

func (s *Server) handleAttachmentCollectionQuery(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.AttachmentCollectionFilter
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.QueryAttachmentCollection(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleAttachmentCollectionArchive(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.AttachmentCollectionFilter
	if !readJSON(w, r, &input) {
		return
	}
	archive, err := s.service.BuildAttachmentCollectionArchive(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	defer os.Remove(archive.Path)
	file, err := os.Open(archive.Path)
	if err != nil {
		writeError(w, r, apperrors.New(500, "ATTACHMENT_COLLECTION_FAILED", "The attachment archive could not be opened."))
		return
	}
	defer file.Close()
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": archive.Filename})
	if disposition == "" {
		disposition = `attachment; filename="openmailx-attachments.zip"`
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.FormatInt(archive.Size, 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, file)
}

func (s *Server) handleListCalendars(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListCalendars(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListEvents(r.Context(), principal, r.URL.Query().Get("accountId"))
	writeList(w, result, err)
}

func (s *Server) handleCreateEvent(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.CreateEventInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateEvent(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleUpdateEvent(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.UpdateEventInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateEvent(r.Context(), principal, r.PathValue("eventID"), input)
	writeResult(w, result, err)
}

func (s *Server) handleDeleteEvent(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if err := s.service.DeleteEvent(r.Context(), principal, r.PathValue("eventID")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListCalendarSubscriptions(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.ListCalendarSubscriptions(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleCreateCalendarSubscription(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.CreateCalendarSubscriptionInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateCalendarSubscription(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleUpdateCalendarSubscription(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.UpdateCalendarSubscriptionInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateCalendarSubscription(r.Context(), principal, r.PathValue("subscriptionID"), input)
	writeResult(w, result, err)
}

func (s *Server) handleDeleteCalendarSubscription(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	if err := s.service.DeleteCalendarSubscription(r.Context(), principal, r.PathValue("subscriptionID")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSyncCalendarSubscription(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.SyncCalendarSubscription(r.Context(), principal, r.PathValue("subscriptionID"))
	writeResult(w, result, err)
}

func (s *Server) handleListContacts(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListContacts(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleListAddressBooks(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListAddressBooks(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleCreateContact(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.CreateContactInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateContact(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleUpdateContact(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.UpdateContactInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateContact(r.Context(), principal, r.PathValue("contactID"), input)
	writeResult(w, result, err)
}

func (s *Server) handleDeleteContact(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if err := s.service.DeleteContact(r.Context(), principal, r.PathValue("contactID")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTaskLists(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListTaskLists(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListTasks(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.CreateTaskInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateTask(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.UpdateTaskInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateTask(r.Context(), principal, r.PathValue("taskID"), input)
	writeResult(w, result, err)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if err := s.service.DeleteTask(r.Context(), principal, r.PathValue("taskID")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListGrants(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListMcpGrants(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleCreateGrant(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.CreateMcpGrantInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateMcpGrant(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleRevokeGrant(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if err := s.service.RevokeMcpGrant(r.Context(), principal, r.PathValue("grantID")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListApiTokens(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input service.CreateApiTokenInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateApiToken(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if err := s.service.RevokeApiToken(r.Context(), principal, r.PathValue("tokenID")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListApprovals(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleApprovalDecision(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input struct {
		Approve bool `json:"approve"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.DecideApproval(r.Context(), principal, r.PathValue("approvalID"), input.Approve)
	writeResult(w, result, err)
}

func (s *Server) handleGetAIAssistantConfig(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.GetAIAssistantConfig(r.Context(), principal)
	writeResult(w, result, err)
}

func (s *Server) handleUpdateAIAssistantConfig(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.AIAssistantConfigInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateAIAssistantConfig(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleTestAIAssistant(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.AIAssistantConfigInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.TestAIAssistant(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleAIAssistantAction(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.AIAssistantActionInput
	if !readJSONLimit(w, r, &input, 256<<10) {
		return
	}
	result, err := s.service.RunAIAssistantAction(r.Context(), principal, input)
	if errors.Is(err, context.DeadlineExceeded) {
		writeError(w, r, apperrors.New(504, "AI_PROVIDER_TIMEOUT", "The configured AI provider did not respond in time."))
		return
	}
	writeResult(w, result, err)
}

func (s *Server) handleAIAssistantDailySummary(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.AIAssistantDailySummaryInput
	if !readJSONLimit(w, r, &input, 32<<10) {
		return
	}
	result, err := s.service.RunAIDailySummary(r.Context(), principal, input)
	if errors.Is(err, context.DeadlineExceeded) {
		writeError(w, r, apperrors.New(504, "AI_PROVIDER_TIMEOUT", "The configured AI provider did not respond in time."))
		return
	}
	writeResult(w, result, err)
}

func (s *Server) handleGetTranslationConfig(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.GetTranslationConfig(r.Context(), principal)
	writeResult(w, result, err)
}

func (s *Server) handleUpdateTranslationConfig(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.TranslationConfigInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateTranslationConfig(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleTestTranslationProvider(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.TranslationConfigInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.TestTranslationProvider(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleTranslate(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.TranslationActionInput
	if !readJSONLimit(w, r, &input, 256<<10) {
		return
	}
	result, err := s.service.Translate(r.Context(), principal, input)
	writeResult(w, result, err)
}

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListBackups(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleListSettings(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListSettings(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleUpdateSetting(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	var input struct {
		Value *string `json:"value"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.Value == nil {
		writeError(w, r, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "value"}))
		return
	}
	result, err := s.service.UpdateSetting(r.Context(), principal, r.PathValue("key"), *input.Value)
	writeResult(w, result, err)
}

func (s *Server) handleListNotificationChannels(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.ListNotificationChannels(r.Context(), principal)
	writeList(w, result, err)
}

func (s *Server) handleCreateNotificationChannel(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.NotificationChannelInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.CreateNotificationChannel(r.Context(), principal, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleUpdateNotificationChannel(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	var input service.NotificationChannelInput
	if !readJSON(w, r, &input) {
		return
	}
	result, err := s.service.UpdateNotificationChannel(r.Context(), principal, r.PathValue("channelID"), input)
	writeResult(w, result, err)
}

func (s *Server) handleDeleteNotificationChannel(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	err := s.service.DeleteNotificationChannel(r.Context(), principal, r.PathValue("channelID"))
	writeResult(w, map[string]bool{"deleted": true}, err)
}

func (s *Server) handleTestNotificationChannel(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	err := s.service.TestNotificationChannel(r.Context(), principal, r.PathValue("channelID"))
	writeResult(w, map[string]bool{"ok": true}, err)
}

func (s *Server) handleListNotificationDeliveries(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	result, err := s.service.ListNotificationDeliveries(r.Context(), principal, parsePositive(r.URL.Query().Get("limit"), 30))
	writeList(w, result, err)
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.CreateBackup(r.Context(), principal)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleVerifyBackup(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	filename := r.PathValue("filename")
	if err := s.service.VerifyBackup(r.Context(), principal, filename); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"verified": true})
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	filename := r.PathValue("filename")
	path, err := s.service.BackupPath(principal, filename)
	if err != nil {
		writeError(w, r, apperrors.ErrNotFound)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	result, err := s.service.ListAudit(r.Context(), principal, parsePositive(r.URL.Query().Get("limit"), 50))
	writeList(w, result, err)
}

func (s *Server) handleEventStream(w http.ResponseWriter, r *http.Request, principal model.Principal) {
	if !requireLocalUser(w, r, principal) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, r, apperrors.New(500, "STREAM_UNAVAILABLE", "Streaming is unavailable."))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	after, _ := strconv.ParseUint(r.Header.Get("Last-Event-ID"), 10, 64)
	history, events, cancel := s.service.Events().Subscribe(principalOwnerID(principal), after)
	defer cancel()
	sendEvent := func(event service.Event) bool {
		if err := s.service.CheckPINUnlocked(r.Context(), principal); err != nil {
			return false
		}
		data, err := json.Marshal(event.Data)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", event.ID, event.Type, data); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	for _, event := range history {
		if !sendEvent(event) {
			return
		}
	}
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case event := <-events:
			if !sendEvent(event) {
				return
			}
		case <-keepAlive.C:
			if err := s.service.CheckPINUnlocked(r.Context(), principal); err != nil {
				return
			}
			_, _ = fmt.Fprint(w, ": keep-alive\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	dist, err := fs.Sub(web.Assets, "dist")
	if err != nil {
		http.Error(w, "frontend is unavailable", http.StatusInternalServerError)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	if !fs.ValidPath(path) {
		http.NotFound(w, r)
		return
	}
	if info, err := fs.Stat(dist, path); err != nil || info.IsDir() {
		path = "index.html"
	}
	data, err := fs.ReadFile(dist, path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasSuffix(path, ".js"):
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case strings.HasSuffix(path, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(path, ".webmanifest"):
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	case strings.HasSuffix(path, ".svg"):
		w.Header().Set("Content-Type", "image/svg+xml")
	case strings.HasSuffix(path, ".png"):
		w.Header().Set("Content-Type", "image/png")
	case strings.HasSuffix(path, ".ico"):
		w.Header().Set("Content-Type", "image/x-icon")
	case strings.HasSuffix(path, ".yaml"):
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	case strings.HasSuffix(path, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", applicationContentSecurityPolicy)
	}
	if path == "sw.js" || path == "index.html" || path == "site.webmanifest" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func requireLocalUser(w http.ResponseWriter, r *http.Request, principal model.Principal) bool {
	if principal.Kind != "user" {
		writeError(w, r, apperrors.ErrForbidden)
		return false
	}
	return true
}

func principalOwnerID(principal model.Principal) string {
	if principal.OwnerID != "" {
		return principal.OwnerID
	}
	return principal.ID
}

func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		requestID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if requestID == "" || len(requestID) > 80 {
			generated, err := security.NewID("req")
			if err == nil {
				requestID = generated
			}
		}
		r.Header.Set("X-Request-ID", requestID)
		w.Header().Set("X-Request-ID", requestID)
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		s.logger.Info("http request", "method", r.Method, "path", r.URL.Path, "status", recorder.status, "duration", time.Since(started), "request_id", requestID)
	})
}

func (s *Server) localRequestGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackRequestHost(r.Host) && !s.configuredOAuthCallbackRequest(r) && !s.allowedRequestHost(r.Host) {
			writeError(w, r, apperrors.New(403, "INVALID_HOST", "This service only accepts loopback requests."))
			return
		}

		sensitive := r.URL.Path == "/session-config.js" ||
			strings.HasPrefix(r.URL.Path, "/api/") ||
			r.URL.Path == "/mcp" ||
			strings.HasPrefix(r.URL.Path, "/mcp/")
		if sensitive {
			origin := r.Header.Get("Origin")
			originAllowed := origin == "" || s.allowedOrigins[origin] || sameHTTPOrigin(origin, r.Host)
			crossSiteScript := origin == "" && r.Header.Get("Sec-Fetch-Site") == "cross-site"
			if !originAllowed || crossSiteScript {
				writeError(w, r, apperrors.New(403, "CROSS_SITE_REQUEST", "Cross-site browser requests are not allowed."))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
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

func loopbackRequestHost(hostport string) bool {
	host := strings.TrimSpace(hostport)
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func sameHTTPOrigin(origin, requestHost string) bool {
	parsed, err := url.Parse(origin)
	return err == nil &&
		(parsed.Scheme == "http" || parsed.Scheme == "https") &&
		parsed.User == nil &&
		strings.EqualFold(parsed.Host, requestHost)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error("request panic", "error", recovered)
				writeError(w, r, apperrors.New(500, "INTERNAL_ERROR", "The request could not be completed."))
			}
		}()
		origin := r.Header.Get("Origin")
		if origin != "" && s.allowedOrigins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-OpenMailX-Session, X-OpenMailX-User-Session, Last-Event-ID")
			w.Header().Set("Access-Control-Expose-Headers", "X-OpenMailX-Pin-Unlocked-Until, X-Request-ID")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			if origin == "" || !s.allowedOrigins[origin] {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	return readJSONLimit(w, r, target, 10<<20)
}

func readJSONLimit(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, r, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": "Malformed JSON request."}))
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, r, apperrors.ErrInvalid)
		return false
	}
	return true
}

func writeResult(w http.ResponseWriter, value any, err error) {
	if err != nil {
		writeError(w, nil, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func writeList[T any](w http.ResponseWriter, values []T, err error) {
	if err != nil {
		writeError(w, nil, err)
		return
	}
	if values == nil {
		values = []T{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": values})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	appErr, ok := apperrors.As(err)
	if !ok {
		appErr = apperrors.New(500, "INTERNAL_ERROR", "The request could not be completed.")
	}
	requestID := ""
	if r != nil {
		requestID = r.Header.Get("X-Request-ID")
	}
	if requestID == "" {
		requestID = w.Header().Get("X-Request-ID")
	}
	writeJSON(w, appErr.Status, map[string]any{
		"error": map[string]any{
			"code":      appErr.Code,
			"message":   appErr.Message,
			"details":   appErr.Details,
			"requestId": requestID,
		},
	})
}

func parsePositive(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func NewSessionToken() (string, error) {
	token, _, _, err := security.NewToken("omx_session")
	return token, err
}
