package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

const (
	aiReasoningOff    = "off"
	aiReasoningLow    = "low"
	aiReasoningMedium = "medium"
	aiReasoningHigh   = "high"

	maxAIContentRunes     = 60000
	maxAIProviderBodySize = 4 << 20
	maxAIActionTokens     = 4096
	aiRequestTimeout      = 2 * time.Minute
	aiTestTimeout         = 25 * time.Second
)

type AIAssistantConfigInput struct {
	Enabled         bool                 `json:"enabled"`
	Provider        string               `json:"provider"`
	BaseURL         string               `json:"baseUrl"`
	Model           string               `json:"model"`
	APIKey          string               `json:"apiKey,omitempty"`
	ClearAPIKey     bool                 `json:"clearApiKey,omitempty"`
	ReasoningEffort string               `json:"reasoningEffort"`
	Features        *AIAssistantFeatures `json:"features,omitempty"`
}

type AIAssistantFeatures struct {
	AutoSummary      bool `json:"autoSummary"`
	Polish           bool `json:"polish"`
	Translate        bool `json:"translate"`
	DailySummary     bool `json:"dailySummary"`
	SpamFilter       bool `json:"spamFilter"`
	AttachmentFilter bool `json:"attachmentFilter"`
}

type AIAssistantConfig struct {
	Enabled          bool                `json:"enabled"`
	Provider         string              `json:"provider"`
	BaseURL          string              `json:"baseUrl"`
	Model            string              `json:"model"`
	APIKeyConfigured bool                `json:"apiKeyConfigured"`
	ReasoningEffort  string              `json:"reasoningEffort"`
	Features         AIAssistantFeatures `json:"features"`
	UpdatedAt        *time.Time          `json:"updatedAt,omitempty"`
}

type storedAIAssistantConfig struct {
	Enabled         bool                 `json:"enabled"`
	Provider        string               `json:"provider"`
	BaseURL         string               `json:"baseUrl"`
	Model           string               `json:"model"`
	APIKey          string               `json:"apiKey,omitempty"`
	ReasoningEffort string               `json:"reasoningEffort"`
	Features        *AIAssistantFeatures `json:"features,omitempty"`
}

type AIAssistantActionInput struct {
	Action         string `json:"action"`
	Content        string `json:"content"`
	Subject        string `json:"subject,omitempty"`
	Context        string `json:"context,omitempty"`
	TargetLanguage string `json:"targetLanguage,omitempty"`
	OutputLanguage string `json:"outputLanguage,omitempty"`
	Style          string `json:"style,omitempty"`
}

type AIAssistantDailySummaryInput struct {
	Format         string `json:"format"`
	Since          string `json:"since"`
	Until          string `json:"until"`
	Locale         string `json:"locale,omitempty"`
	OutputLanguage string `json:"outputLanguage,omitempty"`
	DateLabel      string `json:"dateLabel,omitempty"`
}

type AIAssistantActionResult struct {
	Action    string `json:"action"`
	Content   string `json:"content"`
	Model     string `json:"model"`
	LatencyMS int64  `json:"latencyMs"`
}

type AIAssistantTestResult struct {
	OK        bool   `json:"ok"`
	Model     string `json:"model"`
	LatencyMS int64  `json:"latencyMs"`
	Message   string `json:"message,omitempty"`
}

type aiUpstreamError struct {
	StatusCode int
	Message    string
}

func (e *aiUpstreamError) Error() string {
	return fmt.Sprintf("AI provider returned %d: %s", e.StatusCode, e.Message)
}

func defaultAIAssistantConfig() storedAIAssistantConfig {
	features := defaultAIAssistantFeatures()
	return storedAIAssistantConfig{
		Provider:        "openai",
		BaseURL:         "https://api.openai.com/v1",
		Model:           "gpt-5-mini",
		ReasoningEffort: aiReasoningMedium,
		Features:        &features,
	}
}

func defaultAIAssistantFeatures() AIAssistantFeatures {
	return AIAssistantFeatures{
		AutoSummary:      false,
		Polish:           true,
		Translate:        true,
		DailySummary:     true,
		SpamFilter:       false,
		AttachmentFilter: false,
	}
}

func aiAssistantFeatures(config storedAIAssistantConfig) AIAssistantFeatures {
	if config.Features == nil {
		return defaultAIAssistantFeatures()
	}
	return *config.Features
}

func (s *Service) GetAIAssistantConfig(ctx context.Context, principal model.Principal) (AIAssistantConfig, error) {
	if principal.Kind != "user" {
		return AIAssistantConfig{}, apperrors.ErrForbidden
	}
	config, found, updatedAt, err := s.loadAIAssistantConfig(ctx, ownerID(principal))
	if err != nil {
		return AIAssistantConfig{}, err
	}
	if !found {
		config = defaultAIAssistantConfig()
	}
	return publicAIAssistantConfig(config, updatedAt), nil
}

func (s *Service) UpdateAIAssistantConfig(ctx context.Context, principal model.Principal, input AIAssistantConfigInput) (AIAssistantConfig, error) {
	if principal.Kind != "user" {
		return AIAssistantConfig{}, apperrors.ErrForbidden
	}
	config, _, _, err := s.mergeAIAssistantConfig(ctx, ownerID(principal), input, false)
	if err != nil {
		return AIAssistantConfig{}, err
	}
	if err := validateAIAssistantConfig(config); err != nil {
		return AIAssistantConfig{}, err
	}
	plain, err := json.Marshal(config)
	if err != nil {
		return AIAssistantConfig{}, fmt.Errorf("encoding AI assistant config: %w", err)
	}
	sealed, err := s.store.SealSecret(plain)
	if err != nil {
		return AIAssistantConfig{}, fmt.Errorf("sealing AI assistant config: %w", err)
	}
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO ai_assistant_configs(owner_user_id, config_cipher, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(owner_user_id) DO UPDATE SET config_cipher = excluded.config_cipher, updated_at = excluded.updated_at`,
		ownerID(principal), sealed, formatTime(now)); err != nil {
		return AIAssistantConfig{}, fmt.Errorf("saving AI assistant config: %w", err)
	}
	s.audit(ctx, principal, "ai.config.update", "ai_assistant", "default", "succeeded", "")
	return publicAIAssistantConfig(config, &now), nil
}

func (s *Service) TestAIAssistant(ctx context.Context, principal model.Principal, input AIAssistantConfigInput) (AIAssistantTestResult, error) {
	if principal.Kind != "user" {
		return AIAssistantTestResult{}, apperrors.ErrForbidden
	}
	config, _, _, err := s.mergeAIAssistantConfig(ctx, ownerID(principal), input, true)
	if err != nil {
		return AIAssistantTestResult{}, err
	}
	if err := validateAIAssistantRequestConfig(config); err != nil {
		return AIAssistantTestResult{}, err
	}
	started := time.Now()
	text, err := s.completeAI(ctx, config, []aiMessage{
		{Role: "system", Content: "You are checking whether an OpenAI-compatible chat completion endpoint is available."},
		{Role: "user", Content: "Reply with OK."},
	}, 32, aiTestTimeout, true)
	result := AIAssistantTestResult{
		Model:     config.Model,
		LatencyMS: time.Since(started).Milliseconds(),
	}
	if err != nil {
		result.Message = aiTestFailureMessage(err, config.APIKey)
		s.audit(ctx, principal, "ai.config.test", "ai_assistant", "default", "failed", "")
		return result, nil
	}
	if text == "" {
		result.Message = "The provider returned an empty response."
		s.audit(ctx, principal, "ai.config.test", "ai_assistant", "default", "failed", "")
		return result, nil
	}
	result.OK = true
	s.audit(ctx, principal, "ai.config.test", "ai_assistant", "default", "succeeded", "")
	return result, nil
}

func (s *Service) RunAIAssistantAction(ctx context.Context, principal model.Principal, input AIAssistantActionInput) (AIAssistantActionResult, error) {
	config, err := s.enabledAIAssistantConfig(ctx, principal)
	if err != nil {
		return AIAssistantActionResult{}, err
	}
	action := strings.ToLower(strings.TrimSpace(input.Action))
	content := strings.TrimSpace(input.Content)
	if content == "" || utf8.RuneCountInString(content) > maxAIContentRunes {
		return AIAssistantActionResult{}, invalidField("content", "Enter content to process.")
	}
	features := aiAssistantFeatures(config)
	switch action {
	case "polish":
		if !features.Polish {
			return AIAssistantActionResult{}, apperrors.New(409, "AI_FEATURE_DISABLED", "Enable the polish feature before using it.")
		}
	case "translate":
		if !features.Translate {
			return AIAssistantActionResult{}, apperrors.New(409, "AI_FEATURE_DISABLED", "Enable the translate feature before using it.")
		}
	}
	if err := validateAIActionOptions(action, input); err != nil {
		return AIAssistantActionResult{}, err
	}
	systemPrompt, userPrompt, ok := buildAIActionPrompt(action, content, input)
	if !ok {
		return AIAssistantActionResult{}, invalidField("action", "Choose a supported AI assistant action.")
	}
	started := time.Now()
	text, err := s.completeAI(ctx, config, []aiMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}, maxAIActionTokens, aiRequestTimeout, false)
	if err != nil {
		s.audit(ctx, principal, "ai.action."+action, "ai_assistant", action, "failed", "")
		return AIAssistantActionResult{}, aiProviderActionError(err)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return AIAssistantActionResult{}, apperrors.New(502, "AI_EMPTY_RESPONSE", "The configured AI provider returned an empty response.")
	}
	s.audit(ctx, principal, "ai.action."+action, "ai_assistant", action, "succeeded", "")
	return AIAssistantActionResult{
		Action:    action,
		Content:   text,
		Model:     config.Model,
		LatencyMS: time.Since(started).Milliseconds(),
	}, nil
}

func aiProviderActionError(err error) error {
	var upstream *aiUpstreamError
	if errors.As(err, &upstream) {
		return apperrors.WithDetails(
			apperrors.New(502, "AI_PROVIDER_ERROR", "The configured AI provider could not complete the request."),
			map[string]any{
				"providerStatus":  upstream.StatusCode,
				"providerMessage": upstream.Message,
			},
		)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return apperrors.New(504, "AI_PROVIDER_TIMEOUT", "The configured AI provider did not respond in time.")
	}
	return apperrors.New(502, "AI_PROVIDER_ERROR", "The configured AI provider could not be reached.")
}

func (s *Service) enabledAIAssistantConfig(ctx context.Context, principal model.Principal) (storedAIAssistantConfig, error) {
	if principal.Kind != "user" {
		return storedAIAssistantConfig{}, apperrors.ErrForbidden
	}
	config, found, _, err := s.loadAIAssistantConfig(ctx, ownerID(principal))
	if err != nil {
		return storedAIAssistantConfig{}, err
	}
	if !found || !config.Enabled {
		return storedAIAssistantConfig{}, apperrors.New(409, "AI_NOT_CONFIGURED", "Enable and save the AI assistant before using it.")
	}
	if err := validateAIAssistantRequestConfig(config); err != nil {
		return storedAIAssistantConfig{}, err
	}
	return config, nil
}

func (s *Service) loadAIAssistantConfig(ctx context.Context, owner string) (storedAIAssistantConfig, bool, *time.Time, error) {
	var sealed []byte
	var updatedRaw string
	err := s.store.DB().QueryRowContext(ctx, `SELECT config_cipher, updated_at
		FROM ai_assistant_configs WHERE owner_user_id = ?`, owner).Scan(&sealed, &updatedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return storedAIAssistantConfig{}, false, nil, nil
	}
	if err != nil {
		return storedAIAssistantConfig{}, false, nil, fmt.Errorf("loading AI assistant config: %w", err)
	}
	plain, err := s.store.OpenSecret(sealed)
	if err != nil {
		return storedAIAssistantConfig{}, false, nil, fmt.Errorf("opening AI assistant config: %w", err)
	}
	var config storedAIAssistantConfig
	if err := json.Unmarshal(plain, &config); err != nil {
		return storedAIAssistantConfig{}, false, nil, fmt.Errorf("decoding AI assistant config: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, updatedRaw)
	if err != nil {
		return storedAIAssistantConfig{}, false, nil, nil
	}
	return config, true, &updatedAt, nil
}

func (s *Service) mergeAIAssistantConfig(ctx context.Context, owner string, input AIAssistantConfigInput, forTest bool) (storedAIAssistantConfig, bool, *time.Time, error) {
	existing, found, updatedAt, err := s.loadAIAssistantConfig(ctx, owner)
	if err != nil {
		return storedAIAssistantConfig{}, false, nil, err
	}
	if !found {
		existing = defaultAIAssistantConfig()
	}
	config := storedAIAssistantConfig{
		Enabled:         input.Enabled,
		Provider:        strings.TrimSpace(input.Provider),
		BaseURL:         strings.TrimRight(strings.TrimSpace(input.BaseURL), "/"),
		Model:           strings.TrimSpace(input.Model),
		APIKey:          strings.TrimSpace(input.APIKey),
		ReasoningEffort: normalizeAIReasoningEffort(input.ReasoningEffort),
		Features:        existing.Features,
	}
	if config.Provider == "" {
		config.Provider = "custom"
	}
	if forTest {
		config.Enabled = true
	}
	if config.ReasoningEffort == "" {
		config.ReasoningEffort = existing.ReasoningEffort
		if config.ReasoningEffort == "" {
			config.ReasoningEffort = aiReasoningMedium
		}
	}
	if input.Features != nil {
		features := *input.Features
		config.Features = &features
	} else if config.Features == nil {
		features := defaultAIAssistantFeatures()
		config.Features = &features
	} else {
		features := *config.Features
		config.Features = &features
	}
	if input.ClearAPIKey {
		config.APIKey = ""
	} else if config.APIKey == "" {
		if sameAIEndpoint(existing.BaseURL, config.BaseURL) {
			config.APIKey = existing.APIKey
		}
	}
	if len(config.APIKey) > 16<<10 {
		return storedAIAssistantConfig{}, false, nil, invalidField("apiKey", "The API key is too long.")
	}
	return config, found, updatedAt, nil
}

func sameAIEndpoint(left, right string) bool {
	a, err := url.Parse(strings.TrimRight(strings.TrimSpace(left), "/"))
	if err != nil {
		return false
	}
	b, err := url.Parse(strings.TrimRight(strings.TrimSpace(right), "/"))
	if err != nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Host, b.Host) &&
		strings.TrimRight(a.EscapedPath(), "/") == strings.TrimRight(b.EscapedPath(), "/")
}

func normalizeAIReasoningEffort(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case aiReasoningOff, aiReasoningLow, aiReasoningMedium, aiReasoningHigh:
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

func validateAIAssistantConfig(config storedAIAssistantConfig) error {
	if config.Provider == "" || len(config.Provider) > 80 {
		return invalidField("provider", "Choose an AI provider.")
	}
	if config.ReasoningEffort == "" {
		return invalidField("reasoningEffort", "Choose a reasoning effort level.")
	}
	if config.BaseURL != "" {
		if err := validateAIBaseURL(config.BaseURL); err != nil {
			return err
		}
	}
	if len(config.Model) > 200 {
		return invalidField("model", "The model name is too long.")
	}
	if !config.Enabled {
		return nil
	}
	if config.BaseURL == "" {
		return invalidField("baseUrl", "Enter an API base URL.")
	}
	if config.Model == "" {
		return invalidField("model", "Enter a model name.")
	}
	return nil
}

func validateAIAssistantRequestConfig(config storedAIAssistantConfig) error {
	config.Enabled = true
	return validateAIAssistantConfig(config)
}

func validateAIBaseURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return invalidField("baseUrl", "Enter a valid API base URL without credentials, query parameters, or fragments.")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return invalidField("baseUrl", "The API base URL must use HTTP or HTTPS.")
	}
	return nil
}

func publicAIAssistantConfig(config storedAIAssistantConfig, updatedAt *time.Time) AIAssistantConfig {
	return AIAssistantConfig{
		Enabled:          config.Enabled,
		Provider:         config.Provider,
		BaseURL:          config.BaseURL,
		Model:            config.Model,
		APIKeyConfigured: config.APIKey != "",
		ReasoningEffort:  config.ReasoningEffort,
		Features:         aiAssistantFeatures(config),
		UpdatedAt:        updatedAt,
	}
}

type aiMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (s *Service) completeAI(
	ctx context.Context,
	config storedAIAssistantConfig,
	messages []aiMessage,
	maxTokens int,
	timeout time.Duration,
	forceOff bool,
) (string, error) {
	payload := map[string]any{
		"model":    config.Model,
		"messages": messages,
		"stream":   false,
	}
	if aiProviderFlavor(config) == "openai" {
		payload["max_completion_tokens"] = maxTokens
	} else {
		payload["max_tokens"] = maxTokens
	}
	applyAIReasoning(payload, config, forceOff)
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encoding AI request: %w", err)
	}
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, aiCompletionURL(config.BaseURL), bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("creating AI request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if config.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+config.APIKey)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxAIProviderBodySize))
	if err != nil {
		return "", fmt.Errorf("reading AI response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", &aiUpstreamError{
			StatusCode: response.StatusCode,
			Message:    sanitizeAIProviderMessage(extractAIProviderMessage(responseBody), config.APIKey),
		}
	}
	var completion struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &completion); err != nil {
		return "", fmt.Errorf("decoding AI response: %w", err)
	}
	if len(completion.Choices) == 0 {
		return "", nil
	}
	return decodeAIMessageContent(completion.Choices[0].Message.Content), nil
}

func aiCompletionURL(baseURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	parsed, err := url.Parse(trimmed)
	if err == nil && strings.HasSuffix(strings.TrimRight(parsed.Path, "/"), "/chat/completions") {
		return trimmed
	}
	return trimmed + "/chat/completions"
}

func aiProviderFlavor(config storedAIAssistantConfig) string {
	provider := strings.ToLower(strings.TrimSpace(config.Provider))
	host := ""
	if parsed, err := url.Parse(config.BaseURL); err == nil {
		host = strings.ToLower(parsed.Hostname())
	}
	switch {
	case provider == "openrouter" || strings.Contains(host, "openrouter.ai"):
		return "openrouter"
	case provider == "qwen" || provider == "dashscope" || strings.Contains(host, "dashscope.aliyuncs.com"):
		return "qwen"
	case provider == "deepseek" || strings.Contains(host, "deepseek.com"):
		return "deepseek"
	case provider == "openai" || host == "api.openai.com":
		return "openai"
	default:
		return provider
	}
}

func applyAIReasoning(payload map[string]any, config storedAIAssistantConfig, forceOff bool) {
	effort := normalizeAIReasoningEffort(config.ReasoningEffort)
	if effort == "" {
		effort = aiReasoningMedium
	}
	if forceOff {
		effort = aiReasoningOff
	}
	flavor := aiProviderFlavor(config)
	switch flavor {
	case "openrouter":
		if effort == aiReasoningOff {
			payload["reasoning"] = map[string]any{"enabled": false}
		} else {
			payload["reasoning"] = map[string]any{"effort": effort}
		}
	case "qwen":
		payload["enable_thinking"] = effort != aiReasoningOff
		if effort != aiReasoningOff {
			budgets := map[string]int{aiReasoningLow: 1024, aiReasoningMedium: 4096, aiReasoningHigh: 8192}
			payload["thinking_budget"] = budgets[effort]
		}
	case "deepseek":
		if effort == aiReasoningOff {
			payload["thinking"] = map[string]string{"type": "disabled"}
		} else {
			payload["thinking"] = map[string]string{"type": "enabled"}
			payload["reasoning_effort"] = effort
		}
	case "openai":
		if effort != aiReasoningOff {
			payload["reasoning_effort"] = effort
		}
	default:
		if effort != aiReasoningOff {
			payload["reasoning_effort"] = effort
		}
	}
}

func extractAIProviderMessage(body []byte) string {
	var envelope struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(body, &envelope) == nil {
		if len(envelope.Error) > 0 {
			var nested struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(envelope.Error, &nested) == nil && nested.Message != "" {
				return strings.TrimSpace(nested.Message)
			}
			var text string
			if json.Unmarshal(envelope.Error, &text) == nil && text != "" {
				return strings.TrimSpace(text)
			}
		}
		if envelope.Message != "" {
			return strings.TrimSpace(envelope.Message)
		}
	}
	text := strings.TrimSpace(string(body))
	if len(text) > 500 {
		text = text[:500]
	}
	return text
}

func sanitizeAIProviderMessage(message, apiKey string) string {
	message = strings.TrimSpace(message)
	if apiKey != "" {
		message = strings.ReplaceAll(message, apiKey, "[redacted]")
	}
	runes := []rune(message)
	if len(runes) > 300 {
		message = string(runes[:300])
	}
	if message == "" {
		return "The provider returned an error without details."
	}
	return message
}

func decodeAIMessageContent(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var builder strings.Builder
	for _, part := range parts {
		if part.Text != "" {
			if builder.Len() > 0 {
				builder.WriteString("\n")
			}
			builder.WriteString(part.Text)
		}
	}
	return builder.String()
}

func aiTestFailureMessage(err error, apiKey string) string {
	var upstream *aiUpstreamError
	if errors.As(err, &upstream) {
		return sanitizeAIProviderMessage(upstream.Message, apiKey)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "The provider did not respond before the connection test timed out."
	}
	return "Could not reach the configured API base URL. Check the URL, network connection, and API key."
}
