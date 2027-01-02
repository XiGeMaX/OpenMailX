const allowedMailProtocols = new Set(["http:", "https:", "mailto:", "tel:"]);
const controlCharacterPattern = /[\u0000-\u001f\u007f]/;
const maximumExternalURLLength = 8192;

export function parseMailExternalURL(rawURL: string): URL | null {
  if (
    rawURL.length === 0 ||
    rawURL.length > maximumExternalURLLength ||
    controlCharacterPattern.test(rawURL)
  ) {
    return null;
  }
  let parsed: URL;
  try {
    parsed = new URL(rawURL);
  } catch {
    return null;
  }
  if (!allowedMailProtocols.has(parsed.protocol)) return null;
  if (parsed.protocol === "http:" || parsed.protocol === "https:") {
    if (!parsed.hostname || parsed.username || parsed.password) return null;
  } else if (parsed.host || !parsed.pathname.replace(/^\/+/, "")) {
    return null;
  }
  return parsed;
}
