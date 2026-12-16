package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
	"github.com/openmailx/openmailx/internal/store"
)

type Service struct {
	store          *store.Store
	events         *EventBus
	clock          func() time.Time
	mailBackend    *mailclient.Backend
	workerMu       sync.Mutex
	workerCancel   context.CancelFunc
	workerWait     sync.WaitGroup
	workerStarted  bool
	workerClosed   bool
	syncRequests   chan string
	progressSignal chan struct{}
}

func New(store *store.Store) *Service {
	return &Service{
		store:          store,
		events:         NewEventBus(),
		clock:          func() time.Time { return time.Now().UTC() },
		mailBackend:    mailclient.NewBackend(),
		syncRequests:   make(chan string, 16),
		progressSignal: make(chan struct{}, 1),
	}
}

func (s *Service) Close() error {
	s.workerMu.Lock()
	s.workerClosed = true
	cancel := s.workerCancel
	started := s.workerStarted
	s.workerMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if started {
		s.workerWait.Wait()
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
	s.workerWait.Add(1)
	s.workerMu.Unlock()
	go func() {
		defer s.workerWait.Done()
		s.runMailWorker(ctx)
	}()
}

func (s *Service) Events() *EventBus {
	return s.events
}

func (s *Service) UserPrincipal() model.Principal {
	return model.Principal{Kind: "user", ID: "local-user", Now: s.clock}
}

func (s *Service) require(principal model.Principal, scope string) error {
	if !principal.Can(scope) {
		return apperrors.ErrForbidden
	}
	return nil
}

func (s *Service) requireAccount(ctx context.Context, principal model.Principal, accountID string) error {
	if !principal.CanAccount(accountID) {
		return apperrors.ErrForbidden
	}
	var exists int
	if err := s.store.DB().QueryRowContext(ctx, "SELECT 1 FROM accounts WHERE id = ?", accountID).Scan(&exists); err != nil {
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
		"contacts.write", "tasks.write", "settings.write", "backup.write",
		"settings.read", "backup.read", "audit.read", "governance.write",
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

func (s *Service) audit(ctx context.Context, principal model.Principal, action, targetType, targetID, outcome, requestID string) {
	id, err := security.NewID("aud")
	if err != nil {
		return
	}
	_, _ = s.store.DB().ExecContext(ctx,
		"INSERT INTO audit_events(id, actor, action, target_type, target_id, outcome, request_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		id, principal.Kind+":"+principal.ID, action, targetType, targetID, outcome, requestID, formatTime(s.clock()),
	)
}

func validateID(value, field string) error {
	if strings.TrimSpace(value) == "" {
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": field})
	}
	return nil
}

func (s *Service) Bootstrap(ctx context.Context) (model.Bootstrap, error) {
	var result model.Bootstrap
	if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM accounts").Scan(&result.Accounts); err != nil {
		return result, fmt.Errorf("counting accounts: %w", err)
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM threads").Scan(&result.Threads); err != nil {
		return result, fmt.Errorf("counting threads: %w", err)
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT COALESCE(SUM(unread_count), 0) FROM threads").Scan(&result.Unread); err != nil {
		return result, fmt.Errorf("counting unread messages: %w", err)
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE ends_at >= ?", formatTime(s.clock())).Scan(&result.UpcomingEvents); err != nil {
		return result, fmt.Errorf("counting events: %w", err)
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE is_completed = 0").Scan(&result.OpenTasks); err != nil {
		return result, fmt.Errorf("counting tasks: %w", err)
	}
	result.IsEmpty = result.Accounts == 0
	return result, nil
}
