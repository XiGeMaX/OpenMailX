import { ref } from "vue";
import {
  DEFAULT_ASCII_BACKGROUND_PRESET,
  isAsciiBackgroundPreset,
  type AsciiBackgroundPreset,
} from "./asciiBackground";
import type { ThemeMode } from "./types";

export const DEFAULT_THEME_ACCENT = "#2563d9";
export const BACKGROUND_BLUR_MAX = 64;
export const BACKGROUND_BLUR_STEP = 0.1;
export const BACKGROUND_BLUR_DEFAULT = 20;
export const BACKGROUND_OPACITY_DEFAULT = 45;
export const MAX_BACKGROUND_BYTES = 12 * 1024 * 1024;
export const ACCEPTED_BACKGROUND_TYPES = ["image/png", "image/jpeg", "image/webp", "image/avif"] as const;
export const INTERFACE_SCALE_MIN = 80;
export const INTERFACE_SCALE_MAX = 150;
export const INTERFACE_SCALE_STEP = 5;
export const INTERFACE_SCALE_DEFAULT = 100;
export const MAIL_PANE_WIDTH_MIN = 260;
export const MAIL_PANE_WIDTH_MAX = 620;
export const MAIL_PANE_WIDTH_DEFAULT = 386;
export const SETTINGS_NAV_WIDTH_MIN = 168;
export const SETTINGS_NAV_WIDTH_MAX = 336;
export const SETTINGS_NAV_WIDTH_DEFAULT = 280;
export const SETTINGS_CONTENT_MIN_WIDTH = 420;
export const MATERIAL_OPACITY_MIN = 5;
export const MATERIAL_OPACITY_MAX = 100;
export const MATERIAL_OPACITY_DEFAULT = 64;

export const ACCENT_PRESETS = [
  {
    id: "default",
    color: null,
    swatch: "#2563d9",
    labelKey: "settings.appearance.accentColors.default",
  },
  {
    id: "teal",
    color: "#0c7a89",
    swatch: "#0c7a89",
    labelKey: "settings.appearance.accentColors.teal",
  },
  {
    id: "emerald",
    color: "#0d7d60",
    swatch: "#0d7d60",
    labelKey: "settings.appearance.accentColors.emerald",
  },
  {
    id: "amber",
    color: "#9a5707",
    swatch: "#9a5707",
    labelKey: "settings.appearance.accentColors.amber",
  },
  {
    id: "coral",
    color: "#b94b2d",
    swatch: "#b94b2d",
    labelKey: "settings.appearance.accentColors.coral",
  },
  {
    id: "rose",
    color: "#b23868",
    swatch: "#b23868",
    labelKey: "settings.appearance.accentColors.rose",
  },
  {
    id: "plum",
    color: "#8e3779",
    swatch: "#8e3779",
    labelKey: "settings.appearance.accentColors.plum",
  },
  {
    id: "violet",
    color: "#6343b3",
    swatch: "#6343b3",
    labelKey: "settings.appearance.accentColors.violet",
  },
  {
    id: "indigo",
    color: "#4350b4",
    swatch: "#4350b4",
    labelKey: "settings.appearance.accentColors.indigo",
  },
  {
    id: "slate",
    color: "#526074",
    swatch: "#526074",
    labelKey: "settings.appearance.accentColors.slate",
  },
] as const;

const storageKeys = {
  theme: "openmailx-theme",
  motion: "openmailx-motion",
  transparency: "openmailx-transparency",
  contrast: "openmailx-contrast",
  mailGradient: "openmailx-mail-gradient-v2",
  interfaceScale: "openmailx-interface-scale",
  accent: "openmailx-accent",
  backgroundBlur: "openmailx-background-blur",
  backgroundOpacity: "openmailx-background-opacity",
  backgroundMode: "openmailx-background-mode",
  asciiBackgroundPreset: "openmailx-ascii-background",
  asciiSyncAnimation: "openmailx-ascii-sync-animation",
  materialOpacity: "openmailx-material-opacity",
  mailPaneWidth: "openmailx-mail-pane-width",
  settingsNavWidth: "openmailx-settings-nav-width",
} as const;
const backgroundDatabase = "openmailx-appearance";
const backgroundStore = "assets";
const backgroundRecordId = "global-background";

interface StoredBackground {
  id: typeof backgroundRecordId;
  blob: Blob;
  name: string;
  updatedAt: number;
}

export type BackgroundMode = "image" | "ascii";

function readTheme(): ThemeMode {
  const saved = localStorage.getItem(storageKeys.theme);
  return saved === "light" || saved === "dark" || saved === "system" ? saved : "system";
}

function readBackgroundMode(): BackgroundMode {
  return localStorage.getItem(storageKeys.backgroundMode) === "ascii" ? "ascii" : "image";
}

function readAsciiBackgroundPreset(): AsciiBackgroundPreset {
  const saved = localStorage.getItem(storageKeys.asciiBackgroundPreset);
  return isAsciiBackgroundPreset(saved) ? saved : DEFAULT_ASCII_BACKGROUND_PRESET;
}

function readNumber(key: string, fallback: number, min: number, max: number): number {
  const raw = localStorage.getItem(key);
  if (raw === null || raw.trim() === "") return fallback;
  const parsed = Number(raw);
  return Number.isFinite(parsed) ? Math.min(max, Math.max(min, parsed)) : fallback;
}

function readInterfaceScale(): number {
  const value = readNumber(
    storageKeys.interfaceScale,
    INTERFACE_SCALE_DEFAULT,
    INTERFACE_SCALE_MIN,
    INTERFACE_SCALE_MAX,
  );
  return Math.round(value / INTERFACE_SCALE_STEP) * INTERFACE_SCALE_STEP;
}

function normalizeHex(value: string | null): string | null {
  if (!value) return null;
  const normalized = value.trim().toLowerCase();
  return /^#[0-9a-f]{6}$/.test(normalized) ? normalized : null;
}

function parseHex(value: string): [number, number, number] {
  return [
    Number.parseInt(value.slice(1, 3), 16),
    Number.parseInt(value.slice(3, 5), 16),
    Number.parseInt(value.slice(5, 7), 16),
  ];
}

function toHex(channels: [number, number, number]): string {
  return `#${channels.map((channel) => Math.round(channel).toString(16).padStart(2, "0")).join("")}`;
}

function relativeLuminance(value: string): number {
  const [red, green, blue] = parseHex(value).map((channel) => {
    const normalized = channel / 255;
    return normalized <= 0.04045 ? normalized / 12.92 : ((normalized + 0.055) / 1.055) ** 2.4;
  });
  return red * 0.2126 + green * 0.7152 + blue * 0.0722;
}

function moveToward(value: string, target: number, amount: number): string {
  const channels = parseHex(value);
  return toHex(channels.map((channel) => channel + (target - channel) * amount) as [number, number, number]);
}

function accessibleAccent(value: string, minimum: number | null, maximum: number | null): string {
  let result = value;
  for (let attempt = 0; attempt < 24; attempt += 1) {
    const luminance = relativeLuminance(result);
    if (minimum !== null && luminance < minimum) {
      result = moveToward(result, 255, 0.08);
      continue;
    }
    if (maximum !== null && luminance > maximum) {
      result = moveToward(result, 0, 0.08);
      continue;
    }
    break;
  }
  return result;
}

const storedAccent = normalizeHex(localStorage.getItem(storageKeys.accent));

export const theme = ref<ThemeMode>(readTheme());
export const reducedMotion = ref(localStorage.getItem(storageKeys.motion) === "reduced");
export const reducedTransparency = ref(localStorage.getItem(storageKeys.transparency) === "reduced");
export const highContrast = ref(localStorage.getItem(storageKeys.contrast) === "high");
export const mailPageGradient = ref(localStorage.getItem(storageKeys.mailGradient) !== "off");
export const interfaceScale = ref(readInterfaceScale());
export const mailPaneWidth = ref(
  Math.round(
    readNumber(
      storageKeys.mailPaneWidth,
      MAIL_PANE_WIDTH_DEFAULT,
      MAIL_PANE_WIDTH_MIN,
      MAIL_PANE_WIDTH_MAX,
    ),
  ),
);
export const settingsNavWidth = ref(
  Math.round(
    readNumber(
      storageKeys.settingsNavWidth,
      SETTINGS_NAV_WIDTH_DEFAULT,
      SETTINGS_NAV_WIDTH_MIN,
      SETTINGS_NAV_WIDTH_MAX,
    ),
  ),
);
export const accentEnabled = ref(Boolean(storedAccent));
export const accentColor = ref(storedAccent ?? DEFAULT_THEME_ACCENT);
export const backgroundBlur = ref(
  readNumber(storageKeys.backgroundBlur, BACKGROUND_BLUR_DEFAULT, 0, BACKGROUND_BLUR_MAX),
);
export const backgroundOpacity = ref(
  readNumber(storageKeys.backgroundOpacity, BACKGROUND_OPACITY_DEFAULT, 0, 100),
);
export const materialOpacity = ref(
  readNumber(
    storageKeys.materialOpacity,
    MATERIAL_OPACITY_DEFAULT,
    MATERIAL_OPACITY_MIN,
    MATERIAL_OPACITY_MAX,
  ),
);
export const backgroundImageUrl = ref("");
export const backgroundName = ref("");
export const backgroundMode = ref<BackgroundMode>(readBackgroundMode());
export const asciiBackgroundPreset = ref<AsciiBackgroundPreset>(readAsciiBackgroundPreset());
export const asciiSyncAnimation = ref(
  localStorage.getItem(storageKeys.asciiSyncAnimation) !== "off",
);

export type AppearanceProfileClass = "desktop" | "mobile";

export interface AppearanceProfile {
  version: 1;
  theme: ThemeMode;
  accent: string | null;
  reducedMotion: boolean;
  reducedTransparency: boolean;
  highContrast: boolean;
  mailPageGradient: boolean;
  interfaceScale: number;
  mailPaneWidth: number;
  settingsNavWidth: number;
  backgroundBlur: number;
  backgroundOpacity: number;
  materialOpacity: number;
  backgroundMode: BackgroundMode;
  asciiBackgroundPreset: AsciiBackgroundPreset;
  asciiSyncAnimation: boolean;
}

export function appearanceProfileSignature(profile: AppearanceProfile): string {
  return JSON.stringify([
    profile.version,
    profile.theme,
    profile.accent,
    profile.reducedMotion,
    profile.reducedTransparency,
    profile.highContrast,
    profile.mailPageGradient,
    profile.interfaceScale,
    profile.mailPaneWidth,
    profile.settingsNavWidth,
    profile.backgroundBlur,
    profile.backgroundOpacity,
    profile.materialOpacity,
    profile.backgroundMode,
    profile.asciiBackgroundPreset,
    profile.asciiSyncAnimation,
  ]);
}

export function currentAppearanceProfile(): AppearanceProfile {
  return {
    version: 1,
    theme: theme.value,
    accent: accentEnabled.value ? accentColor.value : null,
    reducedMotion: reducedMotion.value,
    reducedTransparency: reducedTransparency.value,
    highContrast: highContrast.value,
    mailPageGradient: mailPageGradient.value,
    interfaceScale: interfaceScale.value,
    mailPaneWidth: mailPaneWidth.value,
    settingsNavWidth: settingsNavWidth.value,
    backgroundBlur: backgroundBlur.value,
    backgroundOpacity: backgroundOpacity.value,
    materialOpacity: materialOpacity.value,
    backgroundMode: backgroundMode.value,
    asciiBackgroundPreset: asciiBackgroundPreset.value,
    asciiSyncAnimation: asciiSyncAnimation.value,
  };
}

function profileBoolean(value: unknown, fallback: boolean): boolean {
  return typeof value === "boolean" ? value : fallback;
}

function profileNumber(value: unknown, fallback: number, minimum: number, maximum: number): number {
  return typeof value === "number" && Number.isFinite(value)
    ? Math.min(maximum, Math.max(minimum, value))
    : fallback;
}

function normalizeAppearanceProfile(value: unknown): AppearanceProfile | null {
  if (!value || typeof value !== "object") return null;
  const profile = value as Record<string, unknown>;
  if (profile.version !== 1) return null;
  const themeValue =
    profile.theme === "light" || profile.theme === "dark" || profile.theme === "system"
      ? profile.theme
      : "system";
  const accent = typeof profile.accent === "string" ? normalizeHex(profile.accent) : null;
  const scale = profileNumber(
    profile.interfaceScale,
    INTERFACE_SCALE_DEFAULT,
    INTERFACE_SCALE_MIN,
    INTERFACE_SCALE_MAX,
  );
  return {
    version: 1,
    theme: themeValue,
    accent,
    reducedMotion: profileBoolean(profile.reducedMotion, false),
    reducedTransparency: profileBoolean(profile.reducedTransparency, false),
    highContrast: profileBoolean(profile.highContrast, false),
    mailPageGradient: profileBoolean(profile.mailPageGradient, true),
    interfaceScale: Math.round(scale / INTERFACE_SCALE_STEP) * INTERFACE_SCALE_STEP,
    mailPaneWidth: Math.round(
      profileNumber(
        profile.mailPaneWidth,
        MAIL_PANE_WIDTH_DEFAULT,
        MAIL_PANE_WIDTH_MIN,
        MAIL_PANE_WIDTH_MAX,
      ),
    ),
    settingsNavWidth: Math.round(
      profileNumber(
        profile.settingsNavWidth,
        SETTINGS_NAV_WIDTH_DEFAULT,
        SETTINGS_NAV_WIDTH_MIN,
        SETTINGS_NAV_WIDTH_MAX,
      ),
    ),
    backgroundBlur: profileNumber(
      profile.backgroundBlur,
      BACKGROUND_BLUR_DEFAULT,
      0,
      BACKGROUND_BLUR_MAX,
    ),
    backgroundOpacity: profileNumber(
      profile.backgroundOpacity,
      BACKGROUND_OPACITY_DEFAULT,
      0,
      100,
    ),
    materialOpacity: profileNumber(
      profile.materialOpacity,
      MATERIAL_OPACITY_DEFAULT,
      MATERIAL_OPACITY_MIN,
      MATERIAL_OPACITY_MAX,
    ),
    backgroundMode: profile.backgroundMode === "ascii" ? "ascii" : "image",
    asciiBackgroundPreset:
      typeof profile.asciiBackgroundPreset === "string" &&
      isAsciiBackgroundPreset(profile.asciiBackgroundPreset)
        ? profile.asciiBackgroundPreset
        : DEFAULT_ASCII_BACKGROUND_PRESET,
    asciiSyncAnimation: profileBoolean(profile.asciiSyncAnimation, true),
  };
}

export function applyAppearanceProfile(value: unknown): boolean {
  const profile = normalizeAppearanceProfile(value);
  if (!profile) return false;
  if (
    appearanceProfileSignature(profile) ===
    appearanceProfileSignature(currentAppearanceProfile())
  ) {
    return true;
  }
  theme.value = profile.theme;
  reducedMotion.value = profile.reducedMotion;
  reducedTransparency.value = profile.reducedTransparency;
  highContrast.value = profile.highContrast;
  mailPageGradient.value = profile.mailPageGradient;
  interfaceScale.value = profile.interfaceScale;
  mailPaneWidth.value = profile.mailPaneWidth;
  settingsNavWidth.value = profile.settingsNavWidth;
  accentEnabled.value = profile.accent !== null;
  accentColor.value = profile.accent ?? DEFAULT_THEME_ACCENT;
  backgroundBlur.value = profile.backgroundBlur;
  backgroundOpacity.value = profile.backgroundOpacity;
  materialOpacity.value = profile.materialOpacity;
  backgroundMode.value = profile.backgroundMode;
  asciiBackgroundPreset.value = profile.asciiBackgroundPreset;
  asciiSyncAnimation.value = profile.asciiSyncAnimation;
  applyAppearance();
  return true;
}

export function resetAppearanceToDefaults(): void {
  theme.value = "system";
  reducedMotion.value = false;
  reducedTransparency.value = false;
  highContrast.value = false;
  mailPageGradient.value = true;
  interfaceScale.value = INTERFACE_SCALE_DEFAULT;
  mailPaneWidth.value = MAIL_PANE_WIDTH_DEFAULT;
  settingsNavWidth.value = SETTINGS_NAV_WIDTH_DEFAULT;
  accentEnabled.value = false;
  accentColor.value = DEFAULT_THEME_ACCENT;
  backgroundBlur.value = BACKGROUND_BLUR_DEFAULT;
  backgroundOpacity.value = BACKGROUND_OPACITY_DEFAULT;
  materialOpacity.value = MATERIAL_OPACITY_DEFAULT;
  backgroundMode.value = "image";
  asciiBackgroundPreset.value = DEFAULT_ASCII_BACKGROUND_PRESET;
  asciiSyncAnimation.value = true;
  applyAppearance();
}

export function interfaceScaleFactor(): number {
  return interfaceScale.value / 100;
}

// CSS zoom keeps pointer coordinates in viewport pixels. Convert them back to
// the layout pixel space before applying them to sizes and transforms.
export function viewportPixelsToLayout(value: number): number {
  return value / interfaceScaleFactor();
}

function openBackgroundDatabase(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    if (!("indexedDB" in window)) {
      reject(new Error("IndexedDB is unavailable"));
      return;
    }
    const request = indexedDB.open(backgroundDatabase, 1);
    request.onupgradeneeded = () => {
      const database = request.result;
      if (!database.objectStoreNames.contains(backgroundStore)) {
        database.createObjectStore(backgroundStore, { keyPath: "id" });
      }
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error ?? new Error("Unable to open appearance storage"));
    request.onblocked = () => reject(new Error("Appearance storage is busy"));
  });
}

async function readStoredBackground(): Promise<StoredBackground | null> {
  const database = await openBackgroundDatabase();
  return new Promise((resolve, reject) => {
    const transaction = database.transaction(backgroundStore, "readonly");
    const request = transaction.objectStore(backgroundStore).get(backgroundRecordId);
    request.onsuccess = () => resolve((request.result as StoredBackground | undefined) ?? null);
    request.onerror = () => reject(request.error ?? new Error("Unable to read the background"));
    transaction.oncomplete = () => database.close();
    transaction.onabort = () => {
      database.close();
      reject(transaction.error ?? new Error("Unable to read the background"));
    };
  });
}

async function writeStoredBackground(record: StoredBackground): Promise<void> {
  const database = await openBackgroundDatabase();
  return new Promise((resolve, reject) => {
    const transaction = database.transaction(backgroundStore, "readwrite");
    transaction.objectStore(backgroundStore).put(record);
    transaction.oncomplete = () => {
      database.close();
      resolve();
    };
    transaction.onerror = () => reject(transaction.error ?? new Error("Unable to save the background"));
    transaction.onabort = () => reject(transaction.error ?? new Error("Unable to save the background"));
  });
}

async function deleteStoredBackground(): Promise<void> {
  const database = await openBackgroundDatabase();
  return new Promise((resolve, reject) => {
    const transaction = database.transaction(backgroundStore, "readwrite");
    transaction.objectStore(backgroundStore).delete(backgroundRecordId);
    transaction.oncomplete = () => {
      database.close();
      resolve();
    };
    transaction.onerror = () => reject(transaction.error ?? new Error("Unable to remove the background"));
    transaction.onabort = () => reject(transaction.error ?? new Error("Unable to remove the background"));
  });
}

export function setThemeAccent(color: string | null): void {
  if (color === null) {
    accentEnabled.value = false;
    accentColor.value = DEFAULT_THEME_ACCENT;
    return;
  }
  const normalized = normalizeHex(color);
  if (!normalized) return;
  accentColor.value = normalized;
  accentEnabled.value = true;
}

export function setBackgroundMode(mode: BackgroundMode): void {
  backgroundMode.value = mode;
  applyAppearance();
}

export function setAsciiBackgroundPreset(preset: AsciiBackgroundPreset): void {
  asciiBackgroundPreset.value = preset;
  backgroundMode.value = "ascii";
  applyAppearance();
}

export function setMailPaneWidth(value: number, persist = true): void {
  const normalized = Math.min(
    MAIL_PANE_WIDTH_MAX,
    Math.max(MAIL_PANE_WIDTH_MIN, Math.round(value)),
  );
  mailPaneWidth.value = normalized;
  document.documentElement.style.setProperty(
    "--mail-pane-width",
    `${normalized}px`,
  );
  if (persist) {
    localStorage.setItem(storageKeys.mailPaneWidth, String(normalized));
  }
}

export function setSettingsNavWidth(value: number, persist = true): void {
  const normalized = Math.min(
    SETTINGS_NAV_WIDTH_MAX,
    Math.max(SETTINGS_NAV_WIDTH_MIN, Math.round(value)),
  );
  settingsNavWidth.value = normalized;
  document.documentElement.style.setProperty(
    "--settings-nav-width",
    `${normalized}px`,
  );
  if (persist) {
    localStorage.setItem(storageKeys.settingsNavWidth, String(normalized));
  }
}

export function applyAppearance(): void {
  const root = document.documentElement;
  const scale = interfaceScaleFactor();
  if (scale === 1) root.style.removeProperty("zoom");
  else root.style.zoom = String(scale);
  if (theme.value === "system") delete root.dataset.theme;
  else root.dataset.theme = theme.value;
  if (reducedMotion.value) root.dataset.motion = "reduced";
  else delete root.dataset.motion;
  if (reducedTransparency.value) root.dataset.transparency = "reduced";
  else delete root.dataset.transparency;
  if (highContrast.value) root.dataset.contrast = "high";
  else delete root.dataset.contrast;
  if (mailPageGradient.value) root.dataset.mailGradient = "on";
  else delete root.dataset.mailGradient;
  root.style.setProperty("--mail-pane-width", `${mailPaneWidth.value}px`);
  root.style.setProperty("--settings-nav-width", `${settingsNavWidth.value}px`);

  if (accentEnabled.value) {
    root.dataset.accent = "custom";
    root.style.setProperty("--theme-accent-light", accessibleAccent(accentColor.value, null, 0.18));
    root.style.setProperty("--theme-accent-dark", accessibleAccent(accentColor.value, 0.28, null));
  } else {
    delete root.dataset.accent;
    root.style.removeProperty("--theme-accent-light");
    root.style.removeProperty("--theme-accent-dark");
  }

  root.style.setProperty("--app-background-blur", `${backgroundBlur.value}px`);
  root.style.setProperty("--app-background-opacity", String(backgroundOpacity.value / 100));
  root.style.setProperty(
    "--material-opacity",
    `${reducedTransparency.value ? 100 : materialOpacity.value}%`,
  );
  const imageBackgroundActive =
    backgroundMode.value === "image" && Boolean(backgroundImageUrl.value);
  const asciiBackgroundActive = backgroundMode.value === "ascii";
  if (imageBackgroundActive) {
    root.dataset.background = backgroundOpacity.value > 0 ? "custom" : "transparent";
    root.dataset.backgroundKind = "image";
    root.style.setProperty("--app-background-image", `url("${backgroundImageUrl.value}")`);
  } else if (asciiBackgroundActive) {
    root.dataset.background = backgroundOpacity.value > 0 ? "custom" : "transparent";
    root.dataset.backgroundKind = "ascii";
    root.style.removeProperty("--app-background-image");
  } else {
    delete root.dataset.background;
    delete root.dataset.backgroundKind;
    root.style.removeProperty("--app-background-image");
  }

  localStorage.setItem(storageKeys.theme, theme.value);
  localStorage.setItem(storageKeys.motion, reducedMotion.value ? "reduced" : "full");
  localStorage.setItem(storageKeys.transparency, reducedTransparency.value ? "reduced" : "full");
  localStorage.setItem(storageKeys.contrast, highContrast.value ? "high" : "normal");
  localStorage.setItem(storageKeys.mailGradient, mailPageGradient.value ? "on" : "off");
  localStorage.setItem(storageKeys.interfaceScale, String(interfaceScale.value));
  localStorage.setItem(storageKeys.backgroundBlur, String(backgroundBlur.value));
  localStorage.setItem(storageKeys.backgroundOpacity, String(backgroundOpacity.value));
  localStorage.setItem(storageKeys.backgroundMode, backgroundMode.value);
  localStorage.setItem(storageKeys.asciiBackgroundPreset, asciiBackgroundPreset.value);
  localStorage.setItem(storageKeys.asciiSyncAnimation, asciiSyncAnimation.value ? "on" : "off");
  localStorage.setItem(storageKeys.materialOpacity, String(materialOpacity.value));
  localStorage.setItem(storageKeys.mailPaneWidth, String(mailPaneWidth.value));
  localStorage.setItem(storageKeys.settingsNavWidth, String(settingsNavWidth.value));
  if (accentEnabled.value) localStorage.setItem(storageKeys.accent, accentColor.value);
  else localStorage.removeItem(storageKeys.accent);
}

export async function initializeAppearance(): Promise<void> {
  applyAppearance();
  try {
    const saved = await readStoredBackground();
    if (saved?.blob instanceof Blob && saved.blob.size <= MAX_BACKGROUND_BYTES) {
      backgroundName.value = saved.name || "custom-background";
      backgroundImageUrl.value = URL.createObjectURL(saved.blob);
    }
  } catch {
    backgroundImageUrl.value = "";
    backgroundName.value = "";
  }
  applyAppearance();
}

export async function setCustomBackground(
  file: File,
): Promise<"ok" | "unsupported" | "too-large" | "storage"> {
  const supportedType =
    ACCEPTED_BACKGROUND_TYPES.includes(file.type as (typeof ACCEPTED_BACKGROUND_TYPES)[number]) ||
    file.type === "image/jpg" ||
    (file.type === "" && /\.(avif|jpe?g|png|webp)$/i.test(file.name));
  if (!supportedType) {
    return "unsupported";
  }
  if (file.size > MAX_BACKGROUND_BYTES) return "too-large";
  try {
    await writeStoredBackground({
      id: backgroundRecordId,
      blob: file,
      name: file.name,
      updatedAt: Date.now(),
    });
  } catch {
    return "storage";
  }

  const previousUrl = backgroundImageUrl.value;
  backgroundMode.value = "image";
  backgroundImageUrl.value = URL.createObjectURL(file);
  backgroundName.value = file.name;
  if (previousUrl) URL.revokeObjectURL(previousUrl);
  applyAppearance();
  return "ok";
}

export async function clearCustomBackground(): Promise<"ok" | "storage"> {
  try {
    await deleteStoredBackground();
  } catch {
    return "storage";
  }
  if (backgroundImageUrl.value) URL.revokeObjectURL(backgroundImageUrl.value);
  backgroundImageUrl.value = "";
  backgroundName.value = "";
  applyAppearance();
  return "ok";
}

window.addEventListener("beforeunload", () => {
  if (backgroundImageUrl.value) URL.revokeObjectURL(backgroundImageUrl.value);
});
