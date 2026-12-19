// English singular forms for count-phrased chrome (issue #228 P2); the page's
// `<html lang>` follows the language in force (issue #506).
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import {
  applyLocale,
  documentLang,
  documentLangFor,
  matchedTranslation,
  syncDocumentLang,
  tCount,
} from "./locale";

type PageScope = { document?: { documentElement: { lang: string } } };

function pageLang(): string {
  return (globalThis as unknown as PageScope).document?.documentElement.lang ?? "";
}

test("tCount: English uses the singular at exactly one", () => {
  setLocale("en");
  try {
    expect(tCount("status.tools.value", "status.tools.valueOne", 1)).toBe("1 call");
    expect(tCount("status.tools.value", "status.tools.valueOne", 2)).toBe("2 calls");
    expect(tCount("deliverable.count", "deliverable.countOne", 1)).toBe("1 file");
    expect(tCount("deliverable.count", "deliverable.countOne", 3)).toBe("3 files");
    expect(tCount("work.bots.groupCount", "work.bots.groupCountOne", 1)).toBe("1 item");
    expect(tCount("composer.queueCount", "composer.queueCountOne", 1)).toBe("1 item");
    expect(tCount("composer.queueCountA11y", "composer.queueCountA11yOne", 1)).toBe("Queued: 1 item");
  } finally {
    setLocale("zh-CN");
  }
});

test("tCount: Chinese keeps one count phrase for both numbers", () => {
  setLocale("zh-CN");
  expect(tCount("status.tools.value", "status.tools.valueOne", 1)).toBe("1 次");
  expect(tCount("status.tools.value", "status.tools.valueOne", 2)).toBe("2 次");
  expect(tCount("deliverable.count", "deliverable.countOne", 1)).toBe("1 个文件");
  expect(tCount("work.bots.groupCount", "work.bots.groupCountOne", 1)).toBe("1 条");
});

test("matchedTranslation: the tag t's fallbacks actually land on", () => {
  expect(matchedTranslation("zh-CN")).toBe("zh-CN");
  expect(matchedTranslation("en-US")).toBe("en");
  expect(matchedTranslation("en")).toBe("en");
  // Only zh-CN is bundled: the other Chinese tags find no table.
  expect(matchedTranslation("zh-TW")).toBe("");
  expect(matchedTranslation("zh-Hant")).toBe("");
  expect(matchedTranslation("zh")).toBe("");
  expect(matchedTranslation("zh-Hans-CN")).toBe("");
});

test("documentLangFor: only a matched zh-CN table reports zh-CN", () => {
  expect(documentLangFor("zh-CN")).toBe("zh-CN");
  expect(documentLangFor("zh-TW")).toBe("en");
  expect(documentLangFor("zh-Hant")).toBe("en");
  expect(documentLangFor("zh")).toBe("en");
  expect(documentLangFor("zh-Hans")).toBe("en");
  expect(documentLangFor("zh-Hans-CN")).toBe("en");
  expect(documentLangFor("en")).toBe("en");
  expect(documentLangFor("en-GB")).toBe("en");
  expect(documentLangFor("de-DE")).toBe("en");
});

test("shownLocale: the first preferred language with entries, else locale()", async () => {
  const probe = async (locale: string, languages: string[]) => {
    const app = await open("./locale.harness.tsx", { locale, localeSettings: { languages } });
    return app.texts();
  };
  const cases = [
    // zh-Hant has no table, so the next preference wins and the copy is English.
    { languages: ["zh-Hant", "en-US"], shown: "en-US", lang: "en", matched: "en" },
    // de-DE has no table; zh-CN does.
    { languages: ["de-DE", "zh-CN"], shown: "zh-CN", lang: "zh-CN", matched: "zh-CN" },
    // No preference has a table: the surface falls back to locale().
    { languages: ["zh-TW"], shown: "en-US", lang: "en", matched: "en" },
  ];
  for (const item of cases) {
    const texts = await probe("en-US", item.languages);
    expect(texts).toContain(`shown=${item.shown}`);
    expect(texts).toContain(`lang=${item.lang}`);
    expect(texts).toContain(`matched=${item.matched}`);
  }
});

test("documentLang: explicit preferences follow the matched translation", () => {
  try {
    applyLocale("zh-CN");
    expect(documentLang()).toBe("zh-CN");
    applyLocale("en");
    expect(documentLang()).toBe("en");
  } finally {
    applyLocale("system");
  }
});

test("applyLocale keeps the page's <html lang> on the language in force", () => {
  // A web run has a real page; headless and TUI runs have none, so install a
  // stand-in and prove the same write. Both targets execute this case.
  const scope = globalThis as unknown as PageScope;
  const ownsPage = !scope.document?.documentElement;
  if (ownsPage) scope.document = { documentElement: { lang: "" } };
  try {
    applyLocale("zh-CN");
    expect(pageLang()).toBe("zh-CN");
    applyLocale("en");
    expect(pageLang()).toBe("en");
  } finally {
    applyLocale("system");
    if (ownsPage) delete scope.document;
  }
});

test("syncDocumentLang is a no-op where the host has no page", () => {
  // A web run has a real page (proved above); headless and TUI runs have none,
  // and the write must not throw there.
  if ((globalThis as unknown as PageScope).document?.documentElement) return;
  expect(() => syncDocumentLang("zh-CN")).not.toThrow();
});
