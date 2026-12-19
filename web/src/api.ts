import type { WorkspaceEvent } from "./types";
import { setApplicationVersion } from "./version";

interface WailsApp {
  Bootstrap(): Promise<{ apiBase?: string; sessionToken?: string; version?: string }>;
  OpenExternalURL?(url: string): Promise<void>;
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
      if (!bootstrapToken) throw new Error("The desktop backend did not return a session.");
      userSessionToken = localStorage.getItem(userSessionStorageKey) ?? "";
      return;
    }
    await loadScript("/session-config.js");
    bootstrapToken = window.__OPENMAILX_CONFIG__ ?? "";
    setApplicationVersion(window.__OPENMAILX_VERSION__);
    if (!bootstrapToken) throw new Error("The local backend is not configured.");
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

function allowsPINGateRequest(path: string): boolean {
  return path.startsWith("/api/v1/auth/") && !path.endsWith("/activity");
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

export async function openExternalURL(rawURL: string): Promise<boolean> {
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
  return Boolean(window.open(parsed.toString(), "_blank", "noopener,noreferrer"));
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
    const blob = await response.blob();
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = filename;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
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
    const bytes = new Uint8Array(await response.arrayBuffer());
    let binary = "";
    for (let offset = 0; offset < bytes.length; offset += 0x8000) {
      binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000));
    }
    return btoa(binary);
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
