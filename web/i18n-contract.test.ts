import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import test from "node:test";

const localeDirectory = new URL("./src/locales/", import.meta.url);
const localeFiles = readdirSync(localeDirectory).filter((name) => name.endsWith(".json"));
const loadLocale = (name: string): Record<string, string> =>
  JSON.parse(readFileSync(new URL(name, localeDirectory), "utf8"));
const placeholders = (text: string): string[] =>
  [...new Set([...text.matchAll(/\{([^{}]+)\}/g)].map((match) => match[1]))].sort();

const english = loadLocale("en-US.json");
const englishKeys = Object.keys(english).sort();

test("所有语言包与英文文案键保持一致", () => {
  for (const file of localeFiles) {
    const messages = loadLocale(file);
    assert.deepEqual(
      Object.keys(messages).sort(),
      englishKeys,
      `${file} has a different set of message keys`,
    );
    assert.ok(
      Object.values(messages).every((message) => message.trim().length > 0),
      `${file} contains an empty translation`,
    );
  }
});

test("已有译文保留与英文一致的插值占位符", () => {
  for (const file of localeFiles) {
    const messages = loadLocale(file);
    for (const [key, translated] of Object.entries(messages)) {
      const source = english[key];
      if (source === undefined) continue;
      assert.deepEqual(
        placeholders(translated),
        placeholders(source),
        `${file}: ${key} has different interpolation placeholders`,
      );
    }
  }
});
