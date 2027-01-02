const BACKUP_KEY_BYTES = 24;

export function generateBackupKey(): string {
  const bytes = new Uint8Array(BACKUP_KEY_BYTES);
  globalThis.crypto.getRandomValues(bytes);
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

export function formatBackupKeyRecord(input: {
  contentLabel: string;
  content: string;
  urlLabel: string;
  url: string;
  keyLabel: string;
  key: string;
}): string {
  return (
    [
      `${input.contentLabel}: ${input.content}`,
      `${input.urlLabel}: ${input.url}`,
      `${input.keyLabel}: ${input.key}`,
    ].join("\n") + "\n"
  );
}
