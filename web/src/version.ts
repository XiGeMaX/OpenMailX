import { computed, readonly, shallowRef } from "vue";
import packageInfo from "../package.json";

const currentVersion = shallowRef(packageInfo.version);

export const applicationVersion = readonly(currentVersion);

export function isBetaVersion(value?: string): boolean {
  const normalized = value?.trim().replace(/^v(?=\d)/i, "");
  if (!normalized) return false;
  const withoutBuildMetadata = normalized.split("+", 1)[0];
  const dash = withoutBuildMetadata.indexOf("-");
  if (dash < 0) return false;
  return /^beta(?:$|[0-9.-])/.test(withoutBuildMetadata.slice(dash + 1).toLowerCase());
}

export const betaFeaturesEnabled = computed(() => isBetaVersion(currentVersion.value));

export function setApplicationVersion(value?: string): void {
  const normalized = value?.trim().replace(/^v(?=\d)/i, "");
  if (normalized) currentVersion.value = normalized;
}
