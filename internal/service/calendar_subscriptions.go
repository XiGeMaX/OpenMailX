package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/arran4/golang-ical"
	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
	"github.com/teambition/rrule-go"
)

const (
	maxICSFeedBytes       = 2 << 20
	maxICSEventCount      = 10_000
	calendarRefreshPeriod = 15 * time.Minute
	calendarWorkerTick    = 5 * time.Minute
)

var (
	errICSFetchFailed   = apperrors.New(422, "ICS_FETCH_FAILED", "The calendar subscription could not be fetched.")
	errICSInvalid       = apperrors.New(422, "ICS_INVALID", "The calendar subscription did not contain a valid iCalendar feed.")
	errICSTooLarge      = apperrors.New(422, "ICS_TOO_LARGE", "The calendar subscription contains too much data to import.")
	subscriptionColor   = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	subscriptionPalette = []string{
		"#2563d9",
		"#248361",
		"#c16c19",
		"#8156c7",
		"#c74234",
		"#2f7f8f",
	}
	icsHTTPClient = &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if request.URL.Scheme != "http" && request.URL.Scheme != "https" {
				return errors.New("unsupported redirect scheme")
			}
			return nil
		},
	}
)

type CreateCalendarSubscriptionInput struct {
	CalendarID string `json:"calendarId"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	Color      string `json:"color,omitempty"`
}

type UpdateCalendarSubscriptionInput struct {
	Name    *string `json:"name,omitempty"`
	Color   *string `json:"color,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
}

type importedCalendarEvent struct {
	UID           string
	OccurrenceKey string
	Title         string
	Location      string
	Notes         string
	StartsAt      time.Time
	EndsAt        time.Time
	AllDay        bool
	Attendees     []string
}

type calendarSubscriptionRecord struct {
	model.CalendarSubscription
	OwnerUserID string
}

type sqlScanner interface {
	Scan(dest ...any) error
}

func (s *Service) ListCalendarSubscriptions(ctx context.Context, principal model.Principal) ([]model.CalendarSubscription, error) {
	if principal.Kind != "user" {
		return nil, apperrors.ErrForbidden
	}
	if err := s.require(principal, "calendar.read"); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT s.id, s.calendar_id, s.account_id, s.name, s.url,
		s.color, s.enabled, s.last_synced_at, s.sync_error, s.created_at, s.updated_at,
		(SELECT COUNT(*) FROM calendar_subscription_events e WHERE e.subscription_id = s.id)
		FROM calendar_subscriptions s
		WHERE s.owner_user_id = ?
		ORDER BY s.created_at, s.name`, ownerID(principal))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.CalendarSubscription
	for rows.Next() {
		subscription, err := scanCalendarSubscription(rows)
		if err != nil {
			return nil, err
		}
		if principal.CanAccount(subscription.AccountID) {
			result = append(result, subscription)
		}
	}
	return result, rows.Err()
}

func (s *Service) CreateCalendarSubscription(ctx context.Context, principal model.Principal, input CreateCalendarSubscriptionInput) (model.CalendarSubscription, error) {
	if principal.Kind != "user" {
		return model.CalendarSubscription{}, apperrors.ErrForbidden
	}
	if err := s.require(principal, "calendar.create"); err != nil {
		return model.CalendarSubscription{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len([]rune(name)) > 120 || strings.TrimSpace(input.CalendarID) == "" {
		return model.CalendarSubscription{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "name"})
	}
	accountID, err := s.calendarAccountForOwner(ctx, principal, input.CalendarID)
	if err != nil {
		return model.CalendarSubscription{}, err
	}
	normalizedURL, err := normalizeCalendarSubscriptionURL(input.URL)
	if err != nil {
		return model.CalendarSubscription{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "url"})
	}
	color, err := s.subscriptionColor(ctx, principal, input.Color)
	if err != nil {
		return model.CalendarSubscription{}, err
	}
	events, err := s.fetchAndParseCalendarSubscription(ctx, normalizedURL)
	if err != nil {
		return model.CalendarSubscription{}, err
	}
	id, err := security.NewID("ics")
	if err != nil {
		return model.CalendarSubscription{}, err
	}
	now := s.clock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.CalendarSubscription{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_subscriptions(
		id, owner_user_id, calendar_id, account_id, name, url, color, enabled,
		last_synced_at, sync_error, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, '', ?, ?)`,
		id, ownerID(principal), input.CalendarID, accountID, name, normalizedURL, color,
		formatTime(now), formatTime(now), formatTime(now)); err != nil {
		return model.CalendarSubscription{}, fmt.Errorf("creating calendar subscription: %w", err)
	}
	if err := insertImportedCalendarEvents(ctx, tx, id, input.CalendarID, accountID, events, now); err != nil {
		return model.CalendarSubscription{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.CalendarSubscription{}, err
	}
	s.audit(ctx, principal, "calendar_subscription.create", "calendar_subscription", id, "succeeded", "")
	s.publish(principal, "calendar.created", map[string]string{"subscriptionId": id})
	return s.calendarSubscriptionByID(ctx, principal, id)
}

func (s *Service) UpdateCalendarSubscription(ctx context.Context, principal model.Principal, subscriptionID string, input UpdateCalendarSubscriptionInput) (model.CalendarSubscription, error) {
	if principal.Kind != "user" {
		return model.CalendarSubscription{}, apperrors.ErrForbidden
	}
	if err := s.require(principal, "calendar.write"); err != nil {
		return model.CalendarSubscription{}, err
	}
	record, err := s.calendarSubscriptionRecord(ctx, principal, subscriptionID)
	if err != nil {
		return model.CalendarSubscription{}, err
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" || len([]rune(name)) > 120 {
			return model.CalendarSubscription{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "name"})
		}
		record.Name = name
	}
	if input.Color != nil {
		color, err := normalizeSubscriptionColor(*input.Color)
		if err != nil {
			return model.CalendarSubscription{}, err
		}
		record.Color = color
	}
	if input.Enabled != nil {
		record.Enabled = *input.Enabled
	}
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx, `UPDATE calendar_subscriptions
		SET name = ?, color = ?, enabled = ?, updated_at = ?
		WHERE id = ?`, record.Name, record.Color, boolInt(record.Enabled), formatTime(now), record.ID); err != nil {
		return model.CalendarSubscription{}, err
	}
	s.audit(ctx, principal, "calendar_subscription.update", "calendar_subscription", record.ID, "succeeded", "")
	s.publish(principal, "calendar.updated", map[string]string{"subscriptionId": record.ID})
	return s.calendarSubscriptionByID(ctx, principal, record.ID)
}

func (s *Service) DeleteCalendarSubscription(ctx context.Context, principal model.Principal, subscriptionID string) error {
	if principal.Kind != "user" {
		return apperrors.ErrForbidden
	}
	if err := s.require(principal, "calendar.write"); err != nil {
		return err
	}
	record, err := s.calendarSubscriptionRecord(ctx, principal, subscriptionID)
	if err != nil {
		return err
	}
	result, err := s.store.DB().ExecContext(ctx, "DELETE FROM calendar_subscriptions WHERE id = ? AND owner_user_id = ?", record.ID, ownerID(principal))
	if err != nil {
		return err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return apperrors.ErrNotFound
	}
	s.audit(ctx, principal, "calendar_subscription.delete", "calendar_subscription", record.ID, "succeeded", "")
	s.publish(principal, "calendar.deleted", map[string]string{"subscriptionId": record.ID})
	return nil
}

func (s *Service) SyncCalendarSubscription(ctx context.Context, principal model.Principal, subscriptionID string) (model.CalendarSubscription, error) {
	if principal.Kind != "user" {
		return model.CalendarSubscription{}, apperrors.ErrForbidden
	}
	if err := s.require(principal, "calendar.write"); err != nil {
		return model.CalendarSubscription{}, err
	}
	s.calendarSyncMu.Lock()
	defer s.calendarSyncMu.Unlock()
	record, err := s.calendarSubscriptionRecord(ctx, principal, subscriptionID)
	if err != nil {
		return model.CalendarSubscription{}, err
	}
	events, err := s.fetchAndParseCalendarSubscription(ctx, record.URL)
	now := s.clock()
	if err != nil {
		code := calendarSubscriptionErrorCode(err)
		_, _ = s.store.DB().ExecContext(ctx, `UPDATE calendar_subscriptions
			SET sync_error = ?, updated_at = ? WHERE id = ?`, code, formatTime(now), record.ID)
		s.audit(ctx, principal, "calendar_subscription.sync", "calendar_subscription", record.ID, "failed", "")
		s.publish(principal, "calendar.updated", map[string]string{"subscriptionId": record.ID})
		return model.CalendarSubscription{}, err
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.CalendarSubscription{}, err
	}
	defer tx.Rollback()
	if err := replaceImportedCalendarEvents(ctx, tx, record.ID, record.CalendarID, record.AccountID, events, now); err != nil {
		return model.CalendarSubscription{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_subscriptions
		SET last_synced_at = ?, sync_error = '', updated_at = ? WHERE id = ?`,
		formatTime(now), formatTime(now), record.ID); err != nil {
		return model.CalendarSubscription{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.CalendarSubscription{}, err
	}
	s.audit(ctx, principal, "calendar_subscription.sync", "calendar_subscription", record.ID, "succeeded", "")
	s.publish(principal, "calendar.updated", map[string]string{"subscriptionId": record.ID})
	return s.calendarSubscriptionByID(ctx, principal, record.ID)
}

func (s *Service) calendarSubscriptionByID(ctx context.Context, principal model.Principal, id string) (model.CalendarSubscription, error) {
	row := s.store.DB().QueryRowContext(ctx, `SELECT s.id, s.calendar_id, s.account_id, s.name, s.url,
		s.color, s.enabled, s.last_synced_at, s.sync_error, s.created_at, s.updated_at,
		(SELECT COUNT(*) FROM calendar_subscription_events e WHERE e.subscription_id = s.id)
		FROM calendar_subscriptions s
		WHERE s.id = ? AND s.owner_user_id = ?`, id, ownerID(principal))
	subscription, err := scanCalendarSubscription(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.CalendarSubscription{}, apperrors.ErrNotFound
	}
	if err != nil {
		return model.CalendarSubscription{}, err
	}
	if !principal.CanAccount(subscription.AccountID) {
		return model.CalendarSubscription{}, apperrors.ErrNotFound
	}
	return subscription, nil
}

func (s *Service) calendarSubscriptionRecord(ctx context.Context, principal model.Principal, id string) (calendarSubscriptionRecord, error) {
	row := s.store.DB().QueryRowContext(ctx, `SELECT s.id, s.owner_user_id, s.calendar_id, s.account_id,
		s.name, s.url, s.color, s.enabled, s.last_synced_at, s.sync_error, s.created_at, s.updated_at
		FROM calendar_subscriptions s WHERE s.id = ? AND s.owner_user_id = ?`, id, ownerID(principal))
	var record calendarSubscriptionRecord
	var enabled int
	var lastSynced, createdAt, updatedAt string
	err := row.Scan(
		&record.ID, &record.OwnerUserID, &record.CalendarID, &record.AccountID,
		&record.Name, &record.URL, &record.Color, &enabled, &lastSynced, &record.SyncError,
		&createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return record, apperrors.ErrNotFound
	}
	if err != nil {
		return record, err
	}
	record.Enabled = enabled != 0
	if lastSynced != "" {
		parsed := unixTime(lastSynced)
		record.LastSyncedAt = &parsed
	}
	record.CreatedAt = unixTime(createdAt)
	record.UpdatedAt = unixTime(updatedAt)
	if !principal.CanAccount(record.AccountID) {
		return record, apperrors.ErrNotFound
	}
	return record, nil
}

func scanCalendarSubscription(scanner sqlScanner) (model.CalendarSubscription, error) {
	var subscription model.CalendarSubscription
	var enabled int
	var lastSynced, createdAt, updatedAt string
	if err := scanner.Scan(
		&subscription.ID, &subscription.CalendarID, &subscription.AccountID,
		&subscription.Name, &subscription.URL, &subscription.Color, &enabled,
		&lastSynced, &subscription.SyncError, &createdAt,
		&updatedAt, &subscription.EventCount,
	); err != nil {
		return subscription, err
	}
	subscription.Enabled = enabled != 0
	if lastSynced != "" {
		parsed := unixTime(lastSynced)
		subscription.LastSyncedAt = &parsed
	}
	subscription.CreatedAt = unixTime(createdAt)
	subscription.UpdatedAt = unixTime(updatedAt)
	return subscription, nil
}

func (s *Service) calendarAccountForOwner(ctx context.Context, principal model.Principal, calendarID string) (string, error) {
	var accountID, owner string
	err := s.store.DB().QueryRowContext(ctx, `SELECT c.account_id, a.owner_user_id
		FROM calendars c JOIN accounts a ON a.id = c.account_id
		WHERE c.id = ?`, calendarID).Scan(&accountID, &owner)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != ownerID(principal)) || !principal.CanAccount(accountID) {
		return "", apperrors.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return accountID, nil
}

func (s *Service) subscriptionColor(ctx context.Context, principal model.Principal, raw string) (string, error) {
	if strings.TrimSpace(raw) != "" {
		return normalizeSubscriptionColor(raw)
	}
	var count int
	if err := s.store.DB().QueryRowContext(ctx,
		"SELECT COUNT(*) FROM calendar_subscriptions WHERE owner_user_id = ?", ownerID(principal)).Scan(&count); err != nil {
		return "", err
	}
	return subscriptionPalette[count%len(subscriptionPalette)], nil
}

func normalizeSubscriptionColor(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !subscriptionColor.MatchString(value) {
		return "", apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "color"})
	}
	return strings.ToLower(value), nil
}

func normalizeCalendarSubscriptionURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, " \t\r\n") {
		return "", apperrors.ErrInvalid
	}
	if strings.HasPrefix(strings.ToLower(raw), "webcal://") {
		raw = "https://" + raw[len("webcal://"):]
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return "", apperrors.ErrInvalid
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", apperrors.ErrInvalid
	}
	return parsed.String(), nil
}

func (s *Service) fetchAndParseCalendarSubscription(ctx context.Context, rawURL string) ([]importedCalendarEvent, error) {
	body, err := fetchCalendarSubscription(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	events, err := parseCalendarSubscription(body, s.clock())
	if err != nil {
		return nil, err
	}
	return events, nil
}

func fetchCalendarSubscription(ctx context.Context, rawURL string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errICSFetchFailed
	}
	request.Header.Set("Accept", "text/calendar, */*;q=0.5")
	request.Header.Set("User-Agent", "OpenMailX/0.2")
	response, err := icsHTTPClient.Do(request)
	if err != nil {
		return nil, errICSFetchFailed
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, errICSFetchFailed
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxICSFeedBytes+1))
	if err != nil {
		return nil, errICSFetchFailed
	}
	if len(body) > maxICSFeedBytes {
		return nil, errICSTooLarge
	}
	return body, nil
}

func parseCalendarSubscription(body []byte, now time.Time) ([]importedCalendarEvent, error) {
	calendar, err := ics.ParseCalendar(bytes.NewReader(body))
	if err != nil {
		return nil, errICSInvalid
	}
	windowStart := now.AddDate(-1, 0, 0)
	windowEnd := now.AddDate(2, 0, 0)
	seen := make(map[string]struct{})
	result := make([]importedCalendarEvent, 0, len(calendar.Events()))
	for _, component := range calendar.Events() {
		if strings.EqualFold(propertyValue(component, ics.ComponentPropertyStatus), "CANCELLED") {
			continue
		}
		interval, err := component.Interval()
		if err != nil || !interval.End.After(interval.Start) {
			continue
		}
		uid := strings.TrimSpace(propertyValue(component, ics.ComponentPropertyUniqueId))
		if uid == "" {
			uid = stableCalendarKey("uid", propertyValue(component, ics.ComponentPropertySummary), interval.Start.UTC().Format(time.RFC3339Nano))
		}
		occurrences, err := expandCalendarEvent(component, interval.Start, windowStart, windowEnd)
		if err != nil {
			return nil, errICSInvalid
		}
		title := truncateRunes(strings.TrimSpace(propertyValue(component, ics.ComponentPropertySummary)), 300)
		if title == "" {
			title = truncateRunes(uid, 300)
		}
		location := truncateRunes(strings.TrimSpace(propertyValue(component, ics.ComponentPropertyLocation)), 500)
		notes := truncateRunes(strings.TrimSpace(propertyValue(component, ics.ComponentPropertyDescription)), 10_000)
		attendees := calendarEventAttendees(component)
		durationDays := 1
		if interval.AllDay {
			if days := int(interval.End.Sub(interval.Start) / (24 * time.Hour)); days > 0 {
				durationDays = days
			}
		}
		for _, startsAt := range occurrences {
			if startsAt.Before(windowStart) || startsAt.After(windowEnd) {
				continue
			}
			var endsAt time.Time
			if interval.AllDay {
				endsAt = startsAt.AddDate(0, 0, durationDays)
			} else {
				endsAt = startsAt.Add(interval.End.Sub(interval.Start))
			}
			key := stableCalendarKey("occurrence", uid, startsAt.UTC().Format(time.RFC3339Nano))
			if _, exists := seen[key]; exists {
				continue
			}
			if len(result) >= maxICSEventCount {
				return nil, errICSTooLarge
			}
			seen[key] = struct{}{}
			result = append(result, importedCalendarEvent{
				UID:           uid,
				OccurrenceKey: key,
				Title:         title,
				Location:      location,
				Notes:         notes,
				StartsAt:      startsAt.UTC(),
				EndsAt:        endsAt.UTC(),
				AllDay:        interval.AllDay,
				Attendees:     attendees,
			})
		}
	}
	return result, nil
}

func expandCalendarEvent(component *ics.VEvent, baseStart, windowStart, windowEnd time.Time) ([]time.Time, error) {
	rules := component.GetProperties(ics.ComponentPropertyRrule)
	rdates, err := component.GetRDates()
	if err != nil {
		return nil, err
	}
	exdates, err := component.GetExDates()
	if err != nil {
		return nil, err
	}
	excluded := make(map[int64]struct{}, len(exdates))
	for _, date := range exdates {
		excluded[date.UTC().Unix()] = struct{}{}
	}
	occurrences := make(map[int64]time.Time)
	for _, ruleProperty := range rules {
		rule, err := rrule.StrToRRule(ruleProperty.Value)
		if err != nil {
			return nil, err
		}
		rule.DTStart(baseStart)
		for _, occurrence := range rule.Between(windowStart, windowEnd, true) {
			if _, skip := excluded[occurrence.UTC().Unix()]; !skip {
				occurrences[occurrence.UTC().Unix()] = occurrence
			}
		}
	}
	for _, occurrence := range rdates {
		if _, skip := excluded[occurrence.UTC().Unix()]; !skip {
			occurrences[occurrence.UTC().Unix()] = occurrence
		}
	}
	if len(rules) == 0 && len(rdates) == 0 {
		if _, skip := excluded[baseStart.UTC().Unix()]; !skip {
			occurrences[baseStart.UTC().Unix()] = baseStart
		}
	}
	result := make([]time.Time, 0, len(occurrences))
	for _, occurrence := range occurrences {
		if occurrence.Before(windowStart) || occurrence.After(windowEnd) {
			continue
		}
		result = append(result, occurrence)
	}
	sort.Slice(result, func(left, right int) bool { return result[left].Before(result[right]) })
	return result, nil
}

func propertyValue(component *ics.VEvent, property ics.ComponentProperty) string {
	value := component.GetProperty(property)
	if value == nil {
		return ""
	}
	return value.Value
}

func calendarEventAttendees(component *ics.VEvent) []string {
	properties := component.GetProperties(ics.ComponentPropertyAttendee)
	if len(properties) == 0 {
		return nil
	}
	attendees := make([]string, 0, len(properties))
	seen := make(map[string]struct{}, len(properties))
	for _, property := range properties {
		value := strings.TrimSpace(property.Value)
		if strings.HasPrefix(strings.ToLower(value), "mailto:") {
			value = strings.TrimSpace(value[len("mailto:"):])
		}
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		if len(attendees) < 50 {
			attendees = append(attendees, value)
		}
	}
	return attendees
}

func stableCalendarKey(parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		_, _ = hash.Write([]byte(part))
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func insertImportedCalendarEvents(ctx context.Context, tx *sql.Tx, subscriptionID, calendarID, accountID string, events []importedCalendarEvent, now time.Time) error {
	if len(events) == 0 {
		return nil
	}
	statement, err := tx.PrepareContext(ctx, `INSERT INTO calendar_subscription_events(
		id, subscription_id, calendar_id, account_id, uid, occurrence_key,
		title, location, starts_at, ends_at, all_day, attendees, notes, content_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer statement.Close()
	for _, event := range events {
		id, err := security.NewID("cev")
		if err != nil {
			return err
		}
		if _, err := statement.ExecContext(ctx,
			id, subscriptionID, calendarID, accountID, event.UID, event.OccurrenceKey,
			event.Title, event.Location, formatTime(event.StartsAt), formatTime(event.EndsAt),
			boolInt(event.AllDay), encodeJSON(event.Attendees), event.Notes, formatTime(now),
		); err != nil {
			return err
		}
	}
	return nil
}

func replaceImportedCalendarEvents(ctx context.Context, tx *sql.Tx, subscriptionID, calendarID, accountID string, events []importedCalendarEvent, now time.Time) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM calendar_subscription_events WHERE subscription_id = ?", subscriptionID); err != nil {
		return err
	}
	return insertImportedCalendarEvents(ctx, tx, subscriptionID, calendarID, accountID, events, now)
}

func calendarSubscriptionErrorCode(err error) string {
	if appErr, ok := apperrors.As(err); ok {
		return appErr.Code
	}
	return "ICS_FETCH_FAILED"
}

func (s *Service) runCalendarSubscriptionWorker(ctx context.Context) {
	ticker := time.NewTicker(calendarWorkerTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.syncDueCalendarSubscriptions(ctx)
		}
	}
}

func (s *Service) syncDueCalendarSubscriptions(ctx context.Context) {
	cutoff := formatTime(s.clock().Add(-calendarRefreshPeriod))
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, owner_user_id
		FROM calendar_subscriptions
		WHERE enabled = 1 AND (last_synced_at = '' OR last_synced_at < ?)`, cutoff)
	if err != nil {
		return
	}
	type dueSubscription struct {
		id    string
		owner string
	}
	var due []dueSubscription
	for rows.Next() {
		var item dueSubscription
		if rows.Scan(&item.id, &item.owner) == nil {
			due = append(due, item)
		}
	}
	_ = rows.Close()
	for _, item := range due {
		if ctx.Err() != nil {
			return
		}
		principal := model.Principal{Kind: "user", ID: item.owner, OwnerID: item.owner}
		_, _ = s.SyncCalendarSubscription(ctx, principal, item.id)
	}
}
