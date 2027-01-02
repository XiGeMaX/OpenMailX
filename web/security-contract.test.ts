import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const read = (name: string) => readFileSync(new URL(`./${name}`, import.meta.url), "utf8");

test("PWA 路由回退不会拦截 OAuth 后端回调", () => {
  const config = read("vite.config.ts");
  const denylist = config.slice(
    config.indexOf("navigateFallbackDenylist:"),
    config.indexOf("runtimeCaching:"),
  );
  assert.match(denylist, /\/\^\\\/oauth\\\/callback/);
});

test("桌面端邮件正文链接经过受控外链桥", () => {
  const mailView = read("src/components/MailView.vue");
  assert.match(mailView, /handleRichMailLinkClick/);
  assert.match(mailView, /openMailExternalURL\(href\)/);
  assert.match(mailView, /@click="handleRichMailLinkClick"/);
  const api = read("src/api.ts");
  assert.match(api, /OpenMailExternalURL\?\(url: string\)/);
});
