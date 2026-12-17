// The app's interface language, one source: the settings page writes it and
// the root restores it at boot. NSH owns the mechanism (`nsh/i18n`): the app's
// `locales/` files are bundled, `t` follows the displayed language, and
// `setLocale(null)` goes back to the user's preferred languages.
//
// The stored value is the *preference*, not the resolved tag: "system" must
// keep following the OS when the user's languages change between launches.
import { signal, Storage } from "nsh";
import { setLocale, t } from "nsh/i18n";

export type LocalePreference = "system" | "zh-CN" | "en";

export const LOCALE_STORAGE_KEY = "keel:locale";

const preference = signal<LocalePreference>("system");

/** The preference in force (reactive): system, zh-CN or en. */
export const localePreference = () => preference();

/** Apply a preference now and remember it for the next launch. A language
 * change must not need a reload: `setLocale` updates every `t` render. */
export function applyLocale(next: LocalePreference) {
  preference.set(next);
  setLocale(next === "system" ? null : next);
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
    return;
  }
  preference.set(stored);
  setLocale(stored === "system" ? null : stored);
}

/** A count-phrased key with English singular support: the caller passes the
 * plural key and its `.one` sibling (`status.tools.value` /
 * `status.tools.valueOne`). Chinese translations are identical in both keys;
 * English uses the singular only at exactly one. */
export function tCount(key: string, oneKey: string, count: number, vars: Record<string, unknown> = {}): string {
  const translate = t as unknown as (key: string, options?: Record<string, unknown>) => string;
  return translate(count === 1 ? oneKey : key, { ...vars, count });
}
