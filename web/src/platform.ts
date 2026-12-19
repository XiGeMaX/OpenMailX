interface NavigatorWithPlatformData extends Navigator {
  userAgentData?: {
    platform?: string;
  };
}

function browserPlatform(): string {
  if (typeof navigator === "undefined") return "";
  const platformData = navigator as NavigatorWithPlatformData;
  return platformData.userAgentData?.platform || navigator.platform || navigator.userAgent;
}

export const usesAppleShortcuts = /mac|iphone|ipad|ipod/i.test(browserPlatform());
export const isAppleMobile =
  typeof navigator !== "undefined" &&
  (/iphone|ipad|ipod/i.test(navigator.userAgent) ||
    (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1));

export function shortcutLabel(key: string): string {
  return `${usesAppleShortcuts ? "⌘" : "Ctrl"} ${key}`;
}
