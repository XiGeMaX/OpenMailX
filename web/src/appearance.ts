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
export const MATERIAL_OPACITY_MIN = 20;
export const MATERIAL_OPACITY_MAX = 100;
export const MATERIAL_OPACITY_DEFAULT = 82;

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
  mailGradient: "openmailx-mail-gradient",
  interfaceScale: "openmailx-interface-scale",
  accent: "openmailx-accent",
  backgroundBlur: "openmailx-background-blur",
  backgroundOpacity: "openmailx-background-opacity",
  backgroundMode: "openmailx-background-mode",
  asciiBackgroundPreset: "openmailx-ascii-background",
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
export const mailPageGradient = ref(localStorage.getItem(storageKeys.mailGradient) === "on");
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
  readNumber(storageKeys.backgroundBlur, 20, 0, BACKGROUND_BLUR_MAX),
);
export const backgroundOpacity = ref(readNumber(storageKeys.backgroundOpacity, 45, 0, 100));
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
