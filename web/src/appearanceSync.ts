import { ref, watch } from "vue";
import { api } from "./api";
import {
  accentColor,
  accentEnabled,
  applyAppearanceProfile,
  appearanceProfileSignature,
  asciiBackgroundPreset,
  asciiSyncAnimation,
  backgroundBlur,
  backgroundMode,
  backgroundOpacity,
  currentAppearanceProfile,
  highContrast,
  interfaceScale,
  mailPageGradient,
  mailPaneWidth,
  materialOpacity,
  reducedMotion,
  reducedTransparency,
  settingsNavWidth,
  theme,
  type AppearanceProfileClass,
} from "./appearance";

export const APPEARANCE_SYNC_SETTING = "appearance.sync";
export const APPEARANCE_DESKTOP_SETTING = "appearance.desktop";
export const APPEARANCE_MOBILE_SETTING = "appearance.mobile";

const PUSH_DEBOUNCE_MS = 450;

interface StoredSettingLike {
  key: string;
  value: string;
}

function detectAppearanceProfileClass(): AppearanceProfileClass {
  if (typeof window === "undefined" || typeof navigator === "undefined") return "desktop";
  const userAgent = navigator.userAgent ?? "";
  if (/Android|iPhone|iPad|iPod|Mobile/i.test(userAgent)) return "mobile";
  if (/Macintosh/i.test(userAgent) && navigator.maxTouchPoints > 1) return "mobile";
  const coarsePointer = window.matchMedia("(pointer: coarse)").matches;
  const compactViewport = window.matchMedia("(max-width: 840px)").matches;
  return coarsePointer && compactViewport ? "mobile" : "desktop";
}

export const appearanceProfileClass = detectAppearanceProfileClass();
export const appearanceSyncEnabled = ref(false);
export const appearanceSyncBusy = ref(false);
export const appearanceSyncError = ref(false);

let initialized = false;
let pushing = false;
let pushTimer: number | undefined;
let lastSyncedSignature = "";
let syncGeneration = 0;

function appearanceProfileKey(): string {
  return appearanceProfileClass === "mobile"
    ? APPEARANCE_MOBILE_SETTING
    : APPEARANCE_DESKTOP_SETTING;
}

function settingPath(key: string): string {
  return `/api/v1/settings/${encodeURIComponent(key)}`;
}

async function patchSetting(key: string, value: string): Promise<void> {
  await api.patch(settingPath(key), { value });
}

async function flushAppearanceSync(): Promise<void> {
  if (pushing || !appearanceSyncEnabled.value) return;
  pushing = true;
  try {
    for (;;) {
      const profile = currentAppearanceProfile();
      const signature = appearanceProfileSignature(profile);
      if (signature === lastSyncedSignature) break;
      await patchSetting(appearanceProfileKey(), JSON.stringify(profile));
      lastSyncedSignature = signature;
      appearanceSyncError.value = false;
      if (
        appearanceProfileSignature(currentAppearanceProfile()) === signature
      ) {
        break;
      }
    }
  } catch {
    appearanceSyncError.value = true;
  } finally {
    pushing = false;
  }
}

function scheduleAppearanceSync(): void {
  if (typeof window === "undefined") return;
  if (pushTimer !== undefined) window.clearTimeout(pushTimer);
  pushTimer = window.setTimeout(() => {
    pushTimer = undefined;
    void flushAppearanceSync();
  }, PUSH_DEBOUNCE_MS);
}

export function initializeAppearanceSync(): void {
  if (initialized || typeof window === "undefined") return;
  initialized = true;
  watch(
    [
      theme,
      reducedMotion,
      reducedTransparency,
      highContrast,
      mailPageGradient,
      interfaceScale,
      mailPaneWidth,
      settingsNavWidth,
      accentEnabled,
      accentColor,
      backgroundBlur,
      backgroundOpacity,
      materialOpacity,
      backgroundMode,
      asciiBackgroundPreset,
      asciiSyncAnimation,
    ],
    () => {
      if (!appearanceSyncEnabled.value) return;
      scheduleAppearanceSync();
    },
    { flush: "post" },
  );
}

export function applySyncedAppearanceSettings(settings: StoredSettingLike[]): void {
  const enabled =
    settings.find((setting) => setting.key === APPEARANCE_SYNC_SETTING)?.value === "enabled";
  appearanceSyncEnabled.value = enabled;
  if (!enabled) {
    lastSyncedSignature = "";
    appearanceSyncError.value = false;
    return;
  }
  const stored = settings.find((setting) => setting.key === appearanceProfileKey())?.value;
  const localSignature = appearanceProfileSignature(currentAppearanceProfile());
  if (pushTimer !== undefined || pushing) return;
  if (lastSyncedSignature !== "" && localSignature !== lastSyncedSignature) {
    scheduleAppearanceSync();
    return;
  }
  if (!stored) {
    lastSyncedSignature = "";
    scheduleAppearanceSync();
    return;
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(stored);
  } catch {
    lastSyncedSignature = "";
    scheduleAppearanceSync();
    return;
  }
  if (!applyAppearanceProfile(parsed)) {
    lastSyncedSignature = "";
    scheduleAppearanceSync();
    return;
  }
  lastSyncedSignature = appearanceProfileSignature(currentAppearanceProfile());
}

export async function setAppearanceSyncEnabled(enabled: boolean): Promise<boolean> {
  if (appearanceSyncBusy.value) return false;
  const generation = syncGeneration;
  appearanceSyncBusy.value = true;
  appearanceSyncError.value = false;
  if (pushTimer !== undefined) {
    window.clearTimeout(pushTimer);
    pushTimer = undefined;
  }
  try {
    if (enabled) {
      const profile = currentAppearanceProfile();
      const signature = appearanceProfileSignature(profile);
      await patchSetting(appearanceProfileKey(), JSON.stringify(profile));
      await patchSetting(APPEARANCE_SYNC_SETTING, "enabled");
      lastSyncedSignature = signature;
    } else {
      await patchSetting(APPEARANCE_SYNC_SETTING, "disabled");
      lastSyncedSignature = "";
    }
    if (generation !== syncGeneration) return false;
    appearanceSyncEnabled.value = enabled;
    if (enabled) scheduleAppearanceSync();
    return true;
  } catch {
    return false;
  } finally {
    if (generation === syncGeneration) appearanceSyncBusy.value = false;
  }
}

export function retryAppearanceSync(): void {
  if (!appearanceSyncEnabled.value) return;
  scheduleAppearanceSync();
}

export function resetAppearanceSync(): void {
  syncGeneration += 1;
  if (pushTimer !== undefined) {
    window.clearTimeout(pushTimer);
    pushTimer = undefined;
  }
  lastSyncedSignature = "";
  appearanceSyncEnabled.value = false;
  appearanceSyncBusy.value = false;
  appearanceSyncError.value = false;
}
