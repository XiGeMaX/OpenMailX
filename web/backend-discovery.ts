import { readFile } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";

export const DEFAULT_BACKEND_URL = "http://127.0.0.1:8787";
export const RUNTIME_DISCOVERY_FILENAME = "runtime.json";

type Environment = Record<string, string | undefined>;

export interface RuntimeDiscoveryRecord {
  schema: 1;
  instanceId: string;
  address: string;
  url: string;
  pid: number;
  version?: string;
  startedAt?: string;
}

export function parseBackendURL(raw: string): string {
  const value = raw.trim();
  let parsed: URL;
  try {
    parsed = new URL(value);
  } catch {
    throw new Error("OPENMAILX_BACKEND_URL must be a valid HTTP or HTTPS URL.");
  }
  if (
    (parsed.protocol !== "http:" && parsed.protocol !== "https:") ||
    parsed.username ||
    parsed.password ||
    parsed.search ||
    parsed.hash ||
    (parsed.pathname !== "/" && parsed.pathname !== "")
  ) {
    throw new Error(
      "OPENMAILX_BACKEND_URL must be an origin such as http://127.0.0.1:8899.",
    );
  }
  return parsed.origin;
}

export function runtimeDiscoveryPath(
  env: Environment = process.env,
  platform: string = process.platform,
): string {
  const dataDirectory = env.OPENMAILX_DATA_DIR?.trim();
  if (dataDirectory) {
    return join(dataDirectory, RUNTIME_DISCOVERY_FILENAME);
  }
  if (platform === "win32") {
    const home = env.USERPROFILE?.trim() || homedir();
    const appData = env.APPDATA?.trim() || join(home, "AppData", "Roaming");
    return join(appData, "openmailx", RUNTIME_DISCOVERY_FILENAME);
  }
  const home = env.HOME?.trim() || homedir();
  if (platform === "darwin") {
    return join(
      home,
      "Library",
      "Application Support",
      "openmailx",
      RUNTIME_DISCOVERY_FILENAME,
    );
  }
  const configHome = env.XDG_CONFIG_HOME?.trim() || join(home, ".config");
  return join(configHome, "openmailx", RUNTIME_DISCOVERY_FILENAME);
}

function loopbackURLFromAddress(raw: unknown): string | null {
  if (typeof raw !== "string") return null;
  const address = raw.trim();
  const match = /^(127\.0\.0\.1|localhost|\[::1\]):(\d{1,5})$/.exec(address);
  if (!match) return null;
  const port = Number(match[2]);
  if (!Number.isInteger(port) || port < 1 || port > 65535) return null;
  return `http://${address}`;
}

export function parseRuntimeDiscovery(
  raw: string,
): RuntimeDiscoveryRecord | null {
  let value: unknown;
  try {
    value = JSON.parse(raw);
  } catch {
    return null;
  }
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const record = value as Record<string, unknown>;
  if (record.schema !== 1) return null;
  if (typeof record.instanceId !== "string" || !record.instanceId.trim()) {
    return null;
  }
  const url = loopbackURLFromAddress(record.address);
  if (!url) return null;
  if (
    typeof record.pid !== "number" ||
    !Number.isInteger(record.pid) ||
    record.pid <= 0
  ) {
    return null;
  }
  return {
    schema: 1,
    instanceId: record.instanceId.trim(),
    address: String(record.address).trim(),
    url,
    pid: record.pid,
    version: typeof record.version === "string" ? record.version : undefined,
    startedAt:
      typeof record.startedAt === "string" ? record.startedAt : undefined,
  };
}

async function readRuntimeDiscovery(path: string): Promise<{
  present: boolean;
  record: RuntimeDiscoveryRecord | null;
}> {
  try {
    const raw = await readFile(path, "utf8");
    return { present: true, record: parseRuntimeDiscovery(raw) };
  } catch (error) {
    if ((error as { code?: string }).code === "ENOENT") {
      return { present: false, record: null };
    }
    throw new Error(`Unable to read OpenMailX runtime discovery at ${path}.`);
  }
}

async function backendIsHealthy(
  url: string,
  expectedInstanceId?: string,
): Promise<boolean> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 800);
  try {
    const response = await fetch(`${url}/healthz`, {
      headers: { Accept: "application/json" },
      redirect: "error",
      signal: controller.signal,
    });
    if (!response.ok) return false;
    const payload = (await response.json()) as {
      service?: unknown;
      status?: unknown;
      instanceId?: unknown;
    };
    if (payload.service !== "openmailx" || payload.status !== "ok") {
      return false;
    }
    return (
      expectedInstanceId === undefined ||
      payload.instanceId === expectedInstanceId
    );
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}

export async function discoverBackendURL(
  env: Environment = process.env,
): Promise<string> {
  const explicit = String(env.OPENMAILX_BACKEND_URL ?? "").trim();
  if (explicit) return parseBackendURL(explicit);

  const configuredDataDirectory = env.OPENMAILX_DATA_DIR?.trim();
  const path = runtimeDiscoveryPath(env);
  const discovery = await readRuntimeDiscovery(path);
  if (discovery.present) {
    if (!discovery.record) {
      throw new Error(
        `OpenMailX runtime discovery at ${path} is invalid. Start OpenMailX again to refresh it.`,
      );
    }
    if (
      await backendIsHealthy(
        discovery.record.url,
        discovery.record.instanceId,
      )
    ) {
      return discovery.record.url;
    }
    throw new Error(
      `OpenMailX is not responding at ${discovery.record.url}. Start the backend again; Vite will reconnect automatically.`,
    );
  }

  // An explicit data directory identifies one profile. Do not fall through to
  // the legacy default port, which may belong to a different OpenMailX session.
  if (configuredDataDirectory) {
    throw new Error(
      `No OpenMailX runtime discovery was found at ${path}. Start OpenMailX for this data directory, or set OPENMAILX_BACKEND_URL.`,
    );
  }

  if (await backendIsHealthy(DEFAULT_BACKEND_URL)) {
    return DEFAULT_BACKEND_URL;
  }
  throw new Error(
    `No OpenMailX backend was found at ${DEFAULT_BACKEND_URL}. Start OpenMailX, or set OPENMAILX_BACKEND_URL.`,
  );
}
