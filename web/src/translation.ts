import { api } from "./api";
import { state } from "./workspace";
import type {
  TranslationActionInput,
  TranslationActionResult,
  TranslationConfigInput,
  TranslationProvider,
  TranslationTestResult,
} from "./types";

export interface TranslationProviderPreset {
  id: TranslationProvider;
  key: string;
  detailKey: string;
}

export const translationProviderPresets: TranslationProviderPreset[] = [
  {
    id: "mymemory",
    key: "settings.translation.providers.mymemory",
    detailKey: "settings.translation.providers.mymemoryNote",
  },
  {
    id: "microsoft",
    key: "settings.translation.providers.microsoft",
    detailKey: "settings.translation.providers.microsoftNote",
  },
];

export function translationReady(): boolean {
  const config = state.translationConfig;
  if (!config.enabled) return false;
  if (config.provider === "microsoft") {
    return Boolean(config.microsoftApiKeyConfigured && config.microsoftRegion.trim());
  }
  return config.provider === "mymemory";
}

export function runTranslation(input: TranslationActionInput): Promise<TranslationActionResult> {
  return api.post<TranslationActionResult>("/api/v1/translation/actions", input);
}

export function testTranslationProvider(
  input: TranslationConfigInput,
): Promise<TranslationTestResult> {
  return api.post<TranslationTestResult>("/api/v1/translation/test", input);
}
