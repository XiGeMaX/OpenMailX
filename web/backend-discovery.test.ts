import assert from "node:assert/strict";
import { createServer } from "node:http";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import {
  discoverBackendURL,
  parseBackendURL,
  parseRuntimeDiscovery,
  RUNTIME_DISCOVERY_FILENAME,
  runtimeDiscoveryPath,
} from "./backend-discovery.ts";

async function startHealthyBackend(instanceId: string): Promise<{
  address: string;
  url: string;
  close: () => Promise<void>;
}> {
  const server = createServer((request, response) => {
    if (request.url === "/healthz") {
      response.writeHead(200, { "Content-Type": "application/json" });
      response.end(
        JSON.stringify({
          service: "openmailx",
          status: "ok",
          version: "test",
          instanceId,
        }),
      );
      return;
    }
    response.writeHead(404).end();
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  assert.ok(address && typeof address === "object");
  return {
    address: `127.0.0.1:${address.port}`,
    url: `http://127.0.0.1:${address.port}`,
    close: () =>
      new Promise<void>((resolve, reject) =>
        server.close((error) => (error ? reject(error) : resolve())),
      ),
  };
}

test("parseBackendURL accepts origins and rejects paths or credentials", () => {
  assert.equal(
    parseBackendURL("http://127.0.0.1:8899/"),
    "http://127.0.0.1:8899",
  );
  assert.equal(
    parseBackendURL("https://mail.example.test"),
    "https://mail.example.test",
  );
  for (const value of [
    "ftp://127.0.0.1:8899",
    "http://user:pass@127.0.0.1:8899",
    "http://127.0.0.1:8899/api",
    "http://127.0.0.1:8899?x=1",
    "not a url",
  ]) {
    assert.throws(() => parseBackendURL(value));
  }
});

test("runtimeDiscoveryPath follows the same platform data directories", () => {
  assert.equal(
    runtimeDiscoveryPath({ OPENMAILX_DATA_DIR: "/tmp/openmailx-test" }, "linux"),
    join("/tmp/openmailx-test", RUNTIME_DISCOVERY_FILENAME),
  );
  assert.equal(
    runtimeDiscoveryPath({ HOME: "/Users/test" }, "darwin"),
    join(
      "/Users/test",
      "Library",
      "Application Support",
      "openmailx",
      RUNTIME_DISCOVERY_FILENAME,
    ),
  );
  assert.equal(
    runtimeDiscoveryPath(
      { HOME: "/home/test", XDG_CONFIG_HOME: "/config" },
      "linux",
    ),
    join("/config", "openmailx", RUNTIME_DISCOVERY_FILENAME),
  );
  assert.equal(
    runtimeDiscoveryPath(
      { USERPROFILE: "C:\\Users\\test", APPDATA: "C:\\Users\\test\\AppData" },
      "win32",
    ),
    join(
      "C:\\Users\\test\\AppData",
      "openmailx",
      RUNTIME_DISCOVERY_FILENAME,
    ),
  );
});

test("parseRuntimeDiscovery only accepts loopback runtime records", () => {
  const valid = parseRuntimeDiscovery(
    JSON.stringify({
      schema: 1,
      instanceId: "runtime_test",
      address: "127.0.0.1:49231",
      pid: 42,
      version: "0.5.2",
    }),
  );
  assert.equal(valid?.url, "http://127.0.0.1:49231");
  assert.equal(valid?.instanceId, "runtime_test");
  for (const value of [
    "not json",
    JSON.stringify({
      schema: 1,
      instanceId: "runtime_test",
      address: "example.com:49231",
      pid: 42,
    }),
    JSON.stringify({
      schema: 2,
      instanceId: "runtime_test",
      address: "127.0.0.1:49231",
      pid: 42,
    }),
    JSON.stringify({
      schema: 1,
      instanceId: "runtime_test",
      address: "127.0.0.1:99999",
      pid: 42,
    }),
  ]) {
    assert.equal(parseRuntimeDiscovery(value), null);
  }
});

test("discovery follows the validated instance written by the backend", async () => {
  const dataDirectory = await mkdtemp(join(tmpdir(), "openmailx-discovery-"));
  const backend = await startHealthyBackend("runtime_current");
  try {
    await writeFile(
      join(dataDirectory, RUNTIME_DISCOVERY_FILENAME),
      JSON.stringify({
        schema: 1,
        instanceId: "runtime_current",
        address: backend.address,
        pid: process.pid,
      }),
    );
    assert.equal(
      await discoverBackendURL({ OPENMAILX_DATA_DIR: dataDirectory }),
      backend.url,
    );
    assert.equal(
      await discoverBackendURL({
        OPENMAILX_DATA_DIR: dataDirectory,
        OPENMAILX_BACKEND_URL: "http://127.0.0.1:65534",
      }),
      "http://127.0.0.1:65534",
    );
    await writeFile(
      join(dataDirectory, RUNTIME_DISCOVERY_FILENAME),
      JSON.stringify({
        schema: 1,
        instanceId: "runtime_other",
        address: backend.address,
        pid: process.pid,
      }),
    );
    await assert.rejects(
      discoverBackendURL({ OPENMAILX_DATA_DIR: dataDirectory }),
      /not responding/,
    );
  } finally {
    await backend.close();
    await rm(dataDirectory, { recursive: true, force: true });
  }
});

test("an explicit data directory never probes the legacy default backend", async () => {
  const dataDirectory = await mkdtemp(join(tmpdir(), "openmailx-discovery-"));
  const originalFetch = globalThis.fetch;
  let requests = 0;
  globalThis.fetch = async () => {
    requests += 1;
    throw new Error("unexpected fallback request");
  };
  try {
    await assert.rejects(
      discoverBackendURL({ OPENMAILX_DATA_DIR: dataDirectory }),
      /No OpenMailX runtime discovery was found/,
    );
    assert.equal(requests, 0);
  } finally {
    globalThis.fetch = originalFetch;
    await rm(dataDirectory, { recursive: true, force: true });
  }
});
