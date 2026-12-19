package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

const (
	translationProviderMyMemory  = "mymemory"
	translationProviderMicrosoft = "microsoft"

	maxTranslationContentRunes     = 50000
	maxTranslationProviderBodySize = 1 << 20
	translationRequestTimeout      = 30 * time.Second
	translationTestTimeout         = 15 * time.Second
	myMemoryChunkBytes             = 450
	myMemoryMaxChunks              = 16
	myMemoryConcurrency            = 4
	defaultTranslationRetention    = 24
	maxTranslationRetentionHours   = 365 * 24
)

type translationProviderEndpoints struct {
	myMemory  string
	microsoft string
}

func defaultTranslationProviderEndpoints() translationProviderEndpoints {
	return translationProviderEndpoints{
		myMemory:  "https://api.mymemory.translated.net/get",
		microsoft: "https://edge.microsoft.com/translate/translatetext",
	}
}

type TranslationConfigInput struct {
	Enabled                        bool   `json:"enabled"`
	Provider                       string `json:"provider"`
	ResultLanguage                 string `json:"resultLanguage"`
	ResultLanguageFollowsInterface *bool  `json:"resultLanguageFollowsInterface,omitempty"`
	SaveResults                    bool   `json:"saveResults"`
	ResultRetentionHours           int    `json:"resultRetentionHours"`
	// Deprecated wire fields remain accepted so older clients do not break.
	MicrosoftAPIKey      string `json:"microsoftApiKey,omitempty"`
	ClearMicrosoftAPIKey bool   `json:"clearMicrosoftApiKey,omitempty"`
	MicrosoftRegion      string `json:"microsoftRegion,omitempty"`
}

type TranslationConfig struct {
	Enabled                        bool       `json:"enabled"`
	Provider                       string     `json:"provider"`
	ResultLanguage                 string     `json:"resultLanguage"`
	ResultLanguageFollowsInterface bool       `json:"resultLanguageFollowsInterface"`
	SaveResults                    bool       `json:"saveResults"`
	ResultRetentionHours           int        `json:"resultRetentionHours"`
	UpdatedAt                      *time.Time `json:"updatedAt,omitempty"`
	// Deprecated compatibility fields: Microsoft translation is credential-free.
	MicrosoftAPIKeyConfigured bool   `json:"microsoftApiKeyConfigured"`
	MicrosoftRegion           string `json:"microsoftRegion"`
}

type storedTranslationConfig struct {
	Enabled                        bool   `json:"enabled"`
	Provider                       string `json:"provider"`
	ResultLanguage                 string `json:"resultLanguage"`
	ResultLanguageFollowsInterface bool   `json:"resultLanguageFollowsInterface"`
	SaveResults                    bool   `json:"saveResults"`
	ResultRetentionHours           int    `json:"resultRetentionHours"`
}

type TranslationActionInput struct {
	Text           string `json:"text"`
	SourceLanguage string `json:"sourceLanguage,omitempty"`
	TargetLanguage string `json:"targetLanguage,omitempty"`
}

type TranslationActionResult struct {
	TranslatedText   string     `json:"translatedText"`
	Provider         string     `json:"provider"`
	SourceLanguage   string     `json:"sourceLanguage,omitempty"`
	TargetLanguage   string     `json:"targetLanguage"`
	DetectedLanguage string     `json:"detectedLanguage,omitempty"`
	LatencyMS        int64      `json:"latencyMs"`
	Cached           bool       `json:"cached"`
	SavedUntil       *time.Time `json:"savedUntil,omitempty"`
}

type savedTranslationResult struct {
	TranslatedText   string `json:"translatedText"`
	SourceLanguage   string `json:"sourceLanguage,omitempty"`
	DetectedLanguage string `json:"detectedLanguage,omitempty"`
}

type TranslationTestResult struct {
	OK        bool   `json:"ok"`
	Provider  string `json:"provider"`
	LatencyMS int64  `json:"latencyMs"`
	ErrorCode string `json:"errorCode,omitempty"`
}

type translationUpstreamError struct {
	StatusCode int
	Code       string
}

func (e *translationUpstreamError) Error() string {
	return fmt.Sprintf("translation provider returned %d (%s)", e.StatusCode, e.Code)
}

func defaultTranslationConfig() storedTranslationConfig {
	return storedTranslationConfig{
		Enabled:                        true,
		Provider:                       translationProviderMicrosoft,
		ResultLanguage:                 "en",
		ResultLanguageFollowsInterface: true,
		ResultRetentionHours:           defaultTranslationRetention,
	}
}

func (s *Service) GetTranslationConfig(
	ctx context.Context,
	principal model.Principal,
) (TranslationConfig, error) {
	if principal.Kind != "user" {
		return TranslationConfig{}, apperrors.ErrForbidden
	}
	config, found, updatedAt, err := s.loadTranslationConfig(ctx, ownerID(principal))
	if err != nil {
		return TranslationConfig{}, err
	}
	if !found {
		config = defaultTranslationConfig()
	}
	return publicTranslationConfig(config, updatedAt), nil
}

func (s *Service) UpdateTranslationConfig(
	ctx context.Context,
	principal model.Principal,
	input TranslationConfigInput,
) (TranslationConfig, error) {
	if principal.Kind != "user" {
		return TranslationConfig{}, apperrors.ErrForbidden
	}
	config, _, _, err := s.mergeTranslationConfig(ctx, ownerID(principal), input)
	if err != nil {
		return TranslationConfig{}, err
	}
	if err := validateTranslationConfig(config); err != nil {
		return TranslationConfig{}, err
	}
	plain, err := json.Marshal(config)
	if err != nil {
		return TranslationConfig{}, fmt.Errorf("encoding translation config: %w", err)
	}
	sealed, err := s.store.SealSecret(plain)
	if err != nil {
		return TranslationConfig{}, fmt.Errorf("sealing translation config: %w", err)
	}
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO translation_configs(owner_user_id, config_cipher, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(owner_user_id) DO UPDATE SET config_cipher = excluded.config_cipher, updated_at = excluded.updated_at`,
		ownerID(principal), sealed, formatTime(now)); err != nil {
		return TranslationConfig{}, fmt.Errorf("saving translation config: %w", err)
	}
	if !config.SaveResults {
		if _, err := s.store.DB().ExecContext(ctx, "DELETE FROM translation_results WHERE owner_user_id = ?", ownerID(principal)); err != nil {
			return TranslationConfig{}, fmt.Errorf("clearing saved translations: %w", err)
		}
	}
	s.audit(ctx, principal, "translation.config.update", "translation", "default", "succeeded", "")
	return publicTranslationConfig(config, &now), nil
}

func (s *Service) TestTranslationProvider(
	ctx context.Context,
	principal model.Principal,
	input TranslationConfigInput,
) (TranslationTestResult, error) {
	if principal.Kind != "user" {
		return TranslationTestResult{}, apperrors.ErrForbidden
	}
	config, _, _, err := s.mergeTranslationConfig(ctx, ownerID(principal), input)
	if err != nil {
		return TranslationTestResult{}, err
	}
	if err := validateTranslationRequestConfig(config); err != nil {
		return TranslationTestResult{}, err
	}
	started := time.Now()
	result := TranslationTestResult{Provider: config.Provider}
	_, _, err = s.translateText(ctx, config, "OpenMailX is ready to translate mail.", "", config.ResultLanguage, translationTestTimeout)
	result.LatencyMS = time.Since(started).Milliseconds()
	if err != nil {
		result.ErrorCode = translationFailureCode(err)
		s.audit(ctx, principal, "translation.config.test", "translation", config.Provider, "failed", "")
		return result, nil
	}
	result.OK = true
	s.audit(ctx, principal, "translation.config.test", "translation", config.Provider, "succeeded", "")
	return result, nil
}

func (s *Service) Translate(
	ctx context.Context,
	principal model.Principal,
	input TranslationActionInput,
) (TranslationActionResult, error) {
	if principal.Kind != "user" {
		return TranslationActionResult{}, apperrors.ErrForbidden
	}
	config, found, _, err := s.loadTranslationConfig(ctx, ownerID(principal))
	if err != nil {
		return TranslationActionResult{}, err
	}
	if !found {
		config = defaultTranslationConfig()
	}
	if !config.Enabled {
		return TranslationActionResult{}, apperrors.New(
			409,
			"TRANSLATION_DISABLED",
			"Enable the translation service before using it.",
		)
	}
	if err := validateTranslationRequestConfig(config); err != nil {
		return TranslationActionResult{}, err
	}
	text := strings.TrimSpace(input.Text)
	if text == "" || utf8.RuneCountInString(text) > maxTranslationContentRunes {
		return TranslationActionResult{}, invalidField("text", "Enter text to translate.")
	}
	targetValue := strings.TrimSpace(input.TargetLanguage)
	if targetValue == "" {
		targetValue = config.ResultLanguage
	}
	target, ok := resolveAILanguage(targetValue)
	if !ok {
		return TranslationActionResult{}, invalidField("targetLanguage", "Choose a supported translation language.")
	}
	sourceKey := ""
	sourceValue := strings.TrimSpace(input.SourceLanguage)
	if sourceValue != "" && !strings.EqualFold(sourceValue, "auto") {
		source, ok := resolveAILanguage(sourceValue)
		if !ok {
			return TranslationActionResult{}, invalidField("sourceLanguage", "Choose a supported source language.")
		}
		sourceKey = source.Key
	}
	cacheKey := translationResultCacheKey(config.Provider, sourceKey, target.Key, text)
	if config.SaveResults {
		if saved, expiresAt := s.loadSavedTranslation(ctx, ownerID(principal), cacheKey); saved != nil {
			s.audit(ctx, principal, "translation.action", "translation", config.Provider, "succeeded", "")
			return TranslationActionResult{
				TranslatedText: saved.TranslatedText, Provider: config.Provider,
				SourceLanguage: saved.SourceLanguage, TargetLanguage: target.Key,
				DetectedLanguage: saved.DetectedLanguage, Cached: true, SavedUntil: expiresAt,
			}, nil
		}
	}
	started := time.Now()
	translated, detected, err := s.translateText(
		ctx,
		config,
		text,
		sourceKey,
		target.Key,
		translationRequestTimeout,
	)
	if err != nil {
		s.audit(ctx, principal, "translation.action", "translation", config.Provider, "failed", "")
		return TranslationActionResult{}, publicTranslationError(err)
	}
	translated = strings.TrimSpace(translated)
	if translated == "" {
		s.audit(ctx, principal, "translation.action", "translation", config.Provider, "failed", "")
		return TranslationActionResult{}, apperrors.New(
			502,
			"TRANSLATION_EMPTY_RESPONSE",
			"The translation provider returned an empty result.",
		)
	}
	s.audit(ctx, principal, "translation.action", "translation", config.Provider, "succeeded", "")
	result := TranslationActionResult{
		TranslatedText:   translated,
		Provider:         config.Provider,
		SourceLanguage:   sourceKey,
		TargetLanguage:   target.Key,
		DetectedLanguage: detected,
		LatencyMS:        time.Since(started).Milliseconds(),
	}
	if config.SaveResults {
		expiresAt, saveErr := s.saveTranslationResult(ctx, ownerID(principal), cacheKey, savedTranslationResult{
			TranslatedText: translated, SourceLanguage: sourceKey, DetectedLanguage: detected,
		}, config.ResultRetentionHours)
		if saveErr != nil {
			return TranslationActionResult{}, saveErr
		}
		result.SavedUntil = &expiresAt
	}
	return result, nil
}

func (s *Service) mergeTranslationConfig(
	ctx context.Context,
	owner string,
	input TranslationConfigInput,
) (storedTranslationConfig, bool, *time.Time, error) {
	existing, found, updatedAt, err := s.loadTranslationConfig(ctx, owner)
	if err != nil {
		return storedTranslationConfig{}, false, nil, err
	}
	if !found {
		existing = defaultTranslationConfig()
	}
	config := storedTranslationConfig{
		Enabled:                        input.Enabled,
		Provider:                       strings.ToLower(strings.TrimSpace(input.Provider)),
		ResultLanguage:                 strings.TrimSpace(input.ResultLanguage),
		ResultLanguageFollowsInterface: existing.ResultLanguageFollowsInterface,
		SaveResults:                    input.SaveResults,
		ResultRetentionHours:           input.ResultRetentionHours,
	}
	if config.Provider == "" {
		config.Provider = existing.Provider
	}
	if config.ResultLanguage == "" {
		config.ResultLanguage = existing.ResultLanguage
		if config.ResultLanguage == "" {
			config.ResultLanguage = defaultTranslationConfig().ResultLanguage
		}
	}
	if config.ResultRetentionHours <= 0 {
		config.ResultRetentionHours = existing.ResultRetentionHours
		if config.ResultRetentionHours <= 0 {
			config.ResultRetentionHours = defaultTranslationRetention
		}
	}
	if input.ResultLanguageFollowsInterface != nil {
		config.ResultLanguageFollowsInterface = *input.ResultLanguageFollowsInterface
	}
	return config, found, updatedAt, nil
}

func (s *Service) loadTranslationConfig(
	ctx context.Context,
	owner string,
) (storedTranslationConfig, bool, *time.Time, error) {
	var sealed []byte
	var updatedRaw string
	err := s.store.DB().QueryRowContext(ctx, `SELECT config_cipher, updated_at
		FROM translation_configs WHERE owner_user_id = ?`, owner).Scan(&sealed, &updatedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return storedTranslationConfig{}, false, nil, nil
	}
	if err != nil {
		return storedTranslationConfig{}, false, nil, fmt.Errorf("loading translation config: %w", err)
	}
	plain, err := s.store.OpenSecret(sealed)
	if err != nil {
		return storedTranslationConfig{}, false, nil, fmt.Errorf("opening translation config: %w", err)
	}
	var config storedTranslationConfig
	if err := json.Unmarshal(plain, &config); err != nil {
		return storedTranslationConfig{}, false, nil, fmt.Errorf("decoding translation config: %w", err)
	}
	if config.ResultRetentionHours <= 0 {
		config.ResultRetentionHours = defaultTranslationRetention
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, updatedRaw)
	if err != nil {
		return storedTranslationConfig{}, false, nil, nil
	}
	return config, true, &updatedAt, nil
}

func validateTranslationConfig(config storedTranslationConfig) error {
	if config.Provider != translationProviderMyMemory &&
		config.Provider != translationProviderMicrosoft {
		return invalidField("provider", "Choose a supported translation provider.")
	}
	if _, ok := resolveAILanguage(config.ResultLanguage); !ok {
		return invalidField("resultLanguage", "Choose a supported result language.")
	}
	if config.ResultRetentionHours < 1 || config.ResultRetentionHours > maxTranslationRetentionHours {
		return invalidField("resultRetentionHours", "Choose a translation retention period between 1 hour and 1 year.")
	}
	return nil
}

func validateTranslationRequestConfig(config storedTranslationConfig) error {
	config.Enabled = true
	return validateTranslationConfig(config)
}

func publicTranslationConfig(
	config storedTranslationConfig,
	updatedAt *time.Time,
) TranslationConfig {
	return TranslationConfig{
		Enabled:                        config.Enabled,
		Provider:                       config.Provider,
		ResultLanguage:                 config.ResultLanguage,
		ResultLanguageFollowsInterface: config.ResultLanguageFollowsInterface,
		SaveResults:                    config.SaveResults,
		ResultRetentionHours:           config.ResultRetentionHours,
		UpdatedAt:                      updatedAt,
	}
}

func translationResultCacheKey(provider, sourceLanguage, targetLanguage, text string) string {
	sum := sha256.Sum256([]byte(
		"openmailx-translation-v1\x00" + provider + "\x00" + sourceLanguage + "\x00" + targetLanguage + "\x00" + text,
	))
	return hex.EncodeToString(sum[:])
}

func (s *Service) loadSavedTranslation(ctx context.Context, owner, cacheKey string) (*savedTranslationResult, *time.Time) {
	var sealed []byte
	var expiresRaw string
	err := s.store.DB().QueryRowContext(ctx, `SELECT result_cipher, expires_at FROM translation_results
		WHERE owner_user_id = ? AND cache_key = ?`, owner, cacheKey).Scan(&sealed, &expiresRaw)
	if err != nil {
		return nil, nil
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, expiresRaw)
	if err != nil || !expiresAt.After(s.clock()) {
		_, _ = s.store.DB().ExecContext(ctx, "DELETE FROM translation_results WHERE owner_user_id = ? AND cache_key = ?", owner, cacheKey)
		return nil, nil
	}
	plain, err := s.store.OpenSecret(sealed)
	if err != nil {
		return nil, nil
	}
	var result savedTranslationResult
	if err := json.Unmarshal(plain, &result); err != nil || result.TranslatedText == "" {
		return nil, nil
	}
	return &result, &expiresAt
}

func (s *Service) saveTranslationResult(
	ctx context.Context,
	owner,
	cacheKey string,
	result savedTranslationResult,
	retentionHours int,
) (time.Time, error) {
	plain, err := json.Marshal(result)
	if err != nil {
		return time.Time{}, fmt.Errorf("encoding saved translation: %w", err)
	}
	sealed, err := s.store.SealSecret(plain)
	if err != nil {
		return time.Time{}, fmt.Errorf("sealing saved translation: %w", err)
	}
	now := s.clock()
	expiresAt := now.Add(time.Duration(retentionHours) * time.Hour)
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO translation_results(
		owner_user_id, cache_key, result_cipher, expires_at, created_at
	) VALUES (?, ?, ?, ?, ?) ON CONFLICT(owner_user_id, cache_key) DO UPDATE SET
		result_cipher = excluded.result_cipher, expires_at = excluded.expires_at, created_at = excluded.created_at`,
		owner, cacheKey, sealed, formatTime(expiresAt), formatTime(now)); err != nil {
		return time.Time{}, fmt.Errorf("saving translated result: %w", err)
	}
	_, _ = s.store.DB().ExecContext(ctx, "DELETE FROM translation_results WHERE owner_user_id = ? AND expires_at <= ?",
		owner, formatTime(now))
	return expiresAt, nil
}

func (s *Service) translateText(
	ctx context.Context,
	config storedTranslationConfig,
	text,
	sourceLanguage,
	targetLanguage string,
	timeout time.Duration,
) (string, string, error) {
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	switch config.Provider {
	case translationProviderMyMemory:
		return s.translateWithMyMemory(requestCtx, text, sourceLanguage, targetLanguage)
	case translationProviderMicrosoft:
		return s.translateWithMicrosoft(requestCtx, text, sourceLanguage, targetLanguage)
	default:
		return "", "", invalidField("provider", "Choose a supported translation provider.")
	}
}

func (s *Service) translateWithMyMemory(
	ctx context.Context,
	text,
	sourceLanguage,
	targetLanguage string,
) (string, string, error) {
	source, ok := resolveAILanguage(sourceLanguage)
	sourceCode := "Autodetect"
	if sourceLanguage != "" {
		if !ok {
			return "", "", invalidField("sourceLanguage", "Choose a supported source language.")
		}
		sourceCode = source.MyMemoryCode
	}
	target, ok := resolveAILanguage(targetLanguage)
	if !ok {
		return "", "", invalidField("targetLanguage", "Choose a supported translation language.")
	}
	chunks := splitTranslationChunks(text, myMemoryChunkBytes)
	if len(chunks) == 0 {
		return "", "", nil
	}
	if len(chunks) > myMemoryMaxChunks {
		return "", "", apperrors.New(
			422,
			"TRANSLATION_TEXT_TOO_LONG",
			"The text is too long for the selected free translation provider. Use Microsoft Translator or AI translation for longer mail.",
		)
	}
	type chunkResult struct {
		index    int
		text     string
		detected string
		err      error
	}
	results := make(chan chunkResult, len(chunks))
	semaphore := make(chan struct{}, myMemoryConcurrency)
	var wait sync.WaitGroup
	for index, chunk := range chunks {
		wait.Add(1)
		go func(index int, chunk string) {
			defer wait.Done()
			prefix, body, suffix := splitPreservedWhitespace(chunk)
			if body == "" {
				results <- chunkResult{index: index, text: chunk}
				return
			}
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-ctx.Done():
				results <- chunkResult{index: index, err: ctx.Err()}
				return
			}
			translated, detected, err := s.translateMyMemoryChunk(
				ctx,
				body,
				sourceCode,
				target.MyMemoryCode,
			)
			if err == nil {
				translated = prefix + translated + suffix
			}
			results <- chunkResult{index: index, text: translated, detected: detected, err: err}
		}(index, chunk)
	}
	go func() {
		wait.Wait()
		close(results)
	}()
	ordered := make([]string, len(chunks))
	detected := ""
	var firstErr error
	for result := range results {
		if result.err != nil && firstErr == nil {
			firstErr = result.err
		}
		if result.index >= 0 && result.index < len(ordered) {
			ordered[result.index] = result.text
		}
		if detected == "" && result.detected != "" {
			detected = result.detected
		}
	}
	if firstErr != nil {
		return "", "", firstErr
	}
	if detected != "" {
		if language, ok := resolveAILanguage(detected); ok {
			detected = language.Key
		}
	}
	return strings.Join(ordered, ""), detected, nil
}

func (s *Service) translateMyMemoryChunk(
	ctx context.Context,
	text,
	sourceCode,
	targetCode string,
) (string, string, error) {
	endpoint, err := url.Parse(s.translationURLs.myMemory)
	if err != nil {
		return "", "", fmt.Errorf("building MyMemory endpoint: %w", err)
	}
	query := endpoint.Query()
	query.Set("q", text)
	query.Set("langpair", sourceCode+"|"+targetCode)
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return "", "", fmt.Errorf("creating MyMemory request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "OpenMailX/0.2")
	response, err := s.translationHTTP.Do(request)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	body, err := readBoundedTranslationBody(response.Body)
	if err != nil {
		return "", "", err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", "", upstreamTranslationError(response.StatusCode)
	}
	var envelope struct {
		ResponseData struct {
			TranslatedText   string `json:"translatedText"`
			DetectedLanguage string `json:"detectedLanguage"`
		} `json:"responseData"`
		QuotaFinished  bool            `json:"quotaFinished"`
		ResponseStatus json.RawMessage `json:"responseStatus"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return "", "", fmt.Errorf("decoding MyMemory response: %w", err)
	}
	if envelope.QuotaFinished || rawJSONInt(envelope.ResponseStatus) == http.StatusTooManyRequests {
		return "", "", &translationUpstreamError{
			StatusCode: http.StatusTooManyRequests,
			Code:       "TRANSLATION_PROVIDER_RATE_LIMITED",
		}
	}
	if status := rawJSONInt(envelope.ResponseStatus); status != 0 && status != http.StatusOK {
		return "", "", upstreamTranslationError(status)
	}
	return strings.TrimSpace(envelope.ResponseData.TranslatedText), envelope.ResponseData.DetectedLanguage, nil
}

func (s *Service) translateWithMicrosoft(
	ctx context.Context,
	text,
	sourceLanguage,
	targetLanguage string,
) (string, string, error) {
	target, ok := resolveAILanguage(targetLanguage)
	if !ok {
		return "", "", invalidField("targetLanguage", "Choose a supported translation language.")
	}
	if utf8.RuneCountInString(text) > maxTranslationContentRunes {
		return "", "", invalidField("text", "The text is too long to translate.")
	}
	endpoint, err := url.Parse(s.translationURLs.microsoft)
	if err != nil {
		return "", "", fmt.Errorf("building Microsoft Translator endpoint: %w", err)
	}
	query := endpoint.Query()
	query.Set("from", "")
	query.Set("to", target.MicrosoftCode)
	if sourceLanguage != "" {
		source, ok := resolveAILanguage(sourceLanguage)
		if !ok {
			return "", "", invalidField("sourceLanguage", "Choose a supported source language.")
		}
		query.Set("from", source.MicrosoftCode)
	}
	query.Set("isEnterpriseClient", "false")
	endpoint.RawQuery = query.Encode()
	payload, err := json.Marshal([]string{html.EscapeString(text)})
	if err != nil {
		return "", "", fmt.Errorf("encoding Microsoft Translator request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(payload))
	if err != nil {
		return "", "", fmt.Errorf("creating Microsoft Translator request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "OpenMailX/0.2")
	response, err := s.translationHTTP.Do(request)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	body, err := readBoundedTranslationBody(response.Body)
	if err != nil {
		return "", "", err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", "", upstreamTranslationError(response.StatusCode)
	}
	var envelope []struct {
		DetectedLanguage struct {
			Language string `json:"language"`
		} `json:"detectedLanguage"`
		Translations []struct {
			Text *string `json:"text"`
			To   string  `json:"to"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return "", "", fmt.Errorf("decoding Microsoft Translator response: %w", err)
	}
	if len(envelope) != 1 || len(envelope[0].Translations) == 0 || envelope[0].Translations[0].Text == nil {
		return "", "", fmt.Errorf("Microsoft Translator response did not contain one translation")
	}
	return strings.TrimSpace(html.UnescapeString(*envelope[0].Translations[0].Text)), envelope[0].DetectedLanguage.Language, nil
}

func readBoundedTranslationBody(reader io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, maxTranslationProviderBodySize+1))
	if err != nil {
		return nil, fmt.Errorf("reading translation provider response: %w", err)
	}
	if len(body) > maxTranslationProviderBodySize {
		return nil, fmt.Errorf("translation provider response exceeded the size limit")
	}
	return body, nil
}

func rawJSONInt(raw json.RawMessage) int {
	var number int
	if json.Unmarshal(raw, &number) == nil {
		return number
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		var parsed int
		if _, err := fmt.Sscan(text, &parsed); err == nil {
			return parsed
		}
	}
	return 0
}

func splitTranslationChunks(text string, maxBytes int) []string {
	if text == "" || maxBytes < utf8.UTFMax {
		return nil
	}
	runes := []rune(text)
	chunks := make([]string, 0, len(text)/maxBytes+1)
	start := 0
	for start < len(runes) {
		bytesUsed := 0
		end := start
		lastBreak := -1
		for end < len(runes) {
			runeBytes := utf8.RuneLen(runes[end])
			if runeBytes < 0 {
				runeBytes = utf8.RuneLen(utf8.RuneError)
			}
			if bytesUsed+runeBytes > maxBytes {
				break
			}
			bytesUsed += runeBytes
			end += 1
			switch runes[end-1] {
			case '\n', '.', '!', '?', ';', '。', '！', '？', '；':
				lastBreak = end
			case ' ', '\t', '，', ',':
				if lastBreak < start {
					lastBreak = end
				}
			}
		}
		if end == start {
			end = start + 1
		}
		splitAt := end
		if end < len(runes) && lastBreak > start && end-lastBreak < maxBytes/3 {
			splitAt = lastBreak
		}
		chunks = append(chunks, string(runes[start:splitAt]))
		start = splitAt
	}
	return chunks
}

func splitPreservedWhitespace(value string) (string, string, string) {
	start := 0
	for _, r := range value {
		width := utf8.RuneLen(r)
		if !isTranslationWhitespace(r) {
			break
		}
		start += width
	}
	end := len(value)
	for end > start {
		r, width := utf8.DecodeLastRuneInString(value[:end])
		if !isTranslationWhitespace(r) {
			break
		}
		end -= width
	}
	return value[:start], value[start:end], value[end:]
}

func isTranslationWhitespace(value rune) bool {
	return value == ' ' || value == '\t' || value == '\n' || value == '\r' ||
		value == '\u00a0' || value == '\u3000'
}

func upstreamTranslationError(status int) *translationUpstreamError {
	code := "TRANSLATION_PROVIDER_ERROR"
	if status == http.StatusTooManyRequests {
		code = "TRANSLATION_PROVIDER_RATE_LIMITED"
	}
	return &translationUpstreamError{StatusCode: status, Code: code}
}

func translationFailureCode(err error) string {
	var upstream *translationUpstreamError
	if errors.As(err, &upstream) {
		return upstream.Code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "TRANSLATION_PROVIDER_TIMEOUT"
	}
	return "TRANSLATION_PROVIDER_ERROR"
}

func publicTranslationError(err error) error {
	var upstream *translationUpstreamError
	if errors.As(err, &upstream) {
		status := http.StatusBadGateway
		message := "The configured translation provider could not complete the request."
		switch upstream.Code {
		case "TRANSLATION_PROVIDER_RATE_LIMITED":
			status = http.StatusTooManyRequests
			message = "The translation provider's free quota is temporarily exhausted. Try again later or switch providers."
		}
		return apperrors.WithDetails(
			apperrors.New(status, upstream.Code, message),
			map[string]any{"providerStatus": upstream.StatusCode},
		)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return apperrors.New(
			http.StatusGatewayTimeout,
			"TRANSLATION_PROVIDER_TIMEOUT",
			"The translation provider did not respond in time.",
		)
	}
	var appErr *apperrors.Error
	if errors.As(err, &appErr) {
		return appErr
	}
	return apperrors.New(
		http.StatusBadGateway,
		"TRANSLATION_PROVIDER_ERROR",
		"The configured translation provider could not be reached.",
	)
}
