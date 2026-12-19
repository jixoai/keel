// The app's interface language, one source: the settings page writes it and
// the root restores it at boot. NSH owns the mechanism (`nsh/i18n`): the app's
// `locales/` files are bundled, `t` follows the displayed language, and
// `setLocale(null)` goes back to the user's preferred languages.
//
// The stored value is the *preference*, not the resolved tag: "system" must
// keep following the OS when the user's languages change between launches.
import { locale, localeSettings, signal, Storage } from "nsh";
import { availableLocales, setLocale, t } from "nsh/i18n";

export type LocalePreference = "system" | "zh-CN" | "en";

export const LOCALE_STORAGE_KEY = "keel:locale";

const preference = signal<LocalePreference>("system");

/** The preference in force (reactive): system, zh-CN or en. */
export const localePreference = () => preference();

/** The translations tag `t` actually uses for `tag`: `tag` itself or one of
 * its shorter forms, exactly as `nsh/i18n` walks the fallbacks. `""` when none
 * matches — `t` then falls back to English, so the page is English too. */
export function matchedTranslation(tag: string): string {
  const translations = availableLocales();
  for (let current = tag; current; ) {
    if (translations.includes(current)) return current;
    current = current.includes("-") ? current.slice(0, current.lastIndexOf("-")) : "";
  }
  return "";
}

/** The language `t` actually shows, by `nsh/i18n`'s own rule: the first of the
 * user's preferred languages the app has translations for, else `locale()`.
 * `locale()` alone is not that language on the web — it stays the app default
 * while the system's `localeSettings().languages` decide the copy. */
export function shownLocale(): string {
  return localeSettings().languages.find((tag) => matchedTranslation(tag) !== "") ?? locale();
}

/** The tag the page reports for a requested locale: only the translation tag
 * `t` actually lands on decides it. With `en` and `zh-CN` bundled, `zh-CN`
 * (directly or through a shorter form) is `zh-CN`; `zh-TW`, `zh-Hant`, `zh`
 * and `zh-Hans` fall back to English copy, so the page says `en` too. */
export function documentLangFor(tag: string): "zh-CN" | "en" {
  return matchedTranslation(tag) === "zh-CN" ? "zh-CN" : "en";
}

/** The `<html lang>` the app must report now: an explicit preference is
 * matched through the translations; `system` resolves through the same
 * preferred-languages rule `t` uses. */
export function documentLang(): "zh-CN" | "en" {
  const explicit = localePreference();
  return documentLangFor(explicit === "system" ? shownLocale() : explicit);
}

/** Keeps the web page's `<html lang>` on the language in force (screen
 * readers, font shaping and the browser's own language rules). The app root
 * also mounts `<Head lang>` — the web runtime owns the page and rewrites this
 * attribute from it. NSH's typed environment has no DOM and native/TUI hosts
 * have no page, so the write is existence-guarded: only the web host has a
 * `documentElement`, every other host is a no-op. */
export function syncDocumentLang(tag: string = documentLang()) {
  const scope = globalThis as unknown as {
    document?: { documentElement?: { lang?: string } };
  };
  const element = scope.document?.documentElement;
  if (!element) return;
  element.lang = documentLangFor(tag);
}

/** Apply a preference now and remember it for the next launch. A language
 * change must not need a reload: `setLocale` updates every `t` render. */
export function applyLocale(next: LocalePreference) {
  preference.set(next);
  setLocale(next === "system" ? null : next);
  syncDocumentLang(documentLang());
  void Storage.setItem(LOCALE_STORAGE_KEY, next).catch(() => {
    /* a host without storage just forgets the choice */
  });
}

/** Boot: apply the stored preference (system when nothing is stored). When
 * nothing is stored the surface already follows the system locale, so boot
 * leaves it alone; that keeps a test/launch-provided locale in force. */
export async function restoreLocale() {
  let stored: string | null = null;
  try {
    stored = await Storage.getItem(LOCALE_STORAGE_KEY);
  } catch {
    /* a host without storage: the system preference stands */
  }
  if (stored !== "zh-CN" && stored !== "en" && stored !== "system") {
    preference.set("system");
    syncDocumentLang(documentLang());
    return;
  }
  preference.set(stored);
  setLocale(stored === "system" ? null : stored);
  syncDocumentLang(documentLang());
}

/** A count-phrased key with English singular support: the caller passes the
 * plural key and its `.one` sibling (`status.tools.value` /
 * `status.tools.valueOne`). Chinese translations are identical in both keys;
 * English uses the singular only at exactly one. */
export function tCount(key: string, oneKey: string, count: number, vars: Record<string, unknown> = {}): string {
  const translate = t as unknown as (key: string, options?: Record<string, unknown>) => string;
  return translate(count === 1 ? oneKey : key, { ...vars, count });
}
