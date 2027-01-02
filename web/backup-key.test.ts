import assert from "node:assert/strict";
import test from "node:test";

import { formatBackupKeyRecord, generateBackupKey } from "./src/backupKey.ts";

test("生成的备份密钥足够长且使用 URL 安全字符", () => {
  const first = generateBackupKey();
  const second = generateBackupKey();

  assert.match(first, /^[A-Za-z0-9_-]{32}$/);
  assert.match(second, /^[A-Za-z0-9_-]{32}$/);
  assert.notEqual(first, second);
});

test("备份密钥文本使用内容、网址和密钥模板", () => {
  const text = formatBackupKeyRecord({
    contentLabel: "内容",
    content: "OpenMailX 定时备份加密密钥",
    urlLabel: "网址",
    url: "http://127.0.0.1:8787",
    keyLabel: "密钥",
    key: "generated-key",
  });

  assert.equal(
    text,
    [
      "内容: OpenMailX 定时备份加密密钥",
      "网址: http://127.0.0.1:8787",
      "密钥: generated-key",
      "",
    ].join("\n"),
  );
});
