package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

const (
	deleteBehaviorAsk    = "ask"
	deleteBehaviorLocal  = "local"
	deleteBehaviorServer = "server"
)

// AccountSettingsInput carries per-account sync and delete preferences.
// Omitted fields keep their stored value.
type AccountSettingsInput struct {
	SyncIntervalMinutes *int    `json:"syncIntervalMinutes"`
	SyncMessageLimit    *int    `json:"syncMessageLimit"`
	DeleteBehavior      *string `json:"deleteBehavior"`
}

func normalizeDeleteBehavior(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case deleteBehaviorLocal:
		return deleteBehaviorLocal
	case deleteBehaviorServer:
		return deleteBehaviorServer
	default:
		return deleteBehaviorAsk
	}
}

// UpdateAccountSettings changes the sync interval, sync message limit, and
// delete behavior of a single mailbox without re-verifying its connection.
func (s *Service) UpdateAccountSettings(
	ctx context.Context,
	principal model.Principal,
	accountID string,
	input AccountSettingsInput,
) (model.AccountConnection, error) {
	if principal.Kind != "user" {
		return model.AccountConnection{}, apperrors.ErrForbidden
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return model.AccountConnection{}, err
	}
	connection, err := s.accountConnection(ctx, accountID)
	if err != nil {
		return model.AccountConnection{}, err
	}
	interval := firstPositive(connection.SyncIntervalMinutes, defaultMailSyncMinutes)
	limit := firstPositive(connection.SyncMessageLimit, defaultMessagesPerRun)
	behavior := normalizeDeleteBehavior(connection.DeleteBehavior)
	if input.SyncIntervalMinutes != nil {
		interval = *input.SyncIntervalMinutes
	}
	if input.SyncMessageLimit != nil {
		limit = *input.SyncMessageLimit
	}
	if input.DeleteBehavior != nil {
		behavior = strings.ToLower(strings.TrimSpace(*input.DeleteBehavior))
	}
	if interval < minMailSyncMinutes || interval > maxMailSyncMinutes {
		return model.AccountConnection{}, invalidField("syncIntervalMinutes", "Use 1 to 1440 minutes for the sync interval.")
	}
	if limit < minMessagesPerRun || limit > maxMessagesPerRun {
		return model.AccountConnection{}, invalidField("syncMessageLimit", "Use 10 to 5000 messages for each sync.")
	}
	if behavior != deleteBehaviorAsk && behavior != deleteBehaviorLocal && behavior != deleteBehaviorServer {
		return model.AccountConnection{}, invalidField("deleteBehavior", "Choose whether deleting mail asks, stays local, or also removes it from the server.")
	}
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx, `UPDATE account_connections SET
		sync_interval_minutes = ?, sync_message_limit = ?, delete_behavior = ?,
		next_sync_at = CASE WHEN enabled = 1 THEN ? ELSE next_sync_at END, updated_at = ?
		WHERE account_id = ?`,
		interval, limit, behavior, formatTime(now.Add(time.Duration(interval)*time.Minute)), formatTime(now), accountID,
	); err != nil {
		return model.AccountConnection{}, fmt.Errorf("updating account settings: %w", err)
	}
	updated, err := s.accountConnection(ctx, accountID)
	if err != nil {
		return model.AccountConnection{}, err
	}
	s.audit(ctx, principal, "account.settings.update", "account", accountID, "succeeded", "")
	s.publish(principal, "account.updated", map[string]string{"accountId": accountID})
	s.signalWorker()
	return updated, nil
}
