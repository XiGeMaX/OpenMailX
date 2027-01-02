import assert from "node:assert/strict";
import test from "node:test";
import { parseMailExternalURL } from "./src/externalLinks.ts";

test("邮件外链只接受安全的网页、邮件和电话协议", () => {
  for (const raw of [
    "https://example.test/path?source=mail",
    "http://example.test/",
    "mailto:person@example.test?subject=Hello",
    "tel:+15551234",
  ]) {
    assert.ok(parseMailExternalURL(raw), raw);
  }
  for (const raw of [
    "javascript:alert(1)",
    "data:text/html,unsafe",
    "file:///tmp/document",
    "https://user:password@example.test/",
    "mailto://example.test/path",
    "tel:",
    "https://example.test/\nforged",
  ]) {
    assert.equal(parseMailExternalURL(raw), null, raw);
  }
});
