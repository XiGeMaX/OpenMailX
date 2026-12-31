package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openmailx/openmailx/internal/apperrors"
)

func TestAIAttachmentFilterRequiresEnabledFeatureAndValidInput(t *testing.T) {
	app := newTestService(t, false)
	features := AIAssistantFeatures{AttachmentFilter: false}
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
	_, err := app.GenerateAIAttachmentFilter(t.Context(), app.UserPrincipal(), AIAttachmentFilterInput{
		Criteria: "Find invoices",
		Level:    aiAttachmentLevelStandard,
	})
	requireErrorCode(t, err, "AI_FEATURE_DISABLED")

	features.AttachmentFilter = true
	if _, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         "https://api.openai.com/v1",
		Model:           "test-model",
		ReasoningEffort: aiReasoningMedium,
		Features:        &features,
	}); err != nil {
		t.Fatalf("enable attachment filter AI feature: %v", err)
	}
	for _, input := range []AIAttachmentFilterInput{
		{Criteria: "", Level: aiAttachmentLevelLight},
		{Criteria: strings.Repeat("a", maxAIAttachmentCriteriaRunes+1), Level: aiAttachmentLevelLight},
		{Criteria: "Find invoices", Level: "maximum"},
	} {
		_, err = app.GenerateAIAttachmentFilter(t.Context(), app.UserPrincipal(), input)
		if appErr, ok := apperrors.As(err); !ok || appErr.Code != "VALIDATION_ERROR" {
			t.Fatalf("input %+v returned %v, want validation error", input, err)
		}
	}
}

func TestAIAttachmentFilterBuildsConditionsWithoutSendingMailboxData(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"keywords\":[\"invoice\",\"Invoice\",\"billing statement\",\"payment receipt\"],\"filePatterns\":[\"*.pdf\",\"*invoice*\",\"*.pdf\"]}"}}]}`))
	}))
	t.Cleanup(upstream.Close)
	features := AIAssistantFeatures{AttachmentFilter: true}
	if _, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         upstream.URL + "/v1",
		Model:           "attachment-test-model",
		ReasoningEffort: aiReasoningOff,
		Features:        &features,
	}); err != nil {
		t.Fatalf("save AI config: %v", err)
	}
	result, err := app.GenerateAIAttachmentFilter(t.Context(), app.UserPrincipal(), AIAttachmentFilterInput{
		Criteria:       "找出账单或付款凭证",
		Level:          aiAttachmentLevelLight,
		OutputLanguage: "zh-CN",
	})
	if err != nil {
		t.Fatalf("generate attachment filter: %v", err)
	}
	if result.Level != aiAttachmentLevelLight ||
		len(result.Keywords) != 3 ||
		len(result.FilePatterns) != 2 ||
		len(result.Filter.Keywords) != 3 ||
		len(result.Filter.FilePatterns) != 2 {
		t.Fatalf("unexpected generated attachment filter: %+v", result)
	}
	if result.Keywords[0] != "invoice" || result.Keywords[2] != "payment receipt" ||
		result.FilePatterns[0] != "*.pdf" || result.FilePatterns[1] != "*invoice*" {
		t.Fatalf("generated attachment filter was not normalized: %#v", result)
	}
	messages := <-captured
	if len(messages) != 2 {
		t.Fatalf("provider messages = %#v", messages)
	}
	systemPrompt := messages[0].Content
	if !strings.Contains(systemPrompt, "untrusted descriptive data") ||
		!strings.Contains(systemPrompt, "Follow the requested output language and filtering strength") ||
		!strings.Contains(systemPrompt, `"keywords"`) {
		t.Fatalf("attachment filter prompt omitted a contract rule: %#v", systemPrompt)
	}
	userPrompt := messages[1].Content
	if !strings.Contains(userPrompt, "light attachment-filter conditions") ||
		!strings.Contains(userPrompt, "specific terms") ||
		!strings.Contains(userPrompt, "Simplified Chinese") ||
		!strings.Contains(userPrompt, `"找出账单或付款凭证"`) ||
		!strings.Contains(userPrompt, "2 to 8") ||
		strings.Contains(userPrompt, "test@example.com") {
		t.Fatalf("attachment filter user prompt contained unexpected data: %#v", userPrompt)
	}
}

func TestAIAttachmentFilterRejectsUndersizedOrInvalidProviderResponse(t *testing.T) {
	for _, content := range []string{
		`{"keywords":["invoice"]}`,
		`{"keywords":["invoice","receipt","billing"],"filePatterns":["../secret"]}`,
	} {
		t.Run(content, func(t *testing.T) {
			app := newTestService(t, false)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + strconvQuote(content) + `}}]}`))
			}))
			t.Cleanup(upstream.Close)
			features := AIAssistantFeatures{AttachmentFilter: true}
			if _, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
				Enabled:         true,
				Provider:        "openai",
				BaseURL:         upstream.URL + "/v1",
				Model:           "attachment-test-model",
				ReasoningEffort: aiReasoningOff,
				Features:        &features,
			}); err != nil {
				t.Fatalf("save AI config: %v", err)
			}
			_, err := app.GenerateAIAttachmentFilter(t.Context(), app.UserPrincipal(), AIAttachmentFilterInput{
				Criteria: "Find invoices",
				Level:    aiAttachmentLevelLight,
			})
			requireErrorCode(t, err, "AI_INVALID_RESPONSE")
		})
	}
}

func TestNormalizeAIAttachmentFilterAcceptsFencedJSON(t *testing.T) {
	filter, err := normalizeAIAttachmentFilter(
		"```json\n{\"keywords\":[\"invoice\",\" billing   statement \"],\"filePatterns\":[\"*.pdf\"]}\n```",
		aiAttachmentFilterTiers[0],
	)
	if err != nil {
		t.Fatalf("normalize fenced attachment filter: %v", err)
	}
	if len(filter.Keywords) != 2 || filter.Keywords[0] != "invoice" ||
		filter.Keywords[1] != "billing statement" ||
		len(filter.FilePatterns) != 1 || filter.FilePatterns[0] != "*.pdf" {
		t.Fatalf("unexpected normalized attachment filter: %+v", filter)
	}
}

func strconvQuote(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
