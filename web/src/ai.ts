import { api } from "./api";
import { locale, localeToAIOutputLanguage } from "./i18n";
import { state } from "./workspace";
import type {
  AIAttachmentFilterInput,
  AIAttachmentFilterResult,
  AIAssistantActionInput,
  AIAssistantActionResult,
  AIAssistantDailySummaryInput,
  AIAssistantFeatures,
  AISpamKeywordLevel,
  AISpamKeywordResult,
  AIOutputLanguage,
  AIReasoningEffort,
  AIPolishStyle,
  AITranslationTarget,
} from "./types";

export interface AIProviderPreset {
  id: string;
  label: string;
  baseUrl: string;
  model: string;
  local?: boolean;
}

export const aiProviderPresets: AIProviderPreset[] = [
  {
    id: "openai",
    label: "OpenAI",
    baseUrl: "https://api.openai.com/v1",
    model: "gpt-5-mini",
  },
  {
    id: "deepseek",
    label: "DeepSeek",
    baseUrl: "https://api.deepseek.com/v1",
    model: "deepseek-chat",
  },
  {
    id: "openrouter",
    label: "OpenRouter",
    baseUrl: "https://openrouter.ai/api/v1",
    model: "openai/gpt-4.1-mini",
  },
  {
    id: "qwen",
    label: "通义千问 / DashScope",
    baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1",
    model: "qwen-plus",
  },
  {
    id: "kimi",
    label: "Kimi / Moonshot",
    baseUrl: "https://api.moonshot.cn/v1",
    model: "kimi-k2.5",
  },
  {
    id: "siliconflow",
    label: "SiliconFlow",
    baseUrl: "https://api.siliconflow.cn/v1",
    model: "deepseek-ai/DeepSeek-V3.2",
  },
  {
    id: "ollama",
    label: "Ollama",
    baseUrl: "http://localhost:11434/v1",
    model: "qwen3:8b",
    local: true,
  },
  {
    id: "custom",
    label: "Custom OpenAI-compatible",
    baseUrl: "",
    model: "",
  },
];

export const aiReasoningOptions: Array<{ id: AIReasoningEffort; key: string }> = [
  { id: "off", key: "settings.ai.reasoning.off" },
  { id: "low", key: "settings.ai.reasoning.low" },
  { id: "medium", key: "settings.ai.reasoning.medium" },
  { id: "high", key: "settings.ai.reasoning.high" },
];

export const aiPolishStyleOptions: Array<{ id: AIPolishStyle; key: string }> = [
  { id: "natural", key: "compose.ai.style.natural" },
  { id: "concise", key: "compose.ai.style.concise" },
  { id: "friendly", key: "compose.ai.style.friendly" },
  { id: "formal", key: "compose.ai.style.formal" },
];

export const aiOutputLanguageOptions: Array<{ id: AIOutputLanguage; key: string }> = [
  { id: "zh-CN", key: "compose.ai.language.zhCN" },
  { id: "zh-TW", key: "compose.ai.language.zhTW" },
  { id: "en", key: "compose.ai.language.en" },
  { id: "es", key: "compose.ai.language.es" },
  { id: "fr", key: "compose.ai.language.fr" },
  { id: "de", key: "compose.ai.language.de" },
  { id: "pt", key: "compose.ai.language.pt" },
  { id: "ja", key: "compose.ai.language.ja" },
  { id: "ko", key: "compose.ai.language.ko" },
  { id: "ar", key: "compose.ai.language.ar" },
  { id: "hi", key: "compose.ai.language.hi" },
  { id: "ru", key: "compose.ai.language.ru" },
  { id: "id", key: "compose.ai.language.id" },
];

export const aiTranslationOptions: Array<{ id: AITranslationTarget; key: string }> = [
  { id: "bilingual", key: "compose.ai.language.bilingual" },
  ...aiOutputLanguageOptions,
];

const aiOutputLanguageIDs = new Set<AIOutputLanguage>(
  aiOutputLanguageOptions.map((option) => option.id),
);

export function defaultResultLanguage(): AIOutputLanguage {
  const configured = state.translationConfig.resultLanguage;
  return aiOutputLanguageIDs.has(configured)
    ? configured
    : localeToAIOutputLanguage(locale.value);
}

export function aiAssistantReady(): boolean {
  const config = state.aiAssistantConfig;
  return Boolean(config.enabled && config.baseUrl.trim() && config.model.trim());
}

export function aiAssistantFeatureEnabled(feature: keyof AIAssistantFeatures): boolean {
  return aiAssistantReady() && Boolean(state.aiAssistantConfig.features?.[feature]);
}

export function generateAISpamKeywords(level: AISpamKeywordLevel): Promise<AISpamKeywordResult> {
  return api.post<AISpamKeywordResult>("/api/v1/mail/spam-filter/ai-keywords", {
    level,
    outputLanguage: defaultResultLanguage(),
  });
}

export function generateAIAttachmentFilter(
  input: AIAttachmentFilterInput,
): Promise<AIAttachmentFilterResult> {
  return api.post<AIAttachmentFilterResult>("/api/v1/attachments/collection/ai-filter", {
    ...input,
    outputLanguage: input.outputLanguage ?? defaultResultLanguage(),
  });
}

export function runAIAssistantAction(input: AIAssistantActionInput): Promise<AIAssistantActionResult> {
  return api.post<AIAssistantActionResult>("/api/v1/ai-assistant/actions", {
    ...input,
    outputLanguage: input.outputLanguage ?? defaultResultLanguage(),
  });
}

export function runAIDailySummary(input: AIAssistantDailySummaryInput): Promise<AIAssistantActionResult> {
  return api.post<AIAssistantActionResult>("/api/v1/ai-assistant/daily-summary", {
    ...input,
    outputLanguage: input.outputLanguage ?? defaultResultLanguage(),
  });
}
