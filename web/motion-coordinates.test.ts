import assert from "node:assert/strict";
import test from "node:test";
import { normalizeMotionPoint } from "./src/motionCoordinates.ts";

test("normalizes Motion coordinates inside a zoomed WebKit root", () => {
  const normalized = normalizeMotionPoint({ x: 115, y: 230 }, 1.15);
  assert.ok(Math.abs(normalized.x - 100) < 1e-10);
  assert.ok(Math.abs(normalized.y - 200) < 1e-10);
});
