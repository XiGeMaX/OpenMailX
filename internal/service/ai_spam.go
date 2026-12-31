package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

const (
	aiSpamLevelLight    = "light"
	aiSpamLevelStandard = "standard"
	aiSpamLevelStrict   = "strict"
)

type AISpamKeywordInput struct {
	Level          string `json:"level"`
	OutputLanguage string `json:"outputLanguage,omitempty"`
}

type AISpamKeywordResult struct {
	Level    string   `json:"level"`
	Keywords []string `json:"keywords"`
}

type aiSpamKeywordTier struct {
	Key         string
	Label       string
	Minimum     int
	Maximum     int
	Instruction string
}

var aiSpamKeywordTiers = []aiSpamKeywordTier{
	{
		Key:     aiSpamLevelLight,
		Label:   "light",
		Minimum: 5,
		Maximum: 12,
		Instruction: "Choose only unmistakable scam, phishing, or fraudulent phrases with very high precision. " +
			"Prefer complete phrases containing both a lure and an action or consequence.",
	},
	{
		Key:     aiSpamLevelStandard,
		Label:   "standard",
		Minimum: 10,
		Maximum: 24,
		Instruction: "Balance useful coverage with low false-positive risk. Include common deceptive marketing, " +
			"advance-fee, fake-prize, account-verification, and urgent-payment phrases.",
	},
	{
		Key:     aiSpamLevelStrict,
		Label:   "strict",
		Minimum: 18,
		Maximum: 40,
		Instruction: "Use broader coverage for an aggressive filter. Include common promotional and urgency phrases, " +
			"but still avoid generic business words, greetings, product names, and standalone words that appear in legitimate mail.",
	},
}

func resolveAISpamKeywordTier(value string) (aiSpamKeywordTier, bool) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		normalized = aiSpamLevelStandard
	}
	for _, tier := range aiSpamKeywordTiers {
		if tier.Key == normalized {
			return tier, true
		}
	}
	return aiSpamKeywordTier{}, false
}

func (s *Service) GenerateAISpamKeywords(
	ctx context.Context,
	principal model.Principal,
	input AISpamKeywordInput,
) (AISpamKeywordResult, error) {
	config, err := s.enabledAIAssistantConfig(ctx, principal)
	if err != nil {
		return AISpamKeywordResult{}, err
	}
	if !aiAssistantFeatures(config).SpamFilter {
		return AISpamKeywordResult{}, apperrors.New(
			409,
			"AI_FEATURE_DISABLED",
			"Enable AI mail filtering before generating spam keywords.",
		)
	}
	tier, ok := resolveAISpamKeywordTier(input.Level)
	if !ok {
		return AISpamKeywordResult{}, invalidField("level", "Choose light, standard, or strict filtering.")
	}
	language := "English"
	if strings.TrimSpace(input.OutputLanguage) != "" {
		resolved, ok := resolveAILanguage(input.OutputLanguage)
		if !ok {
			return AISpamKeywordResult{}, invalidField("outputLanguage", "Choose a supported output language.")
		}
		language = resolved.Label
	}
	systemPrompt, userPrompt := buildAISpamKeywordPrompt(tier, language)
	text, err := s.completeAI(ctx, config, []aiMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}, 1024, aiRequestTimeout, false)
	if err != nil {
		s.audit(ctx, principal, "ai.action.spam_keywords", "ai_assistant", tier.Key, "failed", "")
		return AISpamKeywordResult{}, aiProviderActionError(err)
	}
	keywords, err := normalizeAISpamKeywords(text, tier.Minimum, tier.Maximum)
	if err != nil {
		s.audit(ctx, principal, "ai.action.spam_keywords", "ai_assistant", tier.Key, "failed", "")
		return AISpamKeywordResult{}, apperrors.New(
			502,
			"AI_INVALID_RESPONSE",
			"The configured AI provider returned an unexpected keyword format.",
		)
	}
	s.audit(ctx, principal, "ai.action.spam_keywords", "ai_assistant", tier.Key, "succeeded", "")
	return AISpamKeywordResult{
		Level:    tier.Key,
		Keywords: keywords,
	}, nil
}

func buildAISpamKeywordPrompt(tier aiSpamKeywordTier, language string) (string, string) {
	systemPrompt := `You create keyword rules for a literal substring spam filter.

<task>
Generate spam-filter keywords that can be matched case-insensitively against email subjects and bodies.
</task>

<requirements>
- Follow the requested output language and filtering strength.
- Use short, specific words or phrases with two or more meaningful words when the language uses spaces.
- Avoid names, brands, sender addresses, domains, URLs, regular expressions, wildcards, and punctuation-based tricks.
- Avoid generic standalone words such as account, email, invoice, payment, offer, free, urgent, or hello.
- Do not repeat the same meaning in multiple casing or spacing variants.
</requirements>

<output_format>
Return exactly one JSON object with this shape: {"keywords":["keyword","another keyword"]}
Use double quotes and no markdown fences or commentary.
</output_format>`
	userPrompt := `Create ` + tier.Label + ` filtering keywords in ` + language + `.

<request>
- Filtering strength: ` + tier.Label + `
- Strength guidance: ` + tier.Instruction + `
- Output language: ` + language + `
- Keyword count: ` + strconv.Itoa(tier.Minimum) + ` to ` + strconv.Itoa(tier.Maximum) + `
</request>

Return only the JSON object defined by the output contract.`
	return systemPrompt, userPrompt
}

func normalizeAISpamKeywords(raw string, minimum, maximum int) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	var values []string
	if start := strings.Index(trimmed, "["); start >= 0 {
		if end := strings.LastIndex(trimmed, "]"); end > start {
			arrayCandidate := trimmed[start : end+1]
			var direct []string
			if json.Unmarshal([]byte(arrayCandidate), &direct) == nil {
				values = direct
			}
		}
	}
	if start := strings.Index(trimmed, "{"); start >= 0 {
		if end := strings.LastIndex(trimmed, "}"); end > start {
			trimmed = trimmed[start : end+1]
		}
	}
	if values == nil {
		var envelope struct {
			Keywords []string `json:"keywords"`
		}
		if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil {
			return nil, err
		}
		values = envelope.Keywords
	}
	keywords := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		keyword := strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
		if keyword == "" || len(keyword) > maxKeywordLength {
			continue
		}
		key := strings.ToLower(keyword)
		if seen[key] {
			continue
		}
		seen[key] = true
		keywords = append(keywords, keyword)
		if len(keywords) == maximum {
			break
		}
	}
	if len(keywords) < minimum {
		return nil, errors.New("not enough valid spam keywords")
	}
	return keywords, nil
}
