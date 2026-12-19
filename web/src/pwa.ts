import { computed, ref, shallowRef } from "vue";
import { registerSW } from "virtual:pwa-register";
import { fnosGatewayEnabled, isDesktopRuntime } from "./api";
import { translate } from "./i18n";
import { isAppleMobile } from "./platform";
import { addToast } from "./workspace";

interface InstallPromptEvent extends Event {
  readonly platforms: string[];
  readonly userChoice: Promise<{
    outcome: "accepted" | "dismissed";
    platform: string;
  }>;
  prompt(): Promise<void>;
}

const installPrompt = shallowRef<InstallPromptEvent | null>(null);
const installed = ref(displayModeIsStandalone());
let updateServiceWorker: ((reloadPage?: boolean) => Promise<void>) | undefined;
let initialized = false;

function displayModeIsStandalone(): boolean {
  if (typeof window === "undefined") return false;
  const iosStandalone =
    "standalone" in navigator &&
    (navigator as Navigator & { standalone?: boolean }).standalone === true;
  return window.matchMedia("(display-mode: standalone)").matches || iosStandalone;
}

function handleInstallPrompt(event: Event): void {
  event.preventDefault();
  installPrompt.value = event as InstallPromptEvent;
}

function handleInstalled(): void {
  installPrompt.value = null;
  installed.value = true;
}

if (typeof window !== "undefined") {
  window.addEventListener("beforeinstallprompt", handleInstallPrompt);
  window.addEventListener("appinstalled", handleInstalled);
  window.matchMedia("(display-mode: standalone)").addEventListener("change", (event) => {
    installed.value = event.matches;
  });
}

export const pwaCanInstall = computed(() => !installed.value && installPrompt.value !== null);
export const pwaInstalled = computed(() => installed.value);
export const pwaManualInstall = computed(
  () => !installed.value && installPrompt.value === null && isAppleMobile,
);

export async function installPwa(): Promise<boolean> {
  const event = installPrompt.value;
  if (!event) return false;
  installPrompt.value = null;
  try {
    await event.prompt();
    const choice = await event.userChoice;
    if (choice.outcome === "accepted") installed.value = true;
    return choice.outcome === "accepted";
  } catch (error) {
    console.warn("OpenMailX install prompt failed", error);
    return false;
  }
}

async function removeDesktopPwaState(): Promise<void> {
  if ("serviceWorker" in navigator) {
    const registrations = await navigator.serviceWorker.getRegistrations();
    await Promise.all(registrations.map((registration) => registration.unregister()));
  }
  if ("caches" in window) {
    const keys = await caches.keys();
    await Promise.all(keys.map((key) => caches.delete(key)));
  }
}

export function initializePwa(): void {
  if (initialized) return;
  if (fnosGatewayEnabled) {
    initialized = true;
    return;
  }
  if (isDesktopRuntime()) {
    initialized = true;
    void removeDesktopPwaState().catch((error) => {
      console.warn("OpenMailX desktop PWA cleanup failed", error);
    });
    return;
  }
  if (!("serviceWorker" in navigator)) return;
  initialized = true;
  updateServiceWorker = registerSW({
    immediate: true,
    onOfflineReady() {
      addToast(translate("pwa.offlineReady"), "success");
    },
    onNeedRefresh() {
      addToast(
        translate("pwa.updateReady"),
        "neutral",
        translate("pwa.updateAction"),
        async () => updateServiceWorker?.(true),
      );
    },
    onRegisteredSW(_url, registration) {
      if (!registration) return;
      window.setInterval(() => void registration.update(), 60 * 60 * 1000);
    },
    onRegisterError(error) {
      console.warn("OpenMailX service worker registration failed", error);
    },
  });
}
