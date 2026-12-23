import type {
  AttachmentCollectionFilter,
  AuthSession,
  GatewayLoginEntry,
  PINStatus,
  StandaloneTCPConfig,
  WorkspaceEvent,
} from "./types";
import { allowsPINGateRequest } from "./pinGate";
import { setApplicationVersion } from "./version";

interface WailsApp {
  Bootstrap(): Promise<{
    apiBase?: string;
    sessionToken?: string;
    version?: string;
    errorCode?: string;
  }>;
  OpenExternalURL?(url: string): Promise<void>;
  OpenMailOAuthWindow?(flowID: string, url: string): Promise<string>;
  CloseMailOAuthWindow?(flowID: string): Promise<void>;
  CopyText?(text: string): Promise<void>;
  SaveAttachment?(userSessionToken: string, attachmentID: string): Promise<boolean>;
  SaveAttachmentCollection?(userSessionToken: string, filterJSON: string): Promise<boolean>;
  SaveBackup?(userSessionToken: string, filename: string): Promise<boolean>;
  SaveBytes?(filename: string, data: string): Promise<boolean>;
}

declare global {
  interface Window {
    go?: { main?: { App?: WailsApp } };
    __OPENMAILX_CONFIG__?: string;
    __OPENMAILX_VERSION__?: string;
  }
}

export class ApiError extends Error {
  status: number;
  code: string;
  details?: unknown;
  requestId?: string;

  constructor(status: number, code: string, message: string, details?: unknown, requestId?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.details = details;
    this.requestId = requestId;
  }
}

let apiBase = "";
let bootstrapToken = "";
let userSessionToken = "";
let bootstrapPromise: Promise<void> | null = null;
let pinLocked = false;
const userSessionStorageKey = "openmailx-user-session";
const gatewayPrefix = String(import.meta.env.VITE_OPENMAILX_GATEWAY_PREFIX ?? "")
  .trim()
  .replace(/\/+$/, "");

export const fnosGatewayEnabled = gatewayPrefix !== "";

export function isDesktopRuntime(): boolean {
  if (typeof window === "undefined") return false;
  const candidate = window as Window & { wails?: unknown };
  return Boolean(window.go?.main?.App?.Bootstrap) || typeof candidate.wails === "object";
}

export function isStandaloneWebApp(): boolean {
  if (typeof window === "undefined") return false;
  const iosStandalone =
    "standalone" in navigator &&
    (navigator as Navigator & { standalone?: boolean }).standalone === true;
  return window.matchMedia?.("(display-mode: standalone)").matches || iosStandalone;
}

function loadScript(src: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const script = document.createElement("script");
    script.src = src;
    script.async = true;
    script.onload = () => resolve();
    script.onerror = () => reject(new Error("Unable to load local session configuration."));
    document.head.appendChild(script);
  });
}

export function ensureConnection(): Promise<void> {
  if (bootstrapPromise) return bootstrapPromise;
  bootstrapPromise = (async () => {
    const wails = window.go?.main?.App;
    if (wails?.Bootstrap) {
      const config = await wails.Bootstrap();
      apiBase = (config.apiBase ?? "").replace(/\/$/, "");
      bootstrapToken = config.sessionToken ?? "";
      setApplicationVersion(config.version);
      if (config.errorCode) {
        throw new ApiError(0, config.errorCode, "The desktop service could not start.");
      }
      if (!bootstrapToken) throw new Error("The desktop backend did not return a session.");
      userSessionToken = localStorage.getItem(userSessionStorageKey) ?? "";
      return;
    }
    await loadScript(
      fnosGatewayEnabled ? `${gatewayPrefix}/session-config.js` : "/session-config.js",
    );
    bootstrapToken = window.__OPENMAILX_CONFIG__ ?? "";
    setApplicationVersion(window.__OPENMAILX_VERSION__);
    if (!bootstrapToken) throw new Error("The local backend is not configured.");
    if (fnosGatewayEnabled) apiBase = `${gatewayPrefix}/ui-api`;
    userSessionToken = localStorage.getItem(userSessionStorageKey) ?? "";
  })();
  bootstrapPromise.catch(() => {
    bootstrapPromise = null;
  });
  return bootstrapPromise;
}

function headers(extra?: HeadersInit): Headers {
  const result = new Headers(extra);
  result.set("X-OpenMailX-Session", bootstrapToken);
  if (userSessionToken) result.set("X-OpenMailX-User-Session", userSessionToken);
  if (!result.has("Content-Type")) result.set("Content-Type", "application/json");
  return result;
}

function reportPINResponse(response: Response): void {
  const unlockedUntil = response.headers.get("X-OpenMailX-Pin-Unlocked-Until");
  if (!unlockedUntil) return;
  window.dispatchEvent(
    new CustomEvent("openmailx-pin-activity", {
      detail: { unlockedUntil },
    }),
  );
}

function reportPINLocked(): void {
  pinLocked = true;
  window.dispatchEvent(new CustomEvent("openmailx-pin-locked"));
}

export function setPINLockGate(locked: boolean): void {
  pinLocked = locked;
}

export function setUserSession(token: string): void {
  userSessionToken = token;
  localStorage.setItem(userSessionStorageKey, token);
}

export function clearUserSession(): void {
  userSessionToken = "";
  localStorage.removeItem(userSessionStorageKey);
}

export function hasUserSession(): boolean {
  return Boolean(userSessionToken);
}

export async function copyText(text: string): Promise<void> {
  const wails = window.go?.main?.App;
  if (wails?.CopyText) {
    await wails.CopyText(text);
    return;
  }
  if (!navigator.clipboard?.writeText) {
    throw new Error("Clipboard access is unavailable.");
  }
  await navigator.clipboard.writeText(text);
}

export function reserveExternalURLWindow(): Window | null {
  const wails = window.go?.main?.App;
  if (wails?.OpenExternalURL || isStandaloneWebApp()) return null;
  const reserved = window.open("about:blank", "_blank");
  if (!reserved) return null;
  reserved.opener = null;
  return reserved;
}

export function releaseExternalURLWindow(reserved: Window | null): void {
  if (reserved && !reserved.closed) reserved.close();
}

export async function openExternalURL(
  rawURL: string,
  reservedWindow: Window | null = null,
): Promise<boolean> {
  const parsed = new URL(rawURL);
  if (parsed.protocol !== "https:") return false;
  const wails = window.go?.main?.App;
  if (wails?.OpenExternalURL) {
    try {
      await wails.OpenExternalURL(parsed.toString());
      return true;
    } catch {
      return false;
    }
  }
  if (reservedWindow && !reservedWindow.closed) {
    try {
      reservedWindow.location.replace(parsed.toString());
      return true;
    } catch {
      releaseExternalURLWindow(reservedWindow);
    }
  }
  return Boolean(window.open(parsed.toString(), "_blank", "noopener,noreferrer"));
}

export async function openMailOAuthWindow(
  flowID: string,
  rawURL: string,
  reservedWindow: Window | null = null,
): Promise<MailOAuthLaunchMode> {
  const parsed = new URL(rawURL);
  if (parsed.protocol !== "https:") {
    throw new Error("The mailbox authorization URL is invalid.");
  }
  const wails = window.go?.main?.App;
  if (wails?.OpenMailOAuthWindow) {
    const mode = await wails.OpenMailOAuthWindow(flowID, parsed.toString());
    if (mode === "system-browser" || mode === "dedicated-window") return mode;
    throw new Error("The desktop browser bridge returned an unknown launch mode.");
  }
  if (wails?.OpenExternalURL) {
    // Compatibility path for desktop builds that predate the OAuth window API.
    await wails.OpenExternalURL(parsed.toString());
    return "system-browser";
  }

  const authorizationURL = parsed.toString();
  if (isStandaloneWebApp()) {
    return continueInCurrentTab(flowID, authorizationURL);
  }
  if (reservedWindow && !reservedWindow.closed) {
    try {
      reservedWindow.location.replace(authorizationURL);
      return "current-browser";
    } catch {
      releaseExternalURLWindow(reservedWindow);
    }
  }

  // Open in the user's current browser, never by handing the URL to the
  // operating system's default browser. Do not use the noopener window feature
  // here: browsers return null for that feature even when a tab opened, which
  // would make a successful launch look like a popup block.
  const openedWindow = window.open(authorizationURL, "_blank");
  if (openedWindow) {
    openedWindow.opener = null;
    return "current-browser";
  }

  return continueInCurrentTab(flowID, authorizationURL);
}

// Plan B for popup blockers and installed web apps: continue in this tab.
// Mark the flow first so the callback can return to the exact app origin.
async function continueInCurrentTab(
  flowID: string,
  authorizationURL: string,
): Promise<MailOAuthLaunchMode> {
  await request<void>(
    `/api/v1/accounts/oauth/flows/${encodeURIComponent(flowID)}/current-tab`,
    { method: "POST" },
  ).catch(() => undefined);
  window.location.assign(authorizationURL);
  return "current-tab";
}

export type MailOAuthLaunchMode =
  | "system-browser"
  | "dedicated-window"
  | "current-browser"
  | "current-tab";

export async function closeMailOAuthWindow(flowID: string): Promise<void> {
  const closeWindow = window.go?.main?.App?.CloseMailOAuthWindow;
  if (!closeWindow) return;
  try {
    await closeWindow(flowID);
  } catch {
    // Expired and cancelled flows can already have released their window.
  }
}

export async function openOpenAPIReference(): Promise<boolean> {
  await ensureConnection();
  const target = fnosGatewayEnabled
    ? new URL("openapi.yaml", `${apiBase}/`).toString()
    : new URL("/openapi.yaml", apiBase || window.location.origin).toString();
  const wails = window.go?.main?.App;
  if (wails?.OpenExternalURL) {
    try {
      await wails.OpenExternalURL(target);
      return true;
    } catch {
      return false;
    }
  }
  return Boolean(window.open(target, "_blank", "noopener,noreferrer"));
}

export async function changeGatewayPassword(input: {
  password: string;
  confirmPassword: string;
}): Promise<void> {
  if (!fnosGatewayEnabled) {
    throw new ApiError(404, "NOT_AVAILABLE", "Gateway password change is unavailable.");
  }
  await request<{ changed: boolean }>("/fnos/password", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export async function getGatewayLoginEntry(): Promise<GatewayLoginEntry | null> {
  if (!fnosGatewayEnabled) return null;
  return request<GatewayLoginEntry>("/fnos/entry");
}

export function loginWithGatewayIdentity(): Promise<AuthSession> {
  return request<AuthSession>("/fnos/login", { method: "POST" });
}

export function resetPINWithGatewayIdentity(pin: string): Promise<PINStatus> {
  return request<PINStatus>("/fnos/pin/reset", {
    method: "POST",
    body: JSON.stringify({ pin }),
  });
}

export function getStandaloneTCPConfig(): Promise<StandaloneTCPConfig> {
  return request<StandaloneTCPConfig>("/fnos/standalone-tcp");
}

export function updateStandaloneTCPConfig(input: {
  bindAddress: string;
  servicePort: number;
}): Promise<StandaloneTCPConfig> {
  return request<StandaloneTCPConfig>("/fnos/standalone-tcp", {
    method: "PUT",
    body: JSON.stringify(input),
  });
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  await ensureConnection();
  const response = await fetch(apiBase + path, {
    ...init,
    headers: headers(init.headers),
    cache: "no-store",
  });
  if (pinLocked && !allowsPINGateRequest(path)) {
    throw new ApiError(423, "PIN_LOCKED", "Enter your PIN to access this workspace.");
  }
  if (!response.ok) {
    let payload: {
      error?: { code?: string; message?: string; details?: unknown; requestId?: string };
    } = {};
    try {
      payload = await response.json();
    } catch {
      // The status code is still useful when a proxy returns a non-JSON failure.
    }
    if (
      response.status === 401 &&
      userSessionToken &&
      !path.startsWith("/api/v1/auth/")
    ) {
      clearUserSession();
      window.dispatchEvent(new CustomEvent("openmailx-session-expired"));
    }
    if (response.status === 423 && payload.error?.code === "PIN_LOCKED") {
      reportPINLocked();
    }
    throw new ApiError(
      response.status,
      payload.error?.code ?? "REQUEST_FAILED",
      payload.error?.message ?? `The request failed (${response.status}).`,
      payload.error?.details,
      payload.error?.requestId ?? response.headers.get("X-Request-ID") ?? undefined,
    );
  }
  reportPINResponse(response);
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

function arrayBufferToBase64(buffer: ArrayBuffer): string {
  const bytes = new Uint8Array(buffer);
  const binary: string[] = [];
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary.push(String.fromCharCode(...bytes.subarray(offset, offset + 0x8000)));
  }
  return btoa(binary.join(""));
}

function triggerBrowserDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  link.style.display = "none";
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function downloadInBrowser(path: string, filename: string): Promise<void> {
  await ensureConnection();
  const response = await fetch(apiBase + path, { headers: headers() });
  if (pinLocked && !allowsPINGateRequest(path)) {
    throw new ApiError(423, "PIN_LOCKED", "Enter your PIN to access this workspace.");
  }
  if (!response.ok) {
    if (response.status === 423) reportPINLocked();
    throw new ApiError(response.status, "DOWNLOAD_FAILED", "The file could not be downloaded.");
  }
  reportPINResponse(response);
  triggerBrowserDownload(await response.blob(), filename);
}

async function downloadPostInBrowser(path: string, body: unknown, filename: string): Promise<void> {
  await ensureConnection();
  const response = await fetch(apiBase + path, {
    method: "POST",
    headers: headers({ "Content-Type": "application/json" }),
    body: JSON.stringify(body),
  });
  if (pinLocked && !allowsPINGateRequest(path)) {
    throw new ApiError(423, "PIN_LOCKED", "Enter your PIN to access this workspace.");
  }
  if (!response.ok) {
    if (response.status === 423) reportPINLocked();
    const payload = await response.json().catch(() => null);
    throw new ApiError(
      response.status,
      payload?.error?.code ?? "DOWNLOAD_FAILED",
      payload?.error?.message ?? "The file could not be downloaded.",
      payload?.error?.details,
      payload?.error?.requestId,
    );
  }
  reportPINResponse(response);
  triggerBrowserDownload(await response.blob(), filename);
}

async function invokeDesktopSave(call: () => Promise<boolean>): Promise<boolean> {
  try {
    return await call();
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    const code = /^([A-Z][A-Z0-9_]+):/.exec(message)?.[1];
    if (!code) throw error;
    if (code === "PIN_LOCKED") reportPINLocked();
    if (code === "UNAUTHORIZED" && userSessionToken) {
      clearUserSession();
      window.dispatchEvent(new CustomEvent("openmailx-session-expired"));
    }
    throw new ApiError(0, code, message);
  }
}

export const api = {
  baseUrl: () => apiBase || window.location.origin,
  get<T>(path: string): Promise<T> {
    return request<T>(path);
  },
  post<T>(path: string, body?: unknown, extraHeaders?: HeadersInit): Promise<T> {
    return request<T>(path, {
      method: "POST",
      body: body === undefined ? undefined : JSON.stringify(body),
      headers: extraHeaders,
    });
  },
  patch<T>(path: string, body: unknown): Promise<T> {
    return request<T>(path, { method: "PATCH", body: JSON.stringify(body) });
  },
  put<T>(path: string, body: unknown): Promise<T> {
    return request<T>(path, { method: "PUT", body: JSON.stringify(body) });
  },
  delete<T = void>(path: string): Promise<T> {
    return request<T>(path, { method: "DELETE" });
  },
  async download(path: string, filename: string): Promise<void> {
    await downloadInBrowser(path, filename);
  },
  async saveAttachment(attachmentID: string, filename: string): Promise<boolean> {
    const wails = window.go?.main?.App;
    if (wails?.SaveAttachment) {
      return invokeDesktopSave(() => wails.SaveAttachment!(userSessionToken, attachmentID));
    }
    await downloadInBrowser(
      `/api/v1/attachments/${encodeURIComponent(attachmentID)}/download`,
      filename,
    );
    return true;
  },
  async saveBackup(filename: string): Promise<boolean> {
    const wails = window.go?.main?.App;
    if (wails?.SaveBackup) {
      return invokeDesktopSave(() => wails.SaveBackup!(userSessionToken, filename));
    }
    await downloadInBrowser(`/api/v1/backups/${encodeURIComponent(filename)}/download`, filename);
    return true;
  },
  async saveAttachmentCollection(filter: AttachmentCollectionFilter): Promise<boolean> {
    const wails = window.go?.main?.App;
    if (wails?.SaveAttachmentCollection) {
      return invokeDesktopSave(() =>
        wails.SaveAttachmentCollection!(userSessionToken, JSON.stringify(filter)),
      );
    }
    await downloadPostInBrowser(
      "/api/v1/attachments/collection/archive",
      filter,
      "openmailx-attachments.zip",
    );
    return true;
  },
  async saveBlob(filename: string, blob: Blob): Promise<boolean> {
    const wails = window.go?.main?.App;
    if (wails?.SaveBytes) {
      return wails.SaveBytes(filename, arrayBufferToBase64(await blob.arrayBuffer()));
    }
    triggerBrowserDownload(blob, filename);
    return true;
  },
  async base64(path: string): Promise<string> {
    await ensureConnection();
    const response = await fetch(apiBase + path, { headers: headers() });
    if (pinLocked && !allowsPINGateRequest(path)) {
      throw new ApiError(423, "PIN_LOCKED", "Enter your PIN to access this workspace.");
    }
    if (!response.ok) {
      if (response.status === 423) reportPINLocked();
      throw new ApiError(response.status, "DOWNLOAD_FAILED", "The file could not be downloaded.");
    }
    reportPINResponse(response);
    return arrayBufferToBase64(await response.arrayBuffer());
  },
};

export async function subscribeEvents(
  signal: AbortSignal,
  onEvent: (event: WorkspaceEvent) => void,
  onDisconnect: () => void,
): Promise<void> {
  await ensureConnection();
  if (pinLocked) return;
  try {
    const response = await fetch(apiBase + "/api/v1/events/stream", {
      headers: headers({ Accept: "text/event-stream", "Content-Type": "" }),
      signal,
      cache: "no-store",
    });
    if (!response.ok || !response.body) {
      if (response.status === 423) reportPINLocked();
      throw new Error("Event stream unavailable.");
    }
    reportPINResponse(response);
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, "\n");
      let boundary = buffer.indexOf("\n\n");
      while (boundary >= 0) {
        const block = buffer.slice(0, boundary);
        buffer = buffer.slice(boundary + 2);
        boundary = buffer.indexOf("\n\n");
        if (!block || block.startsWith(":")) continue;
        const dataLine = block.split("\n").find((line) => line.startsWith("data:"));
        if (!dataLine) continue;
        try {
          const data = JSON.parse(dataLine.slice(5).trim()) as unknown;
          onEvent({
            id: Number(block.split("\n").find((line) => line.startsWith("id:"))?.slice(3).trim() ?? 0),
            type: block.split("\n").find((line) => line.startsWith("event:"))?.slice(6).trim() ?? "message",
            data,
            createdAt: new Date().toISOString(),
          });
        } catch {
          // Ignore malformed frames; the next valid event will still be delivered.
        }
      }
    }
  } catch (error) {
    if (!(error instanceof DOMException && error.name === "AbortError")) onDisconnect();
  }
}
