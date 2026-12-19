import { computed } from "vue";
import { createI18n } from "vue-i18n";
import enUS from "./locales/en-US.json";
import type { AIOutputLanguage } from "./types";

export const localeOptions = [
  { code: "zh-CN", nativeName: "简体中文", englishName: "Chinese (Simplified)" },
  { code: "zh-TW", nativeName: "繁體中文", englishName: "Chinese (Traditional)" },
  { code: "en-US", nativeName: "English", englishName: "English (United States)" },
  { code: "es-ES", nativeName: "Español", englishName: "Spanish (Spain)" },
  { code: "fr-FR", nativeName: "Français", englishName: "French (France)" },
  { code: "de-DE", nativeName: "Deutsch", englishName: "German (Germany)" },
  { code: "pt-BR", nativeName: "Português", englishName: "Portuguese (Brazil)" },
  { code: "ja-JP", nativeName: "日本語", englishName: "Japanese (Japan)" },
  { code: "ko-KR", nativeName: "한국어", englishName: "Korean (South Korea)" },
  { code: "ar-SA", nativeName: "العربية", englishName: "Arabic (Saudi Arabia)" },
  { code: "hi-IN", nativeName: "हिन्दी", englishName: "Hindi (India)" },
  { code: "ru-RU", nativeName: "Русский", englishName: "Russian (Russia)" },
  { code: "id-ID", nativeName: "Bahasa Indonesia", englishName: "Indonesian (Indonesia)" },
] as const;

export type Locale = (typeof localeOptions)[number]["code"];
export type TextDirection = "ltr" | "rtl";

const localeCodes = new Set<string>(localeOptions.map((option) => option.code));
const defaultMessages: Record<string, Record<string, string>> = {
  "en-US": enUS,
};
const localeAliases: Record<string, Locale> = {
  ar: "ar-SA",
  de: "de-DE",
  en: "en-US",
  es: "es-ES",
  fr: "fr-FR",
  hi: "hi-IN",
  id: "id-ID",
  in: "id-ID",
  ja: "ja-JP",
  ko: "ko-KR",
  pt: "pt-BR",
  ru: "ru-RU",
  zh: "zh-CN",
};
const storageKey = "openmailx-locale";
let activeLocale: Locale = "en-US";

function isolateRtlFallback(translated: string, key: string): string {
  if (activeLocale !== "ar-SA" || i18n.global.te(key, activeLocale)) return translated;
  return `\u2066${translated}\u2069`;
}

export const i18n = createI18n({
  legacy: false,
  locale: "en-US" as Locale,
  fallbackLocale: "en-US" as Locale,
  messages: defaultMessages,
  flatJson: true,
  missingWarn: false,
  fallbackWarn: false,
});

i18n.global.setPostTranslationHandler((translated, key) => {
  return typeof translated === "string" ? isolateRtlFallback(translated, key) : translated;
});

export const locale = computed(() => i18n.global.locale.value as Locale);

function normalizeLocale(input?: string | null): Locale | null {
  if (!input) return null;
  if (localeCodes.has(input)) return input as Locale;
  const parts = input.replaceAll("_", "-").split("-").map((part) => part.toLowerCase());
  const [language] = parts;
  const lowerLanguage = language.toLowerCase();
  if (lowerLanguage === "zh") {
    return parts.includes("hant") || parts.some((part) => part === "tw" || part === "hk" || part === "mo")
      ? "zh-TW"
      : "zh-CN";
  }
  if (lowerLanguage === "pt") return "pt-BR";
  return localeAliases[lowerLanguage] ?? null;
}

function preferredLocale(): Locale {
  const requested = normalizeLocale(new URLSearchParams(window.location.search).get("locale"));
  if (requested) return requested;
  const saved = normalizeLocale(localStorage.getItem(storageKey));
  if (saved) return saved;
  const browserLocales = navigator.languages?.length ? navigator.languages : [navigator.language];
  for (const candidate of browserLocales) {
    const normalized = normalizeLocale(candidate);
    if (normalized) return normalized;
  }
  return "en-US";
}

async function loadLocaleMessages(next: Locale): Promise<void> {
  if (i18n.global.availableLocales.includes(next)) return;
  let messages: Record<string, string>;
  switch (next) {
    case "zh-CN":
      messages = (await import("./locales/zh-CN.json")).default;
      break;
    case "zh-TW":
      messages = (await import("./locales/zh-TW.json")).default;
      break;
    case "es-ES":
      messages = (await import("./locales/es-ES.json")).default;
      break;
    case "fr-FR":
      messages = (await import("./locales/fr-FR.json")).default;
      break;
    case "de-DE":
      messages = (await import("./locales/de-DE.json")).default;
      break;
    case "pt-BR":
      messages = (await import("./locales/pt-BR.json")).default;
      break;
    case "ja-JP":
      messages = (await import("./locales/ja-JP.json")).default;
      break;
    case "ko-KR":
      messages = (await import("./locales/ko-KR.json")).default;
      break;
    case "ar-SA":
      messages = (await import("./locales/ar-SA.json")).default;
      break;
    case "hi-IN":
      messages = (await import("./locales/hi-IN.json")).default;
      break;
    case "ru-RU":
      messages = (await import("./locales/ru-RU.json")).default;
      break;
    case "id-ID":
      messages = (await import("./locales/id-ID.json")).default;
      break;
    default:
      return;
  }
  i18n.global.setLocaleMessage(next, messages);
}

export function textDirection(value: Locale = locale.value): TextDirection {
  return value === "ar-SA" ? "rtl" : "ltr";
}

export function localeToAIOutputLanguage(value: Locale | string): AIOutputLanguage {
  switch (value) {
    case "zh-CN":
      return "zh-CN";
    case "zh-TW":
      return "zh-TW";
    case "es-ES":
      return "es";
    case "fr-FR":
      return "fr";
    case "de-DE":
      return "de";
    case "pt-BR":
      return "pt";
    case "ja-JP":
      return "ja";
    case "ko-KR":
      return "ko";
    case "ar-SA":
      return "ar";
    case "hi-IN":
      return "hi";
    case "ru-RU":
      return "ru";
    case "id-ID":
      return "id";
    default:
      return "en";
  }
}

function applyDocumentLocale(next: Locale): void {
  document.documentElement.lang = next;
  document.documentElement.dir = textDirection(next);
  document.documentElement.dataset.locale = next;
}

export async function initializeI18n(): Promise<void> {
  const next = preferredLocale();
  await loadLocaleMessages(next);
  activeLocale = next;
  i18n.global.locale.value = next;
  applyDocumentLocale(next);
}

export async function setLocale(next: Locale): Promise<void> {
  await loadLocaleMessages(next);
  activeLocale = next;
  i18n.global.locale.value = next;
  localStorage.setItem(storageKey, next);
  applyDocumentLocale(next);
}

export function translate(key: string, named?: Record<string, unknown>): string {
  return named ? i18n.global.t(key, named) : i18n.global.t(key);
}
