// Settings page navigation facts (issue #717, Keel-Weight decomposition).
//
// The open section and group, the device's remembered section and the URL
// authority. The values are derived from the store (`routeSettingsSection`,
// `settingsLandingSection`), which is the single source of truth; no module
// signal duplicates them. Moved out of `screens/settings.tsx` when the page
// became a Weight.
import { Storage } from "nsh";
import { store } from "./store";
import {
  defaultSectionOfGroup,
  isSettingsSection,
  settingsGroupOf,
  type SettingsGroup,
  type SettingsSection,
} from "../screens/settings-nav";

/** The device's remembered section (survives the process). The key keeps its
 * historical value so an existing installation opens where it left off. */
export const SETTINGS_SECTION_STORAGE_KEY = "zcode-settings-last-section";

const isSection = (value: string): value is SettingsSection => isSettingsSection(value);

/** The remembered section fallback (`/settings` home and the device memory). */
const rememberedSection = (): SettingsSection => {
  const landing = store.settingsLandingSection();
  return isSection(landing) ? landing : "models";
};

export const selectSection = (section: SettingsSection) => {
  store.rememberSettingsSection(section);
};

/** Bumped whenever the section moves by hand: a storage read that resolves
 * afterwards must not pull the reader back to the remembered section. */
let storageReadToken = 0;

export const chooseSection = (sectionId: string) => {
  if (!isSection(sectionId)) return;
  storageReadToken += 1;
  selectSection(sectionId);
  store.openSettingsSection(sectionId);
  void Storage.setItem(SETTINGS_SECTION_STORAGE_KEY, sectionId).catch(() => {
    /* a host without storage just forgets the choice */
  });
};

/** A group entry in the settings home or the shell's secondary column: open
 * its first section through the same choose path (store, URL, storage). */
export const openSettingsGroup = (group: SettingsGroup) => {
  chooseSection(defaultSectionOfGroup(group));
};

/** The URL's section when it names one, else null (the settings home). */
export const routeSettingsSection = (): SettingsSection | null => {
  const value = store.routeSettingsSection();
  return value !== null && isSection(value) ? value : null;
};

/** The section body the page frame draws; null renders the home instead.
 * The URL is authoritative; on the home the remembered section is shown. */
export const activeSettingsSection = (): SettingsSection | null => routeSettingsSection();

/** The section the device remembers (home landing). */
export const settingsSection = (): SettingsSection => activeSettingsSection() ?? rememberedSection();

/** The group the shell's secondary column highlights: the open section's
 * group, or the last visited group on the settings home. */
export const settingsGroup = (): SettingsGroup => settingsGroupOf(rememberedSection());

export const activeSettingsGroup = (): SettingsGroup => {
  const section = activeSettingsSection();
  return section !== null ? settingsGroupOf(section) : settingsGroup();
};

/** Read the device's remembered section once per mount. A choice made before
 * the read resolves wins: its token bump makes the late answer stale. */
export async function restoreRememberedSection(): Promise<void> {
  const token = ++storageReadToken;
  let stored: string | null = null;
  try {
    stored = await Storage.getItem(SETTINGS_SECTION_STORAGE_KEY);
  } catch {
    /* a host without storage: no memory to restore */
  }
  if (token !== storageReadToken) return;
  if (stored !== null && isSection(stored)) selectSection(stored);
}
