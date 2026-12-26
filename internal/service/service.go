package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/maildiscovery"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
	"github.com/openmailx/openmailx/internal/store"
)

type Service struct {
	store              *store.Store
	events             *EventBus
	clock              func() time.Time
	mailBackend        MailTransport
	mailDiscovery      *maildiscovery.Manager
	mailOAuth          *mailoauth.Manager
	oauthMu            sync.Mutex
	oauthRefreshMu     sync.Mutex
	oauthFlows         map[string]*mailOAuthFlow
	oauthPollerMu      sync.Mutex
	oauthPollerContext context.Context
	oauthPollerCancel  context.CancelFunc
	oauthFlowCancels   map[string]context.CancelFunc
	oauthPollerWait    sync.WaitGroup
	oauthPollerClosed  bool
	registerMu         sync.Mutex
	pinMu              sync.Mutex
	workerMu           sync.Mutex
	workerCancel       context.CancelFunc
	workerWait         sync.WaitGroup
	workerStarted      bool
	workerClosed       bool
	watchMu            sync.Mutex
	watchers           map[string]context.CancelFunc
	syncRequests       chan string
	progressSignal     chan struct{}
	notificationSignal chan struct{}
	calendarSyncMu     sync.Mutex
	translationHTTP    *http.Client
	translationURLs    translationProviderEndpoints
	externalHTTP       *http.Client
	externalURLs       externalDataEndpoints
}

// MailTransport is the remote mail protocol boundary used by the service.
// *mailclient.Backend is the production implementation; keeping the boundary
// explicit lets OAuth and account flows be exercised without real mail hosts.
type MailTransport interface {
	Verify(ctx context.Context, config mailclient.Config, credentials mailclient.Credentials) error
	VerifyPOP3(ctx context.Context, config mailclient.Config, credentials mailclient.Credentials) error
	OpenPOP3(ctx context.Context, endpoint mailclient.Endpoint, credentials mailclient.Credentials) (*mailclient.POP3Session, error)
	ListFolders(ctx context.Context, endpoint mailclient.Endpoint, credentials mailclient.Credentials) ([]mailclient.RemoteFolder, error)
	FetchFolderBatches(
		ctx context.Context,
		endpoint mailclient.Endpoint,
		credentials mailclient.Credentials,
		remoteName string,
		cursor mailclient.FolderCursor,
		since time.Time,
		limit int,
		onBatch func(mailclient.FolderSnapshot, []mailclient.RemoteMessage) error,
	) (mailclient.FolderSnapshot, error)
	WaitForMail(ctx context.Context, endpoint mailclient.Endpoint, credentials mailclient.Credentials, remoteName string) (bool, error)
	SetFlag(
		ctx context.Context,
		endpoint mailclient.Endpoint,
		credentials mailclient.Credentials,
		remoteName string,
		uidValidity uint32,
		uid uint32,
		flag string,
		enabled bool,
	) error
	Move(
		ctx context.Context,
		endpoint mailclient.Endpoint,
		credentials mailclient.Credentials,
		remoteName string,
		uidValidity uint32,
		uid uint32,
		destination string,
		messageID string,
	) (mailclient.MoveResult, error)
	Delete(
		ctx context.Context,
		endpoint mailclient.Endpoint,
		credentials mailclient.Credentials,
		remoteName string,
		uidValidity uint32,
		uid uint32,
	) error
	Append(
		ctx context.Context,
		endpoint mailclient.Endpoint,
		credentials mailclient.Credentials,
		remoteName string,
		message []byte,
		date time.Time,
	) error
	Send(
		ctx context.Context,
		endpoint mailclient.Endpoint,
		credentials mailclient.Credentials,
		from string,
		recipients []string,
		message []byte,
	) (mailclient.SendResult, error)
}

// Options configures a Service. Zero values select production defaults.
type Options struct {
	OAuth         mailoauth.Config
	MailTransport MailTransport
}

func New(store *store.Store) *Service {
	return NewWithOAuth(store, mailoauth.Config{})
}

func NewWithOAuth(store *store.Store, oauthConfig mailoauth.Config) *Service {
	return NewWithOptions(store, Options{OAuth: oauthConfig})
}

func NewWithOptions(store *store.Store, options Options) *Service {
	oauthPollerContext, oauthPollerCancel := context.WithCancel(context.Background())
	transport := options.MailTransport
	if transport == nil {
		transport = mailclient.NewBackend()
	}
	return &Service{
		store:              store,
		events:             NewEventBus(),
		clock:              func() time.Time { return time.Now().UTC() },
		mailBackend:        transport,
		mailDiscovery:      maildiscovery.New(maildiscovery.Options{}),
		mailOAuth:          mailoauth.New(options.OAuth),
		oauthFlows:         make(map[string]*mailOAuthFlow),
		oauthPollerContext: oauthPollerContext,
		oauthPollerCancel:  oauthPollerCancel,
		oauthFlowCancels:   make(map[string]context.CancelFunc),
		watchers:           make(map[string]context.CancelFunc),
		syncRequests:       make(chan string, 16),
		progressSignal:     make(chan struct{}, 1),
		notificationSignal: make(chan struct{}, 1),
		translationHTTP:    &http.Client{},
		translationURLs:    defaultTranslationProviderEndpoints(),
		externalHTTP:       &http.Client{Timeout: 30 * time.Second},
		externalURLs:       defaultExternalDataEndpoints(),
	}
}

func (s *Service) Close() error {
	return s.CloseContext(context.Background())
}

func (s *Service) CloseContext(ctx context.Context) error {
	s.oauthPollerMu.Lock()
	s.oauthPollerClosed = true
	oauthPollerCancel := s.oauthPollerCancel
	s.oauthPollerMu.Unlock()
	if oauthPollerCancel != nil {
		oauthPollerCancel()
	}

	s.workerMu.Lock()
	s.workerClosed = true
	cancel := s.workerCancel
	started := s.workerStarted
	s.workerMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if started {
		stopped := make(chan struct{})
		go func() {
			s.workerWait.Wait()
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-ctx.Done():
			return fmt.Errorf("waiting for background workers: %w", ctx.Err())
		}
	}
	oauthPollersStopped := make(chan struct{})
	go func() {
		s.oauthPollerWait.Wait()
		close(oauthPollersStopped)
	}()
	select {
	case <-oauthPollersStopped:
	case <-ctx.Done():
		return fmt.Errorf("waiting for OAuth pollers: %w", ctx.Err())
	}
	return s.store.Close()
}

func (s *Service) StartBackground() {
	s.workerMu.Lock()
	if s.workerStarted || s.workerClosed {
		s.workerMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.workerCancel = cancel
	s.workerStarted = true
	s.workerWait.Add(3)
	s.workerMu.Unlock()
	go func() {
		defer s.workerWait.Done()
		s.runMailWorker(ctx)
	}()
	go func() {
		defer s.workerWait.Done()
		s.runNotificationWorker(ctx)
	}()
	go func() {
		defer s.workerWait.Done()
		s.runCalendarSubscriptionWorker(ctx)
	}()
}

func (s *Service) Events() *EventBus {
	return s.events
}

func (s *Service) UserPrincipal() model.Principal {
	return model.Principal{
		Kind: "user", ID: "local-user", OwnerID: "local-user",
		Role: model.RoleAdmin, Now: s.clock,
	}
}

func (s *Service) require(principal model.Principal, scope string) error {
	if !principal.Can(scope) {
		return apperrors.ErrForbidden
	}
	return nil
}

func (s *Service) requireAdmin(principal model.Principal) error {
	if !principal.IsAdmin() {
		return apperrors.ErrForbidden
	}
	return nil
}

func ownerID(principal model.Principal) string {
	if principal.OwnerID != "" {
		return principal.OwnerID
	}
	if principal.Kind == "user" {
		return principal.ID
	}
	return ""
}

func (s *Service) requireAccount(ctx context.Context, principal model.Principal, accountID string) error {
	if !principal.CanAccount(accountID) {
		return apperrors.ErrForbidden
	}
	var exists int
	if err := s.store.DB().QueryRowContext(ctx, "SELECT 1 FROM accounts WHERE id = ? AND owner_user_id = ?", accountID, ownerID(principal)).Scan(&exists); err != nil {
		return apperrors.ErrNotFound
	}
	return nil
}

func encodeJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func decodeJSON[T any](value string) T {
	var result T
	_ = json.Unmarshal([]byte(value), &result)
	return result
}

func unixTime(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, value)
	return parsed
}

func formatTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func scopeSet(principal model.Principal, scope string) error {
	if principal.Kind == "user" || principal.Can(scope) {
		return nil
	}
	return apperrors.ErrForbidden
}

func mcpScopes(tier string) map[string]bool {
	read := []string{"mail.read", "calendar.read", "contacts.read", "tasks.read"}
	create := []string{"mail.create", "calendar.create", "contacts.create", "tasks.create"}
	complete := []string{
		"mail.write", "mail.send", "calendar.write", "calendar.invite",
		"contacts.write", "tasks.write", "settings.write",
		"settings.read", "audit.read", "governance.write",
	}
	scopes := make(map[string]bool)
	for _, scope := range read {
		scopes[scope] = true
	}
	if tier == model.TierAdvanced || tier == model.TierComplete {
		for _, scope := range create {
			scopes[scope] = true
		}
	}
	if tier == model.TierComplete {
		for _, scope := range complete {
			scopes[scope] = true
		}
	}
	return scopes
}

func automationScopeAllowed(scope string) bool {
	switch scope {
	case "mail.read", "mail.create", "mail.write", "mail.send",
		"calendar.read", "calendar.create", "calendar.write", "calendar.invite",
		"contacts.read", "contacts.create", "contacts.write",
		"tasks.read", "tasks.create", "tasks.write",
		"settings.read", "settings.write", "audit.read", "governance.write":
		return true
	default:
		return false
	}
}

func (s *Service) audit(ctx context.Context, principal model.Principal, action, targetType, targetID, outcome, requestID string) {
	id, err := security.NewID("aud")
	if err != nil {
		return
	}
	_, _ = s.store.DB().ExecContext(ctx,
		"INSERT INTO audit_events(id, owner_user_id, actor, action, target_type, target_id, outcome, request_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		id, ownerID(principal), principal.Kind+":"+principal.ID, action, targetType, targetID, outcome, requestID, formatTime(s.clock()),
	)
}

func validateID(value, field string) error {
	if strings.TrimSpace(value) == "" {
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": field})
	}
	return nil
}

func (s *Service) Bootstrap(ctx context.Context, principal model.Principal) (model.Bootstrap, error) {
	var result model.Bootstrap
	owner := ownerID(principal)
	if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM accounts WHERE owner_user_id = ?", owner).Scan(&result.Accounts); err != nil {
		return result, fmt.Errorf("counting accounts: %w", err)
	}
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM threads t
		JOIN accounts a ON a.id = t.account_id WHERE a.owner_user_id = ?`, owner).Scan(&result.Threads); err != nil {
		return result, fmt.Errorf("counting threads: %w", err)
	}
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COALESCE(SUM(t.unread_count), 0) FROM threads t
		JOIN accounts a ON a.id = t.account_id WHERE a.owner_user_id = ?`, owner).Scan(&result.Unread); err != nil {
		return result, fmt.Errorf("counting unread messages: %w", err)
	}
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM events e
		JOIN accounts a ON a.id = e.account_id WHERE a.owner_user_id = ? AND e.ends_at >= ?`, owner, formatTime(s.clock())).Scan(&result.UpcomingEvents); err != nil {
		return result, fmt.Errorf("counting events: %w", err)
	}
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks t
		JOIN accounts a ON a.id = t.account_id WHERE a.owner_user_id = ? AND t.is_completed = 0`, owner).Scan(&result.OpenTasks); err != nil {
		return result, fmt.Errorf("counting tasks: %w", err)
	}
	result.IsEmpty = result.Accounts == 0
	return result, nil
}

func (s *Service) publish(principal model.Principal, kind string, data any) {
	if owner := ownerID(principal); owner != "" {
		s.events.Publish(owner, kind, data)
	}
}

func (s *Service) publishForAccount(ctx context.Context, accountID, kind string, data any) {
	var owner string
	if err := s.store.DB().QueryRowContext(ctx, "SELECT owner_user_id FROM accounts WHERE id = ?", accountID).Scan(&owner); err == nil {
		s.events.Publish(owner, kind, data)
	}
}
