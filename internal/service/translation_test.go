package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTranslationConfigDefaultsToMicrosoftAndPersistsLanguageMode(t *testing.T) {
	app := newTestService(t, false)
	config, err := app.GetTranslationConfig(t.Context(), app.UserPrincipal())
	if err != nil {
		t.Fatalf("get default translation config: %v", err)
	}
	if !config.Enabled || config.Provider != "microsoft" || config.ResultLanguage != "en" ||
		!config.ResultLanguageFollowsInterface {
		t.Fatalf("unexpected translation defaults: %+v", config)
	}

	saved, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled: true, Provider: "microsoft", ResultLanguage: "zh-CN",
		SaveResults: true, ResultRetentionHours: 12,
	})
	requireNoError(t, err)
	if !saved.ResultLanguageFollowsInterface || saved.ResultLanguage != "zh-CN" ||
		saved.MicrosoftAPIKeyConfigured || saved.MicrosoftRegion != "" {
		t.Fatalf("unexpected saved translation config: %+v", saved)
	}
	var sealed []byte
	if err := app.store.DB().QueryRowContext(
		t.Context(),
		"SELECT config_cipher FROM translation_configs WHERE owner_user_id = ?",
		ownerID(app.UserPrincipal()),
	).Scan(&sealed); err != nil {
		t.Fatalf("load encrypted translation config: %v", err)
	}
	if bytes.Contains(sealed, []byte("zh-CN")) {
		t.Fatal("translation config was stored in plaintext")
	}

	followInterface := false
	fixed, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled: true, Provider: "mymemory", ResultLanguage: "ja",
		ResultLanguageFollowsInterface: &followInterface,
	})
	requireNoError(t, err)
	if fixed.ResultLanguageFollowsInterface || fixed.ResultLanguage != "ja" {
		t.Fatalf("manual result language did not stop following the interface: %+v", fixed)
	}
	preserved, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled: true, Provider: "microsoft", ResultLanguage: "fr",
	})
	requireNoError(t, err)
	if preserved.ResultLanguageFollowsInterface || preserved.ResultLanguage != "fr" {
		t.Fatalf("partial update changed the fixed language mode: %+v", preserved)
	}
}

func TestLegacyTranslationConfigDefaultsRetentionWhenLoaded(t *testing.T) {
	app := newTestService(t, false)
	legacy, err := json.Marshal(map[string]any{
		"enabled":        true,
		"provider":       "mymemory",
		"resultLanguage": "zh-CN",
		"saveResults":    true,
	})
	requireNoError(t, err)
	sealed, err := app.store.SealSecret(legacy)
	requireNoError(t, err)
	_, err = app.store.DB().ExecContext(t.Context(), `INSERT INTO translation_configs(
		owner_user_id, config_cipher, updated_at
	) VALUES (?, ?, ?)`,
		ownerID(app.UserPrincipal()), sealed, formatTime(testEpoch))
	requireNoError(t, err)

	config, err := app.GetTranslationConfig(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if config.ResultRetentionHours != defaultTranslationRetention {
		t.Fatalf("legacy translation retention = %d, want %d", config.ResultRetentionHours, defaultTranslationRetention)
	}
	if config.ResultLanguageFollowsInterface {
		t.Fatal("legacy explicit result language started following the interface")
	}
	if !config.SaveResults || config.Provider != "mymemory" || config.ResultLanguage != "zh-CN" {
		t.Fatalf("legacy translation config changed: %+v", config)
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

func TestMicrosoftTranslationUsesCredentialFreeEdgeEndpoint(t *testing.T) {
	app := newTestService(t, false)
	var mu sync.Mutex
	var method, path, target, source, enterprise, contentType, authorization, subscriptionKey, subscriptionRegion string
	var hasSource bool
	var payload []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		method = r.Method
		path = r.URL.Path
		target = r.URL.Query().Get("to")
		source = r.URL.Query().Get("from")
		hasSource = r.URL.Query().Has("from")
		enterprise = r.URL.Query().Get("isEnterpriseClient")
		contentType = r.Header.Get("Content-Type")
		authorization = r.Header.Get("Authorization")
		subscriptionKey = r.Header.Get("Ocp-Apim-Subscription-Key")
		subscriptionRegion = r.Header.Get("Ocp-Apim-Subscription-Region")
		mu.Unlock()
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(`[{"detectedLanguage":{"language":"en"},"translations":[{"text":"你好 &amp; 欢迎","to":"zh-Hans"}]}]`))
	}))
	t.Cleanup(upstream.Close)
	app.translationURLs.microsoft = upstream.URL + "/translate/translatetext"

	if _, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled: true, Provider: "microsoft", ResultLanguage: "zh-CN",
	}); err != nil {
		t.Fatalf("save Microsoft config: %v", err)
	}
	result, err := app.Translate(t.Context(), app.UserPrincipal(), TranslationActionInput{
		Text: "Hello & <welcome>",
	})
	if err != nil {
		t.Fatalf("translate through Microsoft: %v", err)
	}
	if result.TranslatedText != "你好 & 欢迎" || result.TargetLanguage != "zh-CN" ||
		result.DetectedLanguage != "en" || result.Provider != "microsoft" {
		t.Fatalf("unexpected Microsoft translation: %+v", result)
	}
	mu.Lock()
	defer mu.Unlock()
	if method != http.MethodPost || path != "/translate/translatetext" || !hasSource || source != "" ||
		target != "zh-Hans" || enterprise != "false" {
		t.Fatalf("unexpected Edge request: method=%q path=%q source=%q hasSource=%v target=%q enterprise=%q",
			method, path, source, hasSource, target, enterprise)
	}
	if contentType != "application/json" || authorization != "" || subscriptionKey != "" || subscriptionRegion != "" {
		t.Fatalf("unexpected Edge headers: content-type=%q authorization=%q key=%q region=%q",
			contentType, authorization, subscriptionKey, subscriptionRegion)
	}
	if len(payload) != 1 || payload[0] != "Hello &amp; &lt;welcome&gt;" {
		t.Fatalf("unexpected Microsoft payload: %#v", payload)
	}
}

func TestMicrosoftTranslationRejectsUnexpectedResponse(t *testing.T) {
	app := newTestService(t, false)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(`[{"translations":[]}]`))
	}))
	t.Cleanup(upstream.Close)
	app.translationURLs.microsoft = upstream.URL

	_, err := app.Translate(t.Context(), app.UserPrincipal(), TranslationActionInput{Text: "Hello"})
	requireErrorCode(t, err, "TRANSLATION_PROVIDER_ERROR")
}

func TestTranslationProviderErrorsArePublicAndBounded(t *testing.T) {
	app := newTestService(t, false)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "secret upstream diagnostic", http.StatusTooManyRequests)
	}))
	t.Cleanup(upstream.Close)
	app.translationURLs.myMemory = upstream.URL
	_, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled: true, Provider: "mymemory", ResultLanguage: "en",
	})
	requireNoError(t, err)
	_, err = app.Translate(t.Context(), app.UserPrincipal(), TranslationActionInput{Text: "Hello"})
	requireErrorCode(t, err, "TRANSLATION_PROVIDER_RATE_LIMITED")
	if strings.Contains(err.Error(), "secret upstream diagnostic") {
		t.Fatalf("public error exposed upstream response text: %v", err)
	}
}

func TestSavedTranslationsAreEncryptedExpireAndClearWhenDisabled(t *testing.T) {
	app := newTestService(t, false)
	now := testEpoch
	app.clock = func() time.Time { return now }
	var mu sync.Mutex
	requests := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"responseData":{"translatedText":"你好","detectedLanguage":"en"},"responseStatus":200}`))
	}))
	t.Cleanup(upstream.Close)
	app.translationURLs.myMemory = upstream.URL

	_, err := app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled: true, Provider: "mymemory", ResultLanguage: "zh-CN",
		SaveResults: true, ResultRetentionHours: 2,
	})
	requireNoError(t, err)
	first, err := app.Translate(t.Context(), app.UserPrincipal(), TranslationActionInput{Text: "Hello"})
	requireNoError(t, err)
	if first.TranslatedText != "你好" || first.Cached || first.SavedUntil == nil {
		t.Fatalf("first translation result = %+v", first)
	}
	second, err := app.Translate(t.Context(), app.UserPrincipal(), TranslationActionInput{Text: "Hello"})
	requireNoError(t, err)
	if !second.Cached || second.TranslatedText != "你好" || second.SavedUntil == nil {
		t.Fatalf("cached translation result = %+v", second)
	}
	mu.Lock()
	requestCount := requests
	mu.Unlock()
	if requestCount != 1 {
		t.Fatalf("translation upstream requests = %d, want 1", requestCount)
	}
	var sealed []byte
	err = app.store.DB().QueryRowContext(t.Context(), `SELECT result_cipher FROM translation_results
		WHERE owner_user_id = ?`, ownerID(app.UserPrincipal())).Scan(&sealed)
	requireNoError(t, err)
	if bytes.Contains(sealed, []byte("Hello")) || bytes.Contains(sealed, []byte("你好")) {
		t.Fatal("saved translation record contains plaintext")
	}

	now = now.Add(3 * time.Hour)
	third, err := app.Translate(t.Context(), app.UserPrincipal(), TranslationActionInput{Text: "Hello"})
	requireNoError(t, err)
	if third.Cached {
		t.Fatal("expired translation result was reused")
	}
	mu.Lock()
	requestCount = requests
	mu.Unlock()
	if requestCount != 2 {
		t.Fatalf("translation upstream requests after expiry = %d, want 2", requestCount)
	}

	_, err = app.UpdateTranslationConfig(t.Context(), app.UserPrincipal(), TranslationConfigInput{
		Enabled: true, Provider: "mymemory", ResultLanguage: "zh-CN",
		SaveResults: false, ResultRetentionHours: 2,
	})
	requireNoError(t, err)
	var count int
	requireNoError(t, app.store.DB().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM translation_results").Scan(&count))
	if count != 0 {
		t.Fatalf("saved translation rows after disabling = %d", count)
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
