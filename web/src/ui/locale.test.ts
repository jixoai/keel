// English singular forms for count-phrased chrome (issue #228 P2); the page's
// `<html lang>` follows the language in force (issue #506).
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { applyLocale, documentLang, documentLangFor, syncDocumentLang, tCount } from "./locale";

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

test("documentLangFor: every Chinese tag names zh-CN, the rest en", () => {
  expect(documentLangFor("zh-CN")).toBe("zh-CN");
  expect(documentLangFor("zh-Hant")).toBe("zh-CN");
  expect(documentLangFor("zh-Hans-CN")).toBe("zh-CN");
  expect(documentLangFor("en")).toBe("en");
  expect(documentLangFor("en-GB")).toBe("en");
  expect(documentLangFor("de-DE")).toBe("en");
});

test("documentLang: an explicit preference is the tag, system resolves like t", () => {
  try {
    applyLocale("zh-CN");
    expect(documentLang()).toBe("zh-CN");
    applyLocale("en");
    expect(documentLang()).toBe("en");
    applyLocale("system");
    // `system` follows whatever language the surface resolves (the earlier
    // cases in this file pin the headless locale); it must be a shipped tag.
    expect(["en", "zh-CN"]).toContain(documentLang());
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
