import type { WorkspaceEvent } from "./types";

interface WailsApp {
  Bootstrap(): Promise<{ apiBase?: string; sessionToken?: string; version?: string }>;
}

declare global {
  interface Window {
    go?: { main?: { App?: WailsApp } };
    __OPENMAILX_CONFIG__?: string;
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
let sessionToken = "";
let bootstrapPromise: Promise<void> | null = null;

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
      sessionToken = config.sessionToken ?? "";
      if (!sessionToken) throw new Error("The desktop backend did not return a session.");
      return;
    }
    await loadScript("/session-config.js");
    sessionToken = window.__OPENMAILX_CONFIG__ ?? "";
    if (!sessionToken) throw new Error("The local backend is not configured.");
  })();
  bootstrapPromise.catch(() => {
    bootstrapPromise = null;
  });
  return bootstrapPromise;
}

function headers(extra?: HeadersInit): Headers {
  const result = new Headers(extra);
  result.set("X-OpenMailX-Session", sessionToken);
  if (!result.has("Content-Type")) result.set("Content-Type", "application/json");
  return result;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  await ensureConnection();
  const response = await fetch(apiBase + path, {
    ...init,
    headers: headers(init.headers),
    cache: "no-store",
  });
  if (!response.ok) {
    let payload: {
      error?: { code?: string; message?: string; details?: unknown; requestId?: string };
    } = {};
    try {
      payload = await response.json();
    } catch {
      // The status code is still useful when a proxy returns a non-JSON failure.
    }
    throw new ApiError(
      response.status,
      payload.error?.code ?? "REQUEST_FAILED",
      payload.error?.message ?? `The request failed (${response.status}).`,
      payload.error?.details,
      payload.error?.requestId ?? response.headers.get("X-Request-ID") ?? undefined,
    );
  }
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
  delete<T = void>(path: string): Promise<T> {
    return request<T>(path, { method: "DELETE" });
  },
  async download(path: string, filename: string): Promise<void> {
    await ensureConnection();
    const response = await fetch(apiBase + path, { headers: headers() });
    if (!response.ok) throw new ApiError(response.status, "DOWNLOAD_FAILED", "The file could not be downloaded.");
    const blob = await response.blob();
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = filename;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  },
};

export async function subscribeEvents(
  signal: AbortSignal,
  onEvent: (event: WorkspaceEvent) => void,
  onDisconnect: () => void,
): Promise<void> {
  await ensureConnection();
  try {
    const response = await fetch(apiBase + "/api/v1/events/stream", {
      headers: headers({ Accept: "text/event-stream", "Content-Type": "" }),
      signal,
      cache: "no-store",
    });
    if (!response.ok || !response.body) throw new Error("Event stream unavailable.");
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
