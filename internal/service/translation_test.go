package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestTranslationConfigEncryptsKeyAndPreservesDefaults(t *testing.T) {
	app := newTestService(t, false)
	config, err := app.GetTranslationConfig(t.Context(), app.UserPrincipal())
	if err != nil {
		t.Fatalf("get default translation config: %v", err)
	}
	if !config.Enabled || config.Provider != "mymemory" || config.ResultLanguage != "en" {
		t.Fatalf("unexpected translation defaults: %+v", config)
	}

	const secret = "microsoft-key-never-return-this"
	saved, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled:         true,
		Provider:        "microsoft",
		ResultLanguage:  "zh-CN",
		MicrosoftAPIKey: secret,
		MicrosoftRegion: "eastasia",
	})
	if err != nil {
		t.Fatalf("save Microsoft translation config: %v", err)
	}
	if !saved.MicrosoftAPIKeyConfigured || saved.ResultLanguage != "zh-CN" {
		t.Fatalf("unexpected saved translation config: %+v", saved)
	}
	encoded, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secret) {
		t.Fatal("public translation config exposed the key")
	}
	var sealed []byte
	if err := app.store.DB().QueryRowContext(
		t.Context(),
		"SELECT config_cipher FROM translation_configs WHERE owner_user_id = ?",
		ownerID(app.UserPrincipal()),
	).Scan(&sealed); err != nil {
		t.Fatalf("load encrypted translation config: %v", err)
	}
	if strings.Contains(string(sealed), secret) {
		t.Fatal("translation key was stored in plaintext")
	}

	preserved, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled:         true,
		Provider:        "microsoft",
		ResultLanguage:  "ja",
		MicrosoftRegion: "eastasia",
	})
	if err != nil {
		t.Fatalf("update config without key: %v", err)
	}
	if !preserved.MicrosoftAPIKeyConfigured {
		t.Fatal("blank key input cleared the stored key")
	}
	switched, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled:         true,
		Provider:        "mymemory",
		ResultLanguage:  "fr",
		MicrosoftRegion: "eastasia",
	})
	if err != nil {
		t.Fatalf("switch translation provider: %v", err)
	}
	if !switched.MicrosoftAPIKeyConfigured {
		t.Fatal("switching providers discarded the Microsoft key")
	}
	cleared, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled:              true,
		Provider:             "mymemory",
		ResultLanguage:       "fr",
		ClearMicrosoftAPIKey: true,
	})
	if err != nil {
		t.Fatalf("clear Microsoft key: %v", err)
	}
	if cleared.MicrosoftAPIKeyConfigured {
		t.Fatal("clearMicrosoftApiKey did not remove the key")
	}
}

func TestMyMemoryTranslationDefaultsToConfiguredLanguage(t *testing.T) {
	app := newTestService(t, false)
	var mu sync.Mutex
	var capturedQuery url.Values
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		capturedQuery = r.URL.Query()
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"responseData":{"translatedText":"こんにちは","detectedLanguage":"en"},
			"quotaFinished":false,
			"responseStatus":200
		}`))
	}))
	t.Cleanup(upstream.Close)
	app.translationURLs.myMemory = upstream.URL

	if _, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled:        true,
		Provider:       "mymemory",
		ResultLanguage: "ja",
	}); err != nil {
		t.Fatalf("save translation config: %v", err)
	}
	result, err := app.Translate(t.Context(), app.UserPrincipal(), TranslationActionInput{Text: "Hello"})
	if err != nil {
		t.Fatalf("translate text: %v", err)
	}
	if result.TranslatedText != "こんにちは" || result.TargetLanguage != "ja" || result.DetectedLanguage != "en" || result.Provider != "mymemory" {
		t.Fatalf("unexpected translation result: %+v", result)
	}
	mu.Lock()
	query := capturedQuery
	mu.Unlock()
	if query.Get("q") != "Hello" || query.Get("langpair") != "Autodetect|ja-JP" {
		t.Fatalf("unexpected MyMemory query: %v", query)
	}
}

func TestMicrosoftTranslationSendsOfficialHeadersAndSingleLanguageTarget(t *testing.T) {
	app := newTestService(t, false)
	var mu sync.Mutex
	var key, region, target, source string
	var payload []map[string]string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		key = r.Header.Get("Ocp-Apim-Subscription-Key")
		region = r.Header.Get("Ocp-Apim-Subscription-Region")
		target = r.URL.Query().Get("to")
		source = r.URL.Query().Get("from")
		mu.Unlock()
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"detectedLanguage":{"language":"en"},"translations":[{"text":"Bonjour","to":"fr"}]}]`))
	}))
	t.Cleanup(upstream.Close)
	app.translationURLs.microsoft = upstream.URL

	if _, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled:         true,
		Provider:        "microsoft",
		ResultLanguage:  "fr",
		MicrosoftAPIKey: "azure-free-key",
		MicrosoftRegion: "westeurope",
	}); err != nil {
		t.Fatalf("save Microsoft config: %v", err)
	}
	result, err := app.Translate(t.Context(), app.UserPrincipal(), TranslationActionInput{
		Text:           "Hello",
		SourceLanguage: "en-US",
	})
	if err != nil {
		t.Fatalf("translate through Microsoft: %v", err)
	}
	if result.TranslatedText != "Bonjour" || result.TargetLanguage != "fr" {
		t.Fatalf("unexpected Microsoft translation: %+v", result)
	}
	mu.Lock()
	defer mu.Unlock()
	if key != "azure-free-key" || region != "westeurope" || target != "fr" || source != "en" {
		t.Fatalf("unexpected Microsoft request headers/query: key=%q region=%q target=%q source=%q", key, region, target, source)
	}
	if len(payload) != 1 || payload[0]["Text"] != "Hello" {
		t.Fatalf("unexpected Microsoft payload: %#v", payload)
	}
}

func TestTranslationProviderErrorsArePublicAndBounded(t *testing.T) {
	app := newTestService(t, false)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "secret upstream diagnostic", http.StatusTooManyRequests)
	}))
	t.Cleanup(upstream.Close)
	app.translationURLs.myMemory = upstream.URL
	_, err := app.Translate(t.Context(), app.UserPrincipal(), TranslationActionInput{Text: "Hello"})
	requireErrorCode(t, err, "TRANSLATION_PROVIDER_RATE_LIMITED")
	if strings.Contains(err.Error(), "secret upstream diagnostic") {
		t.Fatalf("public error exposed upstream response text: %v", err)
	}
}

func TestSplitTranslationChunksRespectsUTF8Boundaries(t *testing.T) {
	text := strings.Repeat("你好，世界。Hello world! ", 18)
	chunks := splitTranslationChunks(text, 60)
	if len(chunks) < 2 {
		t.Fatalf("text was not chunked: %#v", chunks)
	}
	if joined := strings.Join(chunks, ""); joined != text {
		t.Fatal("chunking changed the original text")
	}
	for _, chunk := range chunks {
		if len([]byte(chunk)) > 60 {
			t.Fatalf("chunk exceeded byte limit: %d %q", len([]byte(chunk)), chunk)
		}
		if !strings.ContainsRune(chunk, '\uFFFD') {
			continue
		}
		t.Fatalf("chunk contains an invalid UTF-8 replacement rune: %q", chunk)
	}
}
