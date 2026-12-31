import { computed, ref } from "vue";

const LOGO_LOCK_STORAGE_KEY = "openmailx-logo-lock-gesture";
const LOGO_LOCK_ARM_MS = 2000;

export const LOGO_LOCK_SETTING_KEY = "security.logo_lock_gesture";

export const logoLockEnabled = ref(
  localStorage.getItem(LOGO_LOCK_STORAGE_KEY) === "enabled",
);

const logoLockArmed = ref(false);
let disarmTimer: number | undefined;

export const logoLockGestureArmed = computed(() => logoLockArmed.value);

export function clearLogoLockGesture(): void {
  if (disarmTimer !== undefined) {
    window.clearTimeout(disarmTimer);
    disarmTimer = undefined;
  }
  logoLockArmed.value = false;
}

export function setLogoLockEnabled(enabled: boolean): void {
  logoLockEnabled.value = enabled;
  if (enabled) {
    localStorage.setItem(LOGO_LOCK_STORAGE_KEY, "enabled");
  } else {
    localStorage.removeItem(LOGO_LOCK_STORAGE_KEY);
    clearLogoLockGesture();
  }
}

export function logoLockPreferenceFrom(value: string | undefined): boolean | undefined {
  if (value === "enabled") return true;
  if (value === "disabled") return false;
  return undefined;
}

export function advanceLogoLockGesture(): boolean {
  if (logoLockArmed.value) {
    clearLogoLockGesture();
    return true;
  }

  logoLockArmed.value = true;
  disarmTimer = window.setTimeout(clearLogoLockGesture, LOGO_LOCK_ARM_MS);
  return false;
}
