package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

const (
	notificationTypeWebhook   = "webhook"
	notificationTypeNtfy      = "ntfy"
	notificationTypeBark      = "bark"
	notificationTypeTelegram  = "telegram"
	notificationTypeDiscord   = "discord"
	notificationTypeSlack     = "slack"
	notificationTypeFeishu    = "feishu"
	notificationTypeDingTalk  = "dingtalk"
	maxNotificationAttempts   = 4
	notificationRetentionDays = 30
)

type NotificationChannelInput struct {
	Name      string `json:"name,omitempty"`
	Type      string `json:"type,omitempty"`
	URL       string `json:"url,omitempty"`
	ServerURL string `json:"serverUrl,omitempty"`
	Target    string `json:"target,omitempty"`
	Group     string `json:"group,omitempty"`
	Token     string `json:"token,omitempty"`
	Secret    string `json:"secret,omitempty"`
	Enabled   *bool  `json:"enabled,omitempty"`
}

type notificationConfig struct {
	URL       string `json:"url,omitempty"`
	ServerURL string `json:"serverUrl,omitempty"`
	Target    string `json:"target,omitempty"`
	Group     string `json:"group,omitempty"`
	Token     string `json:"token,omitempty"`
	Secret    string `json:"secret,omitempty"`
}

// MailReceivedPayload is the shared description of one newly delivered,
// unread mail message. External notification channels (webhook, ntfy, ...)
// and native desktop notification centres consume the same value so the
// heading, body text and account facts cannot drift between alert surfaces.
type MailReceivedPayload struct {
	Event      string    `json:"event"`
	OccurredAt time.Time `json:"occurredAt"`
	AccountID  string    `json:"accountId"`
	Account    string    `json:"account"`
	Email      string    `json:"email"`
	ThreadID   string    `json:"threadId"`
	MessageID  string    `json:"messageId"`
	From       string    `json:"from"`
	FromName   string    `json:"fromName,omitempty"`
	Subject    string    `json:"subject"`
	Preview    string    `json:"preview"`
}

// NotificationTitle is the heading every new-mail alert uses. Sender names
// win over raw addresses, and the wording falls back to a neutral title when
// the message does not name a sender.
func (p MailReceivedPayload) NotificationTitle() string {
	if p.FromName != "" || p.From != "" {
		sender := p.FromName
		if sender == "" {
			sender = p.From
		}
		return "New mail from " + sender
	}
	return "New mail"
}

// NotificationText is the body every new-mail alert uses: the subject and,
// when available, the preview line.
func (p MailReceivedPayload) NotificationText() string {
	text := p.Subject
	if p.Preview != "" {
		text += "\n" + p.Preview
	}
	return text
}

func (s *Service) ListNotificationChannels(ctx context.Context, principal model.Principal) ([]model.NotificationChannel, error) {
	if principal.Kind != "user" {
		return nil, apperrors.ErrForbidden
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, name, type, enabled, config_cipher, created_at, updated_at
		FROM notification_channels WHERE owner_user_id = ? ORDER BY created_at`, ownerID(principal))
	if err != nil {
		return nil, fmt.Errorf("listing notification channels: %w", err)
	}
	defer rows.Close()
	channels := make([]model.NotificationChannel, 0)
	for rows.Next() {
		channel, scanErr := scanNotificationChannel(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if config, configErr := s.openNotificationConfig(ctx, ownerID(principal), channel.ID); configErr == nil {
			populateNotificationChannel(&channel, config)
		}
		channels = append(channels, channel)
	}
	return channels, rows.Err()
}

func (s *Service) CreateNotificationChannel(ctx context.Context, principal model.Principal, input NotificationChannelInput) (model.NotificationChannel, error) {
	if principal.Kind != "user" {
		return model.NotificationChannel{}, apperrors.ErrForbidden
	}
	channelType := normalizeNotificationType(input.Type)
	config, err := normalizeNotificationConfig(channelType, notificationConfig{
		URL: input.URL, ServerURL: input.ServerURL, Target: input.Target,
		Group: input.Group, Token: input.Token, Secret: input.Secret,
	})
	if err != nil {
		return model.NotificationChannel{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 120 {
		return model.NotificationChannel{}, invalidField("name", "Enter a channel name.")
	}
	id, err := security.NewID("ntc")
	if err != nil {
		return model.NotificationChannel{}, err
	}
	sealed, err := s.store.SealSecret(mustNotificationJSON(config))
	if err != nil {
		return model.NotificationChannel{}, fmt.Errorf("sealing notification channel: %w", err)
	}
	now := s.clock()
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO notification_channels(
		id, owner_user_id, name, type, enabled, config_cipher, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, ownerID(principal), name, channelType, boolInt(enabled), sealed, formatTime(now), formatTime(now)); err != nil {
		return model.NotificationChannel{}, fmt.Errorf("creating notification channel: %w", err)
	}
	s.audit(ctx, principal, "notification.channel.create", "notification_channel", id, "succeeded", "")
	channel, err := s.notificationChannel(ctx, ownerID(principal), id)
	if err != nil {
		return model.NotificationChannel{}, err
	}
	s.publish(principal, "notification.channels", map[string]string{"channelId": id})
	return channel, nil
}

func (s *Service) UpdateNotificationChannel(ctx context.Context, principal model.Principal, channelID string, input NotificationChannelInput) (model.NotificationChannel, error) {
	if principal.Kind != "user" {
		return model.NotificationChannel{}, apperrors.ErrForbidden
	}
	existing, err := s.notificationChannel(ctx, ownerID(principal), strings.TrimSpace(channelID))
	if err != nil {
		return model.NotificationChannel{}, err
	}
	config, err := s.openNotificationConfig(ctx, ownerID(principal), existing.ID)
	if err != nil {
		return model.NotificationChannel{}, err
	}
	hasFields := strings.TrimSpace(input.Name) != "" || strings.TrimSpace(input.Type) != "" ||
		input.URL != "" || input.ServerURL != "" || input.Target != "" || input.Group != "" ||
		input.Token != "" || input.Secret != ""
	name, channelType := existing.Name, existing.Type
	if !hasFields {
		if input.Enabled == nil {
			return existing, nil
		}
	} else {
		name = strings.TrimSpace(input.Name)
		if name == "" || len(name) > 120 {
			return model.NotificationChannel{}, invalidField("name", "Enter a channel name.")
		}
		channelType = normalizeNotificationType(firstNonEmpty(input.Type, existing.Type))
		if channelType != existing.Type {
			config = notificationConfig{}
		} else {
			if input.URL == "" {
				input.URL = config.URL
			}
			if input.ServerURL == "" {
				input.ServerURL = config.ServerURL
			}
			if input.Target == "" {
				input.Target = config.Target
			}
			if input.Group == "" {
				input.Group = config.Group
			}
			if input.Token == "" {
				input.Token = config.Token
			}
			if input.Secret == "" {
				input.Secret = config.Secret
			}
		}
		config = notificationConfig{
			URL: input.URL, ServerURL: input.ServerURL, Target: input.Target,
			Group: input.Group, Token: input.Token, Secret: input.Secret,
		}
		config, err = normalizeNotificationConfig(channelType, config)
		if err != nil {
			return model.NotificationChannel{}, err
		}
	}
	sealed, err := s.store.SealSecret(mustNotificationJSON(config))
	if err != nil {
		return model.NotificationChannel{}, fmt.Errorf("sealing notification channel: %w", err)
	}
	enabled := existing.Enabled
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	now := formatTime(s.clock())
	result, err := s.store.DB().ExecContext(ctx, `UPDATE notification_channels SET name = ?, type = ?, enabled = ?,
		config_cipher = ?, updated_at = ? WHERE id = ? AND owner_user_id = ?`,
		name, channelType, boolInt(enabled), sealed, now, existing.ID, ownerID(principal))
	if err != nil {
		return model.NotificationChannel{}, fmt.Errorf("updating notification channel: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return model.NotificationChannel{}, apperrors.ErrNotFound
	}
	s.audit(ctx, principal, "notification.channel.update", "notification_channel", existing.ID, "succeeded", "")
	s.publish(principal, "notification.channels", map[string]string{"channelId": existing.ID})
	return s.notificationChannel(ctx, ownerID(principal), existing.ID)
}

func (s *Service) DeleteNotificationChannel(ctx context.Context, principal model.Principal, channelID string) error {
	if principal.Kind != "user" {
		return apperrors.ErrForbidden
	}
	result, err := s.store.DB().ExecContext(ctx, "DELETE FROM notification_channels WHERE id = ? AND owner_user_id = ?",
		strings.TrimSpace(channelID), ownerID(principal))
	if err != nil {
		return fmt.Errorf("deleting notification channel: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return apperrors.ErrNotFound
	}
	s.audit(ctx, principal, "notification.channel.delete", "notification_channel", channelID, "succeeded", "")
	s.publish(principal, "notification.channels", map[string]string{"channelId": channelID})
	return nil
}

func (s *Service) TestNotificationChannel(ctx context.Context, principal model.Principal, channelID string) error {
	if principal.Kind != "user" {
		return apperrors.ErrForbidden
	}
	channel, err := s.notificationChannel(ctx, ownerID(principal), channelID)
	if err != nil {
		return err
	}
	config, err := s.openNotificationConfig(ctx, ownerID(principal), channelID)
	if err != nil {
		return err
	}
	now := s.clock()
	payload := MailReceivedPayload{
		Event: "notification.test", OccurredAt: now, Account: "OpenMailX",
		Email: "test@openmailx.local", From: "OpenMailX", FromName: "OpenMailX",
		Subject: "Test notification", Preview: "Push delivery is working. Mail notifications are ready on this device.",
	}
	if err := s.sendNotification(ctx, channel.Type, config, payload); err != nil {
		s.audit(ctx, principal, "notification.channel.test", "notification_channel", channel.ID, "failed", "")
		return apperrors.New(502, "NOTIFICATION_DELIVERY_FAILED", "The notification service could not be reached. Check the channel configuration.")
	}
	s.audit(ctx, principal, "notification.channel.test", "notification_channel", channel.ID, "succeeded", "")
	return nil
}

func (s *Service) ListNotificationDeliveries(ctx context.Context, principal model.Principal, limit int) ([]model.NotificationDelivery, error) {
	if principal.Kind != "user" {
		return nil, apperrors.ErrForbidden
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT d.id, d.channel_id, c.name, d.event_type, d.subject,
		d.status, d.attempts, d.last_error, d.created_at, d.updated_at, d.sent_at
		FROM notification_deliveries d JOIN notification_channels c ON c.id = d.channel_id
		WHERE d.owner_user_id = ? ORDER BY d.created_at DESC LIMIT ?`, ownerID(principal), limit)
	if err != nil {
		return nil, fmt.Errorf("listing notification deliveries: %w", err)
	}
	defer rows.Close()
	result := make([]model.NotificationDelivery, 0)
	for rows.Next() {
		var delivery model.NotificationDelivery
		var created, updated string
		var sent sql.NullString
		if err := rows.Scan(&delivery.ID, &delivery.ChannelID, &delivery.ChannelName, &delivery.EventType,
			&delivery.Subject, &delivery.Status, &delivery.Attempts, &delivery.LastError,
			&created, &updated, &sent); err != nil {
			return nil, fmt.Errorf("scanning notification delivery: %w", err)
		}
		delivery.CreatedAt = unixTime(created)
		delivery.UpdatedAt = unixTime(updated)
		if sent.Valid && sent.String != "" {
			value := unixTime(sent.String)
			delivery.SentAt = &value
		}
		result = append(result, delivery)
	}
	return result, rows.Err()
}

func normalizeNotificationType(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func normalizeNotificationConfig(channelType string, config notificationConfig) (notificationConfig, error) {
	config.URL = strings.TrimSpace(config.URL)
	config.ServerURL = strings.TrimRight(strings.TrimSpace(config.ServerURL), "/")
	config.Target = strings.TrimSpace(config.Target)
	config.Group = strings.TrimSpace(config.Group)
	switch channelType {
	case notificationTypeWebhook, notificationTypeDiscord, notificationTypeSlack, notificationTypeFeishu, notificationTypeDingTalk:
		if err := validateNotificationURL(config.URL); err != nil {
			return config, invalidField("url", "Enter a valid HTTPS URL.")
		}
		if len(config.Secret) > 4096 {
			return config, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "secret"})
		}
	case notificationTypeNtfy:
		if config.ServerURL == "" {
			config.ServerURL = "https://ntfy.sh"
		}
		if err := validateNotificationURL(config.ServerURL); err != nil {
			return config, invalidField("serverUrl", "Enter a valid ntfy server URL.")
		}
		if config.Target == "" || strings.ContainsAny(config.Target, "/\\?#") || len(config.Target) > 64 {
			return config, invalidField("target", "Enter an ntfy topic.")
		}
	case notificationTypeBark:
		if config.ServerURL == "" {
			config.ServerURL = "https://api.day.app"
		}
		if err := validateNotificationURL(config.ServerURL); err != nil {
			return config, invalidField("serverUrl", "Enter a valid Bark server URL.")
		}
		if config.Target == "" || len(config.Target) > 256 || strings.ContainsAny(config.Target, "/\\?#") {
			return config, invalidField("target", "Enter a Bark device key.")
		}
	case notificationTypeTelegram:
		if config.Token == "" || len(config.Token) > 256 || !strings.Contains(config.Token, ":") {
			return config, invalidField("token", "Enter a Telegram bot token.")
		}
		if config.Target == "" || len(config.Target) > 128 {
			return config, invalidField("target", "Enter a Telegram chat ID.")
		}
	default:
		return config, invalidField("type", "Choose a supported notification channel.")
	}
	if len(config.Token) > 4096 {
		return config, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "token"})
	}
	return config, nil
}

func validateNotificationURL(raw string) error {
	if raw == "" || len(raw) > 2048 {
		return errors.New("invalid URL")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return errors.New("invalid URL")
	}
	return nil
}

func (s *Service) notificationChannel(ctx context.Context, owner, channelID string) (model.NotificationChannel, error) {
	row := s.store.DB().QueryRowContext(ctx, `SELECT id, name, type, enabled, config_cipher, created_at, updated_at
		FROM notification_channels WHERE id = ? AND owner_user_id = ?`, channelID, owner)
	channel, err := scanNotificationChannel(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.NotificationChannel{}, apperrors.ErrNotFound
	}
	if err == nil {
		if config, configErr := s.openNotificationConfig(ctx, owner, channelID); configErr == nil {
			populateNotificationChannel(&channel, config)
		}
	}
	return channel, err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanNotificationChannel(row rowScanner) (model.NotificationChannel, error) {
	var channel model.NotificationChannel
	var enabled int
	var sealed []byte
	var created, updated string
	if err := row.Scan(&channel.ID, &channel.Name, &channel.Type, &enabled, &sealed, &created, &updated); err != nil {
		return channel, err
	}
	channel.Enabled = enabled != 0
	channel.CreatedAt, channel.UpdatedAt = unixTime(created), unixTime(updated)
	_ = sealed
	return channel, nil
}

func populateNotificationChannel(channel *model.NotificationChannel, config notificationConfig) {
	channel.Group = config.Group
	channel.URL, channel.ServerURL, channel.Target = "", "", ""
	channel.TargetSummary = notificationTargetSummary(channel.Type, config)
	channel.TokenConfigured, channel.SecretConfigured = config.Token != "", config.Secret != ""
}

func notificationTargetSummary(channelType string, config notificationConfig) string {
	raw := config.URL
	if raw == "" {
		raw = config.ServerURL
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Hostname() != "" {
		return parsed.Hostname()
	}
	if config.Target != "" {
		return "configured destination"
	}
	return channelType
}

func (s *Service) openNotificationConfig(ctx context.Context, owner, channelID string) (notificationConfig, error) {
	var sealed []byte
	if err := s.store.DB().QueryRowContext(ctx, "SELECT config_cipher FROM notification_channels WHERE id = ? AND owner_user_id = ?",
		channelID, owner).Scan(&sealed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return notificationConfig{}, apperrors.ErrNotFound
		}
		return notificationConfig{}, fmt.Errorf("loading notification channel: %w", err)
	}
	plain, err := s.store.OpenSecret(sealed)
	if err != nil {
		return notificationConfig{}, fmt.Errorf("opening notification channel: %w", err)
	}
	var config notificationConfig
	if err := json.Unmarshal(plain, &config); err != nil {
		return notificationConfig{}, fmt.Errorf("decoding notification channel: %w", err)
	}
	return config, nil
}

func mustNotificationJSON(config notificationConfig) []byte {
	value, _ := json.Marshal(config)
	return value
}

func (s *Service) sendNotification(ctx context.Context, channelType string, config notificationConfig, payload MailReceivedPayload) error {
	title := payload.NotificationTitle()
	text := payload.NotificationText()
	switch channelType {
	case notificationTypeWebhook:
		data, _ := json.Marshal(payload)
		headers := http.Header{"X-OpenMailX-Event": {payload.Event}}
		if config.Secret != "" {
			mac := hmac.New(sha256.New, []byte(config.Secret))
			_, _ = mac.Write(data)
			headers.Set("X-OpenMailX-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
		return s.postNotification(ctx, config.URL, data, headers)
	case notificationTypeNtfy:
		headers := http.Header{
			"Content-Type": {"text/plain; charset=utf-8"},
			"Title":        {title},
			"Tags":         {"envelope"},
		}
		if config.Token != "" {
			headers.Set("Authorization", "Bearer "+config.Token)
		}
		return s.postNotification(ctx, config.ServerURL+"/"+url.PathEscape(config.Target), []byte(text), headers)
	case notificationTypeBark:
		data, _ := json.Marshal(map[string]string{"device_key": config.Target, "title": title, "body": text, "group": config.Group})
		return s.postNotification(ctx, config.ServerURL+"/push", data, http.Header{"Content-Type": {"application/json"}})
	case notificationTypeTelegram:
		data, _ := json.Marshal(map[string]any{"chat_id": config.Target, "text": title + "\n" + text, "disable_web_page_preview": true})
		return s.postNotification(ctx, "https://api.telegram.org/bot"+config.Token+"/sendMessage", data, http.Header{"Content-Type": {"application/json"}})
	case notificationTypeDiscord:
		data, _ := json.Marshal(map[string]string{"content": title + "\n" + text})
		return s.postNotification(ctx, config.URL, data, http.Header{"Content-Type": {"application/json"}})
	case notificationTypeSlack:
		data, _ := json.Marshal(map[string]string{"text": "*" + title + "*\n" + text})
		return s.postNotification(ctx, config.URL, data, http.Header{"Content-Type": {"application/json"}})
	case notificationTypeFeishu:
		dataMap := map[string]any{"msg_type": "text", "content": map[string]string{"text": title + "\n" + text}}
		if config.Secret != "" {
			timestamp := strconv.FormatInt(time.Now().Unix(), 10)
			dataMap["timestamp"], dataMap["sign"] = timestamp, notificationSignature(config.Secret, timestamp, false)
		}
		data, _ := json.Marshal(dataMap)
		return s.postNotification(ctx, config.URL, data, http.Header{"Content-Type": {"application/json"}})
	case notificationTypeDingTalk:
		target := config.URL
		if config.Secret != "" {
			timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
			parsed, _ := url.Parse(target)
			query := parsed.Query()
			query.Set("timestamp", timestamp)
			query.Set("sign", notificationSignature(config.Secret, timestamp, true))
			parsed.RawQuery = query.Encode()
			target = parsed.String()
		}
		data, _ := json.Marshal(map[string]any{"msgtype": "text", "text": map[string]string{"content": title + "\n" + text}})
		return s.postNotification(ctx, target, data, http.Header{"Content-Type": {"application/json"}})
	default:
		return errors.New("unsupported notification type")
	}
}

func notificationSignature(secret, timestamp string, emptyKey bool) string {
	key := secret
	if !emptyKey {
		key = timestamp + "\n" + secret
	}
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte{})
	if emptyKey {
		_, _ = mac.Write([]byte(timestamp + "\n" + secret))
	}
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Service) postNotification(ctx context.Context, target string, body []byte, headers http.Header) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "OpenMailX/0.2")
	if headers.Get("Content-Type") == "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, values := range headers {
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	response, err := s.notificationHTTP.Do(request)
	if err != nil {
		return errors.New("notification service could not be reached")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 8192))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("notification service returned HTTP %d", response.StatusCode)
	}
	return nil
}

// completeMailReceivedPayload fills the account facts and event metadata that
// every consumer of a new-mail alert expects. It is the single place where a
// raw import result becomes a publishable, owner-scoped payload.
func (s *Service) completeMailReceivedPayload(ctx context.Context, accountID, threadID, messageID string, payload MailReceivedPayload) MailReceivedPayload {
	_ = s.store.DB().QueryRowContext(ctx, "SELECT name, email FROM accounts WHERE id = ?", accountID).Scan(&payload.Account, &payload.Email)
	payload.AccountID = accountID
	payload.ThreadID = threadID
	payload.MessageID = messageID
	payload.Event = "mail.received"
	payload.OccurredAt = s.clock()
	return payload
}

// enqueueMailNotification queues the configured external notification
// channels for a completed mail payload. It does nothing when the owner has
// no enabled channels; the local desktop notification centre is driven by
// the published mail.received event instead and never depends on this queue.
func (s *Service) enqueueMailNotification(ctx context.Context, payload MailReceivedPayload) {
	accountID := payload.AccountID
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, name, type, enabled, config_cipher, created_at, updated_at
		FROM notification_channels WHERE owner_user_id = (SELECT owner_user_id FROM accounts WHERE id = ?) AND enabled = 1`,
		accountID)
	if err != nil {
		return
	}
	var channelIDs []string
	for rows.Next() {
		channel, scanErr := scanNotificationChannel(rows)
		if scanErr == nil {
			channelIDs = append(channelIDs, channel.ID)
		}
	}
	_ = rows.Close()
	if len(channelIDs) == 0 {
		return
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return
	}
	sealed, err := s.store.SealSecret(plain)
	if err != nil {
		return
	}
	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	for _, channelID := range channelIDs {
		deliveryID, idErr := security.NewID("ntd")
		if idErr != nil {
			continue
		}
		_, _ = tx.ExecContext(ctx, `INSERT INTO notification_deliveries(
			id, channel_id, owner_user_id, event_type, subject, status, attempts, last_error,
			payload_cipher, next_attempt_at, created_at, updated_at
		) VALUES (?, ?, (SELECT owner_user_id FROM accounts WHERE id = ?), ?, ?, 'queued', 0, '', ?, ?, ?, ?)`,
			deliveryID, channelID, accountID, payload.Event, truncate(payload.Subject, 180), sealed,
			formatTime(now), formatTime(now), formatTime(now))
	}
	if tx.Commit() == nil {
		s.signalNotificationWorker()
	}
}

func (s *Service) signalNotificationWorker() {
	select {
	case s.notificationSignal <- struct{}{}:
	default:
	}
}

func (s *Service) runNotificationWorker(ctx context.Context) {
	s.processNotificationDeliveries(ctx)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.notificationSignal:
			s.processNotificationDeliveries(ctx)
		case <-ticker.C:
			s.processNotificationDeliveries(ctx)
		}
	}
}

func (s *Service) processNotificationDeliveries(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, channel_id, owner_user_id, attempts, payload_cipher, created_at
		FROM notification_deliveries
		WHERE status IN ('queued', 'retry') AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
		ORDER BY created_at LIMIT 10`, formatTime(s.clock()))
	if err != nil {
		return
	}
	type pendingDelivery struct {
		id, channelID, ownerID string
		attempts               int
		sealed                 []byte
	}
	var pending []pendingDelivery
	for rows.Next() {
		var item pendingDelivery
		var created string
		if rows.Scan(&item.id, &item.channelID, &item.ownerID, &item.attempts, &item.sealed, &created) == nil {
			pending = append(pending, item)
		}
	}
	_ = rows.Close()
	for _, item := range pending {
		channel, channelErr := s.notificationChannel(ctx, item.ownerID, item.channelID)
		if channelErr != nil {
			s.finishNotificationDelivery(ctx, item.id, item.attempts, errors.New("notification channel no longer exists"))
			continue
		}
		if !channel.Enabled {
			s.finishNotificationDelivery(ctx, item.id, item.attempts, errors.New("notification channel is disabled"))
			continue
		}
		config, configErr := s.openNotificationConfig(ctx, item.ownerID, item.channelID)
		plain, openErr := s.store.OpenSecret(item.sealed)
		if configErr != nil || openErr != nil {
			s.finishNotificationDelivery(ctx, item.id, item.attempts, errors.New("notification configuration could not be opened"))
			continue
		}
		var payload MailReceivedPayload
		if json.Unmarshal(plain, &payload) != nil {
			s.finishNotificationDelivery(ctx, item.id, item.attempts, errors.New("notification payload could not be read"))
			continue
		}
		if err := s.sendNotification(ctx, channel.Type, config, payload); err != nil {
			s.finishNotificationDelivery(ctx, item.id, item.attempts, err)
		} else {
			s.finishNotificationDelivery(ctx, item.id, item.attempts, nil)
		}
	}
	s.pruneNotificationDeliveries(ctx)
}

func (s *Service) finishNotificationDelivery(ctx context.Context, id string, attempts int, deliveryErr error) {
	now := s.clock()
	if deliveryErr == nil {
		_, _ = s.store.DB().ExecContext(ctx, `UPDATE notification_deliveries SET status = 'sent', attempts = ?,
			last_error = '', next_attempt_at = NULL, updated_at = ?, sent_at = ? WHERE id = ?`,
			attempts+1, formatTime(now), formatTime(now), id)
		return
	}
	if attempts+1 >= maxNotificationAttempts {
		_, _ = s.store.DB().ExecContext(ctx, `UPDATE notification_deliveries SET status = 'failed', attempts = ?,
			last_error = ?, next_attempt_at = NULL, updated_at = ? WHERE id = ?`,
			attempts+1, safeNotificationError(deliveryErr), formatTime(now), id)
		return
	}
	delay := time.Minute * time.Duration(1<<attempts)
	if delay > 30*time.Minute {
		delay = 30 * time.Minute
	}
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE notification_deliveries SET status = 'retry', attempts = ?,
		last_error = ?, next_attempt_at = ?, updated_at = ? WHERE id = ?`,
		attempts+1, safeNotificationError(deliveryErr), formatTime(now.Add(delay)), formatTime(now), id)
}

func safeNotificationError(err error) string {
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "http ") {
		return "The notification service rejected the delivery."
	}
	return "The notification service could not be reached."
}

func (s *Service) pruneNotificationDeliveries(ctx context.Context) {
	cutoff := formatTime(s.clock().Add(-notificationRetentionDays * 24 * time.Hour))
	_, _ = s.store.DB().ExecContext(ctx, `DELETE FROM notification_deliveries WHERE created_at < ?`, cutoff)
	_, _ = s.store.DB().ExecContext(ctx, `DELETE FROM notification_deliveries WHERE id IN (
		SELECT id FROM notification_deliveries ORDER BY created_at DESC LIMIT -1 OFFSET 500
	)`)
}
