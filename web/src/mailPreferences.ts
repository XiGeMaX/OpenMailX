import { shallowRef } from "vue";

export type MailDeleteMode = "ask" | "local" | "server";

const deleteModeStorageKey = "openmailx-mail-delete-mode";

function readDeleteMode(): MailDeleteMode {
  const stored = localStorage.getItem(deleteModeStorageKey);
  return stored === "local" || stored === "server" ? stored : "ask";
}

export const mailDeleteMode = shallowRef<MailDeleteMode>(readDeleteMode());

export function setMailDeleteMode(mode: MailDeleteMode): void {
  mailDeleteMode.value = mode;
  if (mode === "ask") localStorage.removeItem(deleteModeStorageKey);
  else localStorage.setItem(deleteModeStorageKey, mode);
}
