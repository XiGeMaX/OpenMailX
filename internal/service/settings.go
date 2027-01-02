package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

var settingKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,63}$`)

const (
	settingMailContentPolicy = "mail.content_policy"
	settingLogoLockGesture   = "security.logo_lock_gesture"
	settingAppearanceSync    = "appearance.sync"
	defaultMailSyncMinutes   = 2
	minMailSyncMinutes       = 1
	maxMailSyncMinutes       = 1440
)

func (s *Service) ListSettings(ctx context.Context, principal model.Principal) ([]model.Setting, error) {
	if err := s.require(principal, "settings.read"); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, "SELECT key, value FROM settings WHERE owner_user_id = ? ORDER BY key", ownerID(principal))
	if err != nil {
		return nil, fmt.Errorf("listing settings: %w", err)
	}
	defer rows.Close()
	result := make([]model.Setting, 0)
	for rows.Next() {
		var setting model.Setting
		if err := rows.Scan(&setting.Key, &setting.Value); err != nil {
			return nil, fmt.Errorf("scanning setting: %w", err)
		}
		result = append(result, setting)
	}
	return result, rows.Err()
}

func (s *Service) UpdateSetting(ctx context.Context, principal model.Principal, key, value string) (model.Setting, error) {
	if err := s.require(principal, "settings.write"); err != nil {
		return model.Setting{}, err
	}
	key = strings.TrimSpace(key)
	if !settingKeyPattern.MatchString(key) {
		return model.Setting{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "key"})
	}
	if len(value) > 16<<10 {
		return model.Setting{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "value"})
	}
	if err := validateSettingValue(key, value); err != nil {
		return model.Setting{}, err
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.Setting{}, fmt.Errorf("starting setting update: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings(owner_user_id, key, value) VALUES (?, ?, ?)
		ON CONFLICT(owner_user_id, key) DO UPDATE SET value = excluded.value`, ownerID(principal), key, value); err != nil {
		return model.Setting{}, fmt.Errorf("updating setting: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return model.Setting{}, fmt.Errorf("committing setting update: %w", err)
	}
	s.audit(ctx, principal, "setting.update", "setting", key, "succeeded", "")
	s.publish(principal, "setting.updated", model.Setting{Key: key, Value: value})
	return model.Setting{Key: key, Value: value}, nil
}

func validateSettingValue(key, value string) error {
	switch key {
	case settingMailContentPolicy:
		switch value {
		case "allow_all", "limit_trackers", "block_remote":
			return nil
		default:
			return invalidField("value", "Choose a supported remote content policy.")
		}
	case settingLogoLockGesture:
		switch value {
		case "enabled", "disabled":
			return nil
		default:
			return invalidField("value", "Choose whether the logo lock gesture is enabled.")
		}
	case settingAppearanceSync:
		switch value {
		case "enabled", "disabled":
			return nil
		default:
			return invalidField("value", "Choose whether appearance settings are synced.")
		}
	default:
		return nil
	}
}

func (s *Service) mailSyncIntervalForAccount(ctx context.Context, accountID string) time.Duration {
	var accountMinutes int
	err := s.store.DB().QueryRowContext(ctx, `SELECT COALESCE(sync_interval_minutes, 0)
		FROM account_connections WHERE account_id = ?`, accountID).Scan(&accountMinutes)
	if err == nil && accountMinutes >= minMailSyncMinutes && accountMinutes <= maxMailSyncMinutes {
		return time.Duration(accountMinutes) * time.Minute
	}
	return time.Duration(defaultMailSyncMinutes) * time.Minute
}
