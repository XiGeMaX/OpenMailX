import assert from "node:assert/strict";
import test from "node:test";
import { allowsPINGateRequest } from "./src/pinGate.ts";

test("PIN gate allows authentication recovery and fnOS PIN reset", () => {
  for (const path of [
    "/api/v1/auth/status",
    "/api/v1/auth/password/reset",
    "/api/v1/auth/recovery-code",
    "/api/v1/auth/pin/unlock",
    "/fnos/pin/reset",
    "/fnos/pin/unlock",
  ]) {
    assert.equal(allowsPINGateRequest(path), true, path);
  }
});

test("PIN gate keeps workspace and similarly named paths locked", () => {
  for (const path of [
    "/api/v1/accounts",
    "/api/v1/auth/pin/activity",
    "/fnos/pin/reset-other",
    "/fnos/pin/unlock-other",
    "/fnos/password",
  ]) {
    assert.equal(allowsPINGateRequest(path), false, path);
  }
});
