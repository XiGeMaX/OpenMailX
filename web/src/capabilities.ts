import type { PlatformCapability } from "./types";

export const CAPABILITY_IDS = {
  oauthLoopbackCallback: "oauth.loopback_callback",
  oauthBrowserLogin: "oauth.browser_login",
  gatewayExplicitLogin: "auth.gateway_explicit_login",
  gatewayPasswordChange: "auth.gateway_password_change",
  gatewayPINReset: "auth.gateway_pin_reset",
  standaloneTCP: "api.standalone_tcp",
  webPWAInstall: "web.pwa_install",
} as const;

export function capabilityAvailable(
  capabilities: readonly PlatformCapability[] | undefined,
  id: string,
): boolean {
  return capabilities?.some((capability) => capability.id === id && capability.available) ?? false;
}

// Missing capabilities come from older backends that predate the contract. In
// that case the operation remains callable and the server stays authoritative.
export function capabilityExplicitlyUnavailable(
  capabilities: readonly PlatformCapability[] | undefined,
  id: string,
): boolean {
  const capability = capabilities?.find((item) => item.id === id);
  return Boolean(capability && !capability.available);
}
