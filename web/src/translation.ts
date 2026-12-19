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
    id: "microsoft",
    key: "settings.translation.providers.microsoft",
    detailKey: "settings.translation.providers.microsoftNote",
  },
  {
    id: "mymemory",
    key: "settings.translation.providers.mymemory",
    detailKey: "settings.translation.providers.mymemoryNote",
  },
];

export function translationReady(): boolean {
  const config = state.translationConfig;
  return Boolean(config.enabled && config.provider);
}

export function runTranslation(input: TranslationActionInput): Promise<TranslationActionResult> {
  return api.post<TranslationActionResult>("/api/v1/translation/actions", input);
}

export function testTranslationProvider(
  input: TranslationConfigInput,
): Promise<TranslationTestResult> {
  return api.post<TranslationTestResult>("/api/v1/translation/test", input);
}
