package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openmailx/openmailx/internal/apperrors"
)

func TestAISpamKeywordsRequireEnabledFeatureAndValidTier(t *testing.T) {
	app := newTestService(t, false)
	features := AIAssistantFeatures{SpamFilter: false}
	if _, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         "https://api.openai.com/v1",
		Model:           "test-model",
		ReasoningEffort: aiReasoningMedium,
		Features:        &features,
	}); err != nil {
		t.Fatalf("save AI config: %v", err)
	}
	_, err := app.GenerateAISpamKeywords(t.Context(), app.UserPrincipal(), AISpamKeywordInput{
		Level: aiSpamLevelStandard,
	})
	requireErrorCode(t, err, "AI_FEATURE_DISABLED")

	features.SpamFilter = true
	if _, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         "https://api.openai.com/v1",
		Model:           "test-model",
		ReasoningEffort: aiReasoningMedium,
		Features:        &features,
	}); err != nil {
		t.Fatalf("enable spam filter AI feature: %v", err)
	}
	_, err = app.GenerateAISpamKeywords(t.Context(), app.UserPrincipal(), AISpamKeywordInput{
		Level: "maximum",
	})
	if appErr, ok := apperrors.As(err); !ok || appErr.Code != "VALIDATION_ERROR" {
		t.Fatalf("unexpected invalid tier error: %v", err)
	}
}

func TestAISpamKeywordsCallsProviderAndNormalizesKeywords(t *testing.T) {
	app := newTestService(t, false)
	captured := make(chan []aiMessage, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []aiMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode provider request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		captured <- payload.Messages
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"keywords\":[\"fake prize\",\"Fake prize\",\"urgent   account warning\",\"claim your reward\",\"verify your account now\",\"send payment immediately\",\"guaranteed crypto returns\",\"exclusive business proposal\",\"you have won\",\"final notice before closure\",\"processing fee required\",\"confidential transfer request\",\"limited time cash bonus\",\"unclaimed package waiting\"]}"}}]}`))
	}))
	t.Cleanup(upstream.Close)
	features := AIAssistantFeatures{SpamFilter: true}
	if _, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         upstream.URL + "/v1",
		Model:           "spam-test-model",
		ReasoningEffort: aiReasoningLow,
		Features:        &features,
	}); err != nil {
		t.Fatalf("save AI config: %v", err)
	}
	result, err := app.GenerateAISpamKeywords(t.Context(), app.UserPrincipal(), AISpamKeywordInput{
		Level:          aiSpamLevelStandard,
		OutputLanguage: "zh-CN",
	})
	if err != nil {
		t.Fatalf("generate AI spam keywords: %v", err)
	}
	if result.Level != aiSpamLevelStandard || len(result.Keywords) != 13 {
		t.Fatalf("unexpected AI spam keywords: %+v", result)
	}
	if result.Keywords[0] != "fake prize" || result.Keywords[1] != "urgent account warning" {
		t.Fatalf("AI spam keywords were not normalized: %#v", result.Keywords)
	}
	messages := <-captured
	if len(messages) != 2 {
		t.Fatalf("provider messages = %#v", messages)
	}
	if !strings.Contains(messages[0].Content, "literal substring spam filter") ||
		!strings.Contains(messages[0].Content, "Do not repeat the same meaning") ||
		!strings.Contains(messages[0].Content, `"keywords"`) {
		t.Fatalf("spam keyword system prompt omitted its output contract: %#v", messages[0])
	}
	if !strings.Contains(messages[1].Content, "standard filtering keywords") ||
		!strings.Contains(messages[1].Content, "Simplified Chinese") ||
		!strings.Contains(messages[1].Content, "10 to 24") {
		t.Fatalf("spam keyword prompt did not include its tier and language: %#v", messages)
	}
}

func TestAISpamKeywordsRejectUndersizedProviderResponse(t *testing.T) {
	app := newTestService(t, false)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"keywords\":[\"fake prize\"]}"}}]}`))
	}))
	t.Cleanup(upstream.Close)
	features := AIAssistantFeatures{SpamFilter: true}
	if _, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         upstream.URL + "/v1",
		Model:           "spam-test-model",
		ReasoningEffort: aiReasoningOff,
		Features:        &features,
	}); err != nil {
		t.Fatalf("save AI config: %v", err)
	}
	_, err := app.GenerateAISpamKeywords(t.Context(), app.UserPrincipal(), AISpamKeywordInput{
		Level: aiSpamLevelLight,
	})
	requireErrorCode(t, err, "AI_INVALID_RESPONSE")
}

func TestNormalizeAISpamKeywordsAcceptsBareArray(t *testing.T) {
	keywords, err := normalizeAISpamKeywords(
		"```json\n[\"fake prize\",\" verify   your account \",\"FAKE PRIZE\"]\n```",
		2,
		5,
	)
	if err != nil {
		t.Fatalf("normalize bare keyword array: %v", err)
	}
	if len(keywords) != 2 || keywords[0] != "fake prize" || keywords[1] != "verify your account" {
		t.Fatalf("unexpected normalized keywords: %#v", keywords)
	}
}
