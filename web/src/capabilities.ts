import type { PlatformCapability } from "./types";

export const CAPABILITY_IDS = {
  oauthLoopbackCallback: "oauth.loopback_callback",
  gatewayPasswordChange: "auth.gateway_password_change",
  webPWAInstall: "web.pwa_install",
} as const;

export function capabilityAvailable(
  capabilities: readonly PlatformCapability[] | undefined,
  id: string,
): boolean {
  return capabilities?.some((capability) => capability.id === id && capability.available) ?? false;
}
