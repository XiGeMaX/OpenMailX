package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
)

const (
	spamFilterSettingKey = "mail.spam_filter"
	maxSpamRules         = 100
	maxSenderRuleLength  = 254
	maxKeywordLength     = 128
)

type SpamFilterSettings struct {
	Enabled         bool     `json:"enabled"`
	BlockedSenders  []string `json:"blockedSenders"`
	BlockedKeywords []string `json:"blockedKeywords"`
	AllowedSenders  []string `json:"allowedSenders"`
}

func defaultSpamFilterSettings() SpamFilterSettings {
	return SpamFilterSettings{
		Enabled:         true,
		BlockedSenders:  []string{},
		BlockedKeywords: []string{},
		AllowedSenders:  []string{},
	}
}

func (s *Service) GetSpamFilter(ctx context.Context, principal model.Principal) (SpamFilterSettings, error) {
	if err := s.require(principal, "mail.read"); err != nil {
		return SpamFilterSettings{}, err
	}
	return s.loadSpamFilter(ctx, ownerID(principal)), nil
}

func (s *Service) UpdateSpamFilter(
	ctx context.Context,
	principal model.Principal,
	input SpamFilterSettings,
) (SpamFilterSettings, error) {
	if err := s.require(principal, "mail.write"); err != nil {
		return SpamFilterSettings{}, err
	}
	settings, err := normalizeSpamFilterSettings(input)
	if err != nil {
		return SpamFilterSettings{}, err
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		return SpamFilterSettings{}, fmt.Errorf("encoding spam filter: %w", err)
	}
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO settings(owner_user_id, key, value) VALUES (?, ?, ?)
		ON CONFLICT(owner_user_id, key) DO UPDATE SET value = excluded.value`,
		ownerID(principal), spamFilterSettingKey, string(encoded)); err != nil {
		return SpamFilterSettings{}, fmt.Errorf("saving spam filter: %w", err)
	}
	s.audit(ctx, principal, "mail.spam_filter.update", "setting", spamFilterSettingKey, "succeeded", "")
	s.publish(principal, "setting.updated", model.Setting{Key: spamFilterSettingKey, Value: string(encoded)})
	return settings, nil
}

func normalizeSpamFilterSettings(input SpamFilterSettings) (SpamFilterSettings, error) {
	blockedSenders, err := normalizeSenderRules(input.BlockedSenders, "blockedSenders")
	if err != nil {
		return SpamFilterSettings{}, err
	}
	allowedSenders, err := normalizeSenderRules(input.AllowedSenders, "allowedSenders")
	if err != nil {
		return SpamFilterSettings{}, err
	}
	keywords, err := normalizeKeywordRules(input.BlockedKeywords)
	if err != nil {
		return SpamFilterSettings{}, err
	}
	return SpamFilterSettings{
		Enabled:         input.Enabled,
		BlockedSenders:  blockedSenders,
		BlockedKeywords: keywords,
		AllowedSenders:  allowedSenders,
	}, nil
}

func normalizeSenderRules(values []string, field string) ([]string, error) {
	if len(values) > maxSpamRules {
		return nil, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": field})
	}
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		rule := strings.ToLower(strings.TrimSpace(value))
		if rule == "" {
			continue
		}
		if len(rule) > maxSenderRuleLength || !validSenderRule(rule) {
			return nil, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": field})
		}
		if seen[rule] {
			continue
		}
		seen[rule] = true
		result = append(result, rule)
	}
	return result, nil
}

func validSenderRule(rule string) bool {
	if strings.HasPrefix(rule, "@") {
		domain := strings.TrimPrefix(rule, "@")
		return domain != "" && !strings.ContainsAny(domain, "@<> \t\r\n")
	}
	if strings.ContainsAny(rule, "<> \t\r\n") {
		return false
	}
	parsed, err := netmail.ParseAddress(rule)
	return err == nil && strings.EqualFold(parsed.Address, rule)
}

func normalizeKeywordRules(values []string) ([]string, error) {
	if len(values) > maxSpamRules {
		return nil, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "blockedKeywords"})
	}
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		rule := strings.TrimSpace(value)
		if rule == "" {
			continue
		}
		if len(rule) > maxKeywordLength {
			return nil, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "blockedKeywords"})
		}
		key := strings.ToLower(rule)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, rule)
	}
	return result, nil
}

func (s *Service) loadSpamFilter(ctx context.Context, ownerUserID string) SpamFilterSettings {
	var raw string
	err := s.store.DB().QueryRowContext(ctx, "SELECT value FROM settings WHERE owner_user_id = ? AND key = ?",
		ownerUserID, spamFilterSettingKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultSpamFilterSettings()
	}
	if err != nil {
		return defaultSpamFilterSettings()
	}
	var settings SpamFilterSettings
	if json.Unmarshal([]byte(raw), &settings) != nil {
		return defaultSpamFilterSettings()
	}
	normalized, normalizeErr := normalizeSpamFilterSettings(settings)
	if normalizeErr != nil {
		return defaultSpamFilterSettings()
	}
	return normalized
}

func (s *Service) spamDestinationFolder(
	ctx context.Context,
	accountID string,
	source localMailFolder,
	message mailclient.ParsedMessage,
) string {
	return s.loadSpamRouting(ctx, accountID).destination(source, message)
}

type spamRouting struct {
	settings     SpamFilterSettings
	junkFolderID string
}

func (s *Service) loadSpamRouting(ctx context.Context, accountID string) spamRouting {
	var ownerUserID string
	if err := s.store.DB().QueryRowContext(ctx, "SELECT owner_user_id FROM accounts WHERE id = ?", accountID).Scan(&ownerUserID); err != nil {
		return spamRouting{settings: defaultSpamFilterSettings()}
	}
	settings := s.loadSpamFilter(ctx, ownerUserID)
	routing := spamRouting{settings: settings}
	if !settings.Enabled {
		return routing
	}
	_ = s.store.DB().QueryRowContext(ctx, "SELECT id FROM folders WHERE account_id = ? AND role = 'junk'", accountID).Scan(&routing.junkFolderID)
	return routing
}

func (routing spamRouting) destination(source localMailFolder, message mailclient.ParsedMessage) string {
	if source.Role != "inbox" || routing.junkFolderID == "" || !spamFilterMatches(routing.settings, message) {
		return source.ID
	}
	return routing.junkFolderID
}

func spamFilterMatches(settings SpamFilterSettings, message mailclient.ParsedMessage) bool {
	if !settings.Enabled {
		return false
	}
	address := strings.ToLower(strings.TrimSpace(message.From.Address))
	if senderRuleMatches(address, settings.AllowedSenders) {
		return false
	}
	if senderRuleMatches(address, settings.BlockedSenders) {
		return true
	}
	haystack := strings.ToLower(message.Subject + "\n" + message.Body)
	for _, keyword := range settings.BlockedKeywords {
		keyword = strings.ToLower(strings.TrimSpace(keyword))
		if keyword != "" && strings.Contains(haystack, keyword) {
			return true
		}
	}
	return false
}

func senderRuleMatches(address string, rules []string) bool {
	if address == "" {
		return false
	}
	for _, rawRule := range rules {
		rule := strings.ToLower(strings.TrimSpace(rawRule))
		if strings.HasPrefix(rule, "@") {
			if strings.HasSuffix(address, rule) {
				return true
			}
			continue
		}
		if address == rule {
			return true
		}
	}
	return false
}
