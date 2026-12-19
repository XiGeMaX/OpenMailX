package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAIAssistantConfigEncryptsAndRedactsAPIKey(t *testing.T) {
	app := newTestService(t, false)
	const secret = "sk-test-never-return-this"
	config, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         "https://api.openai.com/v1",
		Model:           "test-model",
		APIKey:          secret,
		ReasoningEffort: aiReasoningMedium,
	})
	if err != nil {
		t.Fatalf("save AI config: %v", err)
	}
	if !config.APIKeyConfigured {
		t.Fatal("saved API key was not reported as configured")
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte(secret)) {
		t.Fatal("public AI config contains the API key")
	}
	var sealed []byte
	if err := app.store.DB().QueryRowContext(t.Context(),
		"SELECT config_cipher FROM ai_assistant_configs WHERE owner_user_id = ?", ownerID(app.UserPrincipal()),
	).Scan(&sealed); err != nil {
		t.Fatalf("load encrypted AI config: %v", err)
	}
	if bytes.Contains(sealed, []byte(secret)) {
		t.Fatal("sealed AI config contains the plaintext API key")
	}

	preserved, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         "https://api.openai.com/v1/",
		Model:           "test-model-2",
		ReasoningEffort: aiReasoningLow,
	})
	if err != nil {
		t.Fatalf("update AI config with preserved key: %v", err)
	}
	if !preserved.APIKeyConfigured {
		t.Fatal("blank API key input cleared the stored key")
	}
	changedEndpoint, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "custom",
		BaseURL:         "https://provider.example.test/v1",
		Model:           "test-model",
		ReasoningEffort: aiReasoningMedium,
	})
	if err != nil {
		t.Fatalf("switch AI endpoint: %v", err)
	}
	if changedEndpoint.APIKeyConfigured {
		t.Fatal("changing the API endpoint retained the previous provider's key")
	}
	_, err = app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "custom",
		BaseURL:         "https://provider.example.test/v1",
		Model:           "test-model",
		APIKey:          secret,
		ReasoningEffort: aiReasoningMedium,
	})
	if err != nil {
		t.Fatalf("restore API key: %v", err)
	}
	cleared, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "custom",
		BaseURL:         "https://provider.example.test/v1",
		Model:           "test-model",
		ClearAPIKey:     true,
		ReasoningEffort: aiReasoningMedium,
	})
	if err != nil {
		t.Fatalf("clear stored API key: %v", err)
	}
	if cleared.APIKeyConfigured {
		t.Fatal("clearApiKey did not remove the stored key")
	}
}

func TestAIAssistantActionCallsCompatibleProvider(t *testing.T) {
	app := newTestService(t, false)
	type capturedRequest struct {
		authorization string
		path          string
		payload       map[string]any
	}
	captured := make(chan capturedRequest, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode provider request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		captured <- capturedRequest{
			authorization: r.Header.Get("Authorization"),
			path:          r.URL.Path,
			payload:       payload,
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"A clearer draft."}}]}`))
	}))
	t.Cleanup(upstream.Close)
	_, err := app.UpdateAIAssistantConfig(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Enabled:         true,
		Provider:        "openai",
		BaseURL:         upstream.URL + "/v1",
		Model:           "test-reasoning-model",
		APIKey:          "sk-upstream-secret",
		ReasoningEffort: aiReasoningHigh,
	})
	if err != nil {
		t.Fatalf("save AI config: %v", err)
	}
	result, err := app.RunAIAssistantAction(t.Context(), app.UserPrincipal(), AIAssistantActionInput{
		Action:  "polish",
		Subject: "Project update",
		Content: "we need finish this soon",
	})
	if err != nil {
		t.Fatalf("run AI action: %v", err)
	}
	if result.Content != "A clearer draft." || result.Action != "polish" || result.Model != "test-reasoning-model" {
		t.Fatalf("unexpected AI action result: %+v", result)
	}
	request := <-captured
	if request.path != "/v1/chat/completions" {
		t.Fatalf("provider path = %q, want /v1/chat/completions", request.path)
	}
	if request.authorization != "Bearer sk-upstream-secret" {
		t.Fatalf("authorization header = %q", request.authorization)
	}
	if got := request.payload["reasoning_effort"]; got != aiReasoningHigh {
		t.Fatalf("reasoning_effort = %#v, want %q", got, aiReasoningHigh)
	}
	if _, ok := request.payload["max_completion_tokens"]; !ok {
		t.Fatal("OpenAI provider request is missing max_completion_tokens")
	}
	messages, ok := request.payload["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("provider messages = %#v", request.payload["messages"])
	}
	userMessage, _ := messages[1].(map[string]any)
	if content, _ := userMessage["content"].(string); !strings.Contains(content, "we need finish this soon") {
		t.Fatalf("user prompt did not include draft content: %q", content)
	}
}

func TestAIAssistantConnectivityCanDisableThinkingForProvider(t *testing.T) {
	app := newTestService(t, false)
	captured := make(chan map[string]any, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode provider request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		captured <- payload
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	t.Cleanup(upstream.Close)
	result, err := app.TestAIAssistant(t.Context(), app.UserPrincipal(), AIAssistantConfigInput{
		Provider:        "qwen",
		BaseURL:         upstream.URL,
		Model:           "qwen-test",
		ReasoningEffort: aiReasoningHigh,
	})
	if err != nil {
		t.Fatalf("test AI connectivity: %v", err)
	}
	if !result.OK || result.Model != "qwen-test" {
		t.Fatalf("unexpected connection test result: %+v", result)
	}
	payload := <-captured
	if enabled, ok := payload["enable_thinking"].(bool); !ok || enabled {
		t.Fatalf("enable_thinking = %#v, want false", payload["enable_thinking"])
	}
	if _, ok := payload["reasoning_effort"]; ok {
		t.Fatal("connection test unexpectedly enabled reasoning")
	}
}

func TestAIAssistantActionRequiresEnabledConfig(t *testing.T) {
	app := newTestService(t, false)
	_, err := app.RunAIAssistantAction(t.Context(), app.UserPrincipal(), AIAssistantActionInput{
		Action:  "summarize",
		Content: "A message",
	})
	requireErrorCode(t, err, "AI_NOT_CONFIGURED")
}

func TestAIAssistantPromptCoversEveryMailAction(t *testing.T) {
	actions := []string{"summarize", "draft_reply", "polish", "expand", "translate"}
	for _, action := range actions {
		system, user, ok := buildAIActionPrompt(action, "Draft body", AIAssistantActionInput{
			Subject:        "Quarterly review",
			TargetLanguage: "bilingual",
		})
		if !ok || system == "" || !strings.Contains(user, "Draft body") {
			t.Fatalf("action %q did not build a usable prompt", action)
		}
	}
	if _, _, ok := buildAIActionPrompt("unknown", "Draft body", AIAssistantActionInput{}); ok {
		t.Fatal("unknown action unexpectedly produced a prompt")
	}
}

func TestAIAssistantReasoningModes(t *testing.T) {
	tests := []struct {
		name     string
		config   storedAIAssistantConfig
		forceOff bool
		check    func(t *testing.T, payload map[string]any)
	}{
		{
			name:   "openai medium",
			config: storedAIAssistantConfig{Provider: "openai", BaseURL: "https://api.openai.com/v1", ReasoningEffort: aiReasoningMedium},
			check: func(t *testing.T, payload map[string]any) {
				if payload["reasoning_effort"] != aiReasoningMedium {
					t.Fatalf("reasoning_effort = %#v", payload["reasoning_effort"])
				}
			},
		},
		{
			name:     "forced off",
			config:   storedAIAssistantConfig{Provider: "openai", BaseURL: "https://api.openai.com/v1", ReasoningEffort: aiReasoningHigh},
			forceOff: true,
			check: func(t *testing.T, payload map[string]any) {
				if _, ok := payload["reasoning_effort"]; ok {
					t.Fatal("forced-off OpenAI request included reasoning_effort")
				}
			},
		},
		{
			name:   "openrouter high",
			config: storedAIAssistantConfig{Provider: "openrouter", BaseURL: "https://openrouter.ai/api/v1", ReasoningEffort: aiReasoningHigh},
			check: func(t *testing.T, payload map[string]any) {
				reasoning, _ := payload["reasoning"].(map[string]any)
				if reasoning["effort"] != aiReasoningHigh {
					t.Fatalf("OpenRouter reasoning = %#v", payload["reasoning"])
				}
			},
		},
		{
			name:   "qwen high",
			config: storedAIAssistantConfig{Provider: "qwen", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", ReasoningEffort: aiReasoningHigh},
			check: func(t *testing.T, payload map[string]any) {
				if payload["enable_thinking"] != true || payload["thinking_budget"] != 8192 {
					t.Fatalf("Qwen reasoning payload = %#v", payload)
				}
			},
		},
		{
			name:   "deepseek off",
			config: storedAIAssistantConfig{Provider: "deepseek", BaseURL: "https://api.deepseek.com/v1", ReasoningEffort: aiReasoningOff},
			check: func(t *testing.T, payload map[string]any) {
				thinking, _ := payload["thinking"].(map[string]string)
				if thinking["type"] != "disabled" {
					t.Fatalf("DeepSeek thinking = %#v", payload["thinking"])
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			payload := map[string]any{}
			applyAIReasoning(payload, test.config, test.forceOff)
			test.check(t, payload)
		})
	}
}
