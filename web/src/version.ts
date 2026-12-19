import { readonly, shallowRef } from "vue";
import packageInfo from "../package.json";

const currentVersion = shallowRef(packageInfo.version);

export const applicationVersion = readonly(currentVersion);

export function setApplicationVersion(value?: string): void {
  const normalized = value?.trim().replace(/^v(?=\d)/i, "");
  if (normalized) currentVersion.value = normalized;
}
