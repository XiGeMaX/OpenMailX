package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

const (
	maxAIDailyRange         = 48 * time.Hour
	maxAIDailyThreads       = 80
	maxAIDailyMessages      = 12
	maxAIDailyBodyRunes     = 24000
	maxAIDailySnapshotRunes = maxAIContentRunes
	maxAIDailyDateLabel     = 80
)

type aiDailyMailboxSnapshot struct {
	DateLabel   string         `json:"date_label"`
	Since       string         `json:"since"`
	Until       string         `json:"until"`
	GeneratedAt string         `json:"generated_at"`
	Emails      []aiDailyEmail `json:"emails"`
}

type aiDailyEmail struct {
	Account        string              `json:"account"`
	Subject        string              `json:"subject"`
	Participants   []model.Participant `json:"participants"`
	UnreadCount    int                 `json:"unread_count"`
	Flagged        bool                `json:"flagged"`
	HasAttachments bool                `json:"has_attachments"`
	Messages       []aiDailyMessage    `json:"messages"`
}

type aiDailyMessage struct {
	From           model.Participant   `json:"from"`
	To             []model.Participant `json:"to"`
	ReceivedAt     string              `json:"received_at"`
	IsUnread       bool                `json:"is_unread"`
	IsFlagged      bool                `json:"is_flagged"`
	HasAttachments bool                `json:"has_attachments"`
	Body           string              `json:"body"`
}

type aiDailyVisualSummary struct {
	Title      string                `json:"title"`
	Subtitle   string                `json:"subtitle"`
	Overview   string                `json:"overview"`
	Highlights []aiDailyVisualPoint  `json:"highlights"`
	Actions    []aiDailyVisualAction `json:"actions"`
	Closing    string                `json:"closing"`
}

type aiDailyVisualPoint struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type aiDailyVisualAction struct {
	Task  string `json:"task"`
	When  string `json:"when"`
	Owner string `json:"owner"`
}

func (s *Service) RunAIDailySummary(
	ctx context.Context,
	principal model.Principal,
	input AIAssistantDailySummaryInput,
) (AIAssistantActionResult, error) {
	config, err := s.enabledAIAssistantConfig(ctx, principal)
	if err != nil {
		return AIAssistantActionResult{}, err
	}
	if !aiAssistantFeatures(config).DailySummary {
		return AIAssistantActionResult{}, apperrors.New(409, "AI_FEATURE_DISABLED", "Enable the daily summary feature before using it.")
	}
	format := strings.ToLower(strings.TrimSpace(input.Format))
	if format == "" {
		format = "text"
	}
	if format != "text" && format != "visual" {
		return AIAssistantActionResult{}, invalidField("format", "Choose text or visual daily summary.")
	}
	if strings.TrimSpace(input.OutputLanguage) != "" {
		if _, ok := resolveAILanguage(input.OutputLanguage); !ok {
			return AIAssistantActionResult{}, invalidField(
				"outputLanguage",
				"Choose a supported output language.",
			)
		}
	}
	since, until, err := parseAIDailyRange(input.Since, input.Until)
	if err != nil {
		return AIAssistantActionResult{}, err
	}
	dateLabel := strings.TrimSpace(input.DateLabel)
	if utf8.RuneCountInString(dateLabel) > maxAIDailyDateLabel {
		return AIAssistantActionResult{}, invalidField("dateLabel", "The daily summary date label is too long.")
	}
	if dateLabel == "" {
		dateLabel = since.Format("2006-01-02")
	}
	snapshot, err := s.loadAIDailyMailbox(ctx, principal, since, until, dateLabel)
	if err != nil {
		return AIAssistantActionResult{}, err
	}
	if len(snapshot.Emails) == 0 {
		return AIAssistantActionResult{}, apperrors.New(409, "AI_NO_DAILY_MAIL", "No inbox messages were found for this summary period.")
	}
	mailboxData := encodeAIDailyMailbox(snapshot)
	if mailboxData == `{"emails":[]}` {
		return AIAssistantActionResult{}, apperrors.New(409, "AI_NO_DAILY_MAIL", "No inbox messages were found for this summary period.")
	}
	systemPrompt, userPrompt, ok := buildAIDailySummaryPrompt(
		format,
		mailboxData,
		input.Locale,
		input.OutputLanguage,
	)
	if !ok {
		return AIAssistantActionResult{}, invalidField("format", "Choose text or visual daily summary.")
	}
	started := time.Now()
	text, err := s.completeAI(ctx, config, []aiMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}, maxAIActionTokens, aiRequestTimeout, false)
	if err != nil {
		s.audit(ctx, principal, "ai.action.daily_summary", "ai_assistant", format, "failed", "")
		return AIAssistantActionResult{}, aiProviderActionError(err)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return AIAssistantActionResult{}, apperrors.New(502, "AI_EMPTY_RESPONSE", "The configured AI provider returned an empty response.")
	}
	if format == "visual" {
		text, err = normalizeAIDailyVisualSummary(text)
		if err != nil {
			s.audit(ctx, principal, "ai.action.daily_summary", "ai_assistant", format, "failed", "")
			return AIAssistantActionResult{}, apperrors.New(502, "AI_INVALID_RESPONSE", "The configured AI provider returned an unexpected daily summary format.")
		}
	}
	s.audit(ctx, principal, "ai.action.daily_summary", "ai_assistant", format, "succeeded", "")
	return AIAssistantActionResult{
		Action:    "daily_summary",
		Content:   text,
		Model:     config.Model,
		LatencyMS: time.Since(started).Milliseconds(),
	}, nil
}

func parseAIDailyRange(rawSince, rawUntil string) (time.Time, time.Time, error) {
	since, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rawSince))
	if err != nil {
		return time.Time{}, time.Time{}, invalidField("since", "Enter a valid daily summary start time.")
	}
	until, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rawUntil))
	if err != nil || !until.After(since) || until.Sub(since) > maxAIDailyRange {
		return time.Time{}, time.Time{}, invalidField("until", "The daily summary period must be between zero and 48 hours.")
	}
	return since, until, nil
}

func (s *Service) loadAIDailyMailbox(
	ctx context.Context,
	principal model.Principal,
	since, until time.Time,
	dateLabel string,
) (aiDailyMailboxSnapshot, error) {
	snapshot := aiDailyMailboxSnapshot{
		DateLabel:   dateLabel,
		Since:       formatTime(since),
		Until:       formatTime(until),
		GeneratedAt: formatTime(s.clock()),
		Emails:      []aiDailyEmail{},
	}
	page, err := s.ListThreads(ctx, principal, ThreadListInput{Role: "inbox", Limit: 100})
	if err != nil {
		return aiDailyMailboxSnapshot{}, err
	}
	accounts, err := s.ListAccounts(ctx, principal)
	if err != nil {
		return aiDailyMailboxSnapshot{}, err
	}
	accountNames := make(map[string]string, len(accounts))
	for _, account := range accounts {
		accountNames[account.ID] = account.Name
	}
	for _, thread := range page.Items {
		if len(snapshot.Emails) >= maxAIDailyThreads {
			break
		}
		if thread.ContentAt.Before(since) || !thread.ContentAt.Before(until) {
			continue
		}
		detail, err := s.GetThread(ctx, principal, thread.ID)
		if err != nil {
			return aiDailyMailboxSnapshot{}, err
		}
		email := aiDailyEmail{
			Account:        accountNames[thread.AccountID],
			Subject:        thread.Subject,
			Participants:   []model.Participant{},
			UnreadCount:    thread.UnreadCount,
			Flagged:        thread.IsFlagged,
			HasAttachments: thread.HasAttachments,
			Messages:       []aiDailyMessage{},
		}
		bodyBudget := maxAIDailyBodyRunes
		for _, message := range detail.Messages {
			if len(email.Messages) >= maxAIDailyMessages {
				break
			}
			if message.ReceivedAt.Before(since) || !message.ReceivedAt.Before(until) {
				continue
			}
			body := truncateAIRunes(strings.TrimSpace(message.Body), min(bodyBudget, maxAIDailyBodyRunes/2))
			bodyRunes := utf8.RuneCountInString(body)
			if bodyRunes == 0 {
				continue
			}
			bodyBudget -= bodyRunes
			email.Messages = append(email.Messages, aiDailyMessage{
				From:           message.From,
				To:             message.To,
				ReceivedAt:     formatTime(message.ReceivedAt),
				IsUnread:       !message.IsRead && !message.IsDraft,
				IsFlagged:      message.IsFlagged,
				HasAttachments: len(message.Attachments) > 0,
				Body:           body,
			})
			if bodyBudget <= 0 {
				break
			}
		}
		if len(email.Messages) == 0 {
			continue
		}
		email.Participants = append(email.Participants, detail.Thread.Participants...)
		snapshot.Emails = append(snapshot.Emails, email)
	}
	return snapshot, nil
}

func encodeAIDailyMailbox(snapshot aiDailyMailboxSnapshot) string {
	for len(snapshot.Emails) > 0 {
		plain, err := json.Marshal(snapshot)
		if err != nil {
			return `{"emails":[]}`
		}
		if utf8.RuneCount(plain) <= maxAIDailySnapshotRunes {
			return string(plain)
		}
		if len(snapshot.Emails) > 1 {
			snapshot.Emails = snapshot.Emails[:len(snapshot.Emails)-1]
			continue
		}
		email := &snapshot.Emails[0]
		if len(email.Messages) > 1 {
			email.Messages = email.Messages[:len(email.Messages)-1]
			continue
		}
		if len(email.Messages) == 1 {
			bodyRunes := []rune(email.Messages[0].Body)
			if len(bodyRunes) > 500 {
				email.Messages[0].Body = truncateAIRunes(string(bodyRunes[:len(bodyRunes)/2]), len(bodyRunes)/2)
				continue
			}
		}
		snapshot.Emails = nil
	}
	return `{"emails":[]}`
}

func truncateAIRunes(value string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return strings.TrimSpace(string(runes[:limit])) + "…"
}

func normalizeAIDailyVisualSummary(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if start := strings.Index(trimmed, "{"); start >= 0 {
		if end := strings.LastIndex(trimmed, "}"); end > start {
			trimmed = trimmed[start : end+1]
		}
	}
	var summary aiDailyVisualSummary
	if err := json.Unmarshal([]byte(trimmed), &summary); err != nil {
		return "", err
	}
	summary.Title = compactAIVisualText(summary.Title, 90)
	summary.Subtitle = compactAIVisualText(summary.Subtitle, 120)
	summary.Overview = compactAIVisualText(summary.Overview, 360)
	summary.Closing = compactAIVisualText(summary.Closing, 180)
	if summary.Title == "" || summary.Overview == "" || len(summary.Highlights) == 0 || len(summary.Highlights) > 5 || len(summary.Actions) > 5 {
		return "", errors.New("invalid daily visual summary shape")
	}
	for index := range summary.Highlights {
		summary.Highlights[index].Label = compactAIVisualText(summary.Highlights[index].Label, 28)
		summary.Highlights[index].Text = compactAIVisualText(summary.Highlights[index].Text, 180)
		if summary.Highlights[index].Label == "" || summary.Highlights[index].Text == "" {
			return "", errors.New("invalid daily visual highlight")
		}
	}
	for index := range summary.Actions {
		summary.Actions[index].Task = compactAIVisualText(summary.Actions[index].Task, 180)
		summary.Actions[index].When = compactAIVisualText(summary.Actions[index].When, 90)
		summary.Actions[index].Owner = compactAIVisualText(summary.Actions[index].Owner, 70)
		if summary.Actions[index].Task == "" {
			return "", errors.New("invalid daily visual action")
		}
	}
	plain, err := json.Marshal(summary)
	if err != nil {
		return "", fmt.Errorf("encoding daily visual summary: %w", err)
	}
	return string(plain), nil
}

func compactAIVisualText(value string, limit int) string {
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return strings.TrimSpace(string(runes[:limit]))
}
