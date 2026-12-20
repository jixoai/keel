// The settings information architecture's pure table (#145/#161).
//
// These cases pin the one mapping every surface reads: six groups, every
// section in exactly one group, the group's first section as its default, and
// the settings-specific pure geometry (the phone one-column band; S2-B moved
// the desktop groups into NativeShell's secondary column, so only the phone
// breakpoint remains a frame concern). A section added without a group, a
// duplicate id, or a group with no section fails here before a screen can draw
// an empty rail.
import { expect, test } from "nsh/test";
import {
  DEFAULT_SETTINGS_SECTION,
  defaultSectionOfGroup,
  isSettingsSection,
  SETTINGS_GROUPS,
  SETTINGS_SECTIONS,
  settingsGroupEntry,
  settingsGroupForPathSegment,
  settingsGroupOf,
  settingsSectionEntry,
  settingsSectionsOfGroup,
  type SettingsGroup,
} from "./settings-nav";
import {
  settingsPhoneLayout,
  SETTINGS_PHONE_MAX_WINDOW_PX,
} from "./settings-frame";

test("settings IA: six groups in rail order", () => {
  expect(SETTINGS_GROUPS.map((group) => group.id)).toEqual([
    "account",
    "models",
    "skills",
    "team",
    "appearance",
    "deployment",
  ]);
  for (const group of SETTINGS_GROUPS) {
    expect(group.labelKey).not.toBe("");
    expect(group.descriptionKey).not.toBe("");
    expect(settingsSectionsOfGroup(group.id).length).toBeGreaterThan(0);
  }
});

test("settings IA: every section belongs to exactly one existing group", () => {
  const ids = SETTINGS_SECTIONS.map((section) => section.id);
  expect(new Set(ids).size).toBe(ids.length);
  for (const section of SETTINGS_SECTIONS) {
    expect(SETTINGS_GROUPS.some((group) => group.id === section.group)).toBe(true);
    expect(settingsGroupOf(section.id)).toBe(section.group);
    expect(settingsSectionsOfGroup(section.group).some((entry) => entry.id === section.id)).toBe(true);
  }
  // The six groups together cover every section: no orphaned page can exist.
  const covered = SETTINGS_GROUPS.flatMap((group) =>
    settingsSectionsOfGroup(group.id).map((section) => section.id),
  );
  expect(covered.sort()).toEqual([...ids].sort());
});

test("settings IA: a group opens on its first section; every id is addressable", () => {
  for (const group of SETTINGS_GROUPS) {
    const first = settingsSectionsOfGroup(group.id)[0];
    expect(defaultSectionOfGroup(group.id)).toBe(first.id);
  }
  expect(DEFAULT_SETTINGS_SECTION).toBe("models");
  for (const section of SETTINGS_SECTIONS) {
    expect(isSettingsSection(section.id)).toBe(true);
    expect(settingsSectionEntry(section.id).labelKey).toBe(section.labelKey);
    expect(settingsGroupForPathSegment(section.id)).toBe(section.group);
  }
  expect(isSettingsSection("no-such-section")).toBe(false);
  expect(settingsGroupForPathSegment("no-such-section")).toBe(null);
  expect(settingsGroupForPathSegment(null)).toBe(null);
});

test("settings IA: the capability page is a read-only deployment section, not a first-level destination", () => {
  const capabilities = settingsSectionEntry("capabilities");
  expect(capabilities.group).toBe("deployment");
  expect(capabilities.permission).toBe("model.read");
  // And the labels the rail prints exist as one entry each.
  for (const group of SETTINGS_GROUPS) {
    expect(settingsGroupEntry(group.id as SettingsGroup).id).toBe(group.id);
  }
});

test("settings layout: phone is one content column; 768+ shares the shell secondary column", () => {
  expect(SETTINGS_PHONE_MAX_WINDOW_PX).toBe(768);
  expect(settingsPhoneLayout(390)).toBe(true);
  expect(settingsPhoneLayout(767)).toBe(true);
  // NativeShell keeps the phone layout only through 767; from 768 its
  // non-mobile layout shows the groups secondary column and this frame draws
  // the section tabs beside it. There is no separate 1280/768 rail branch.
  expect(settingsPhoneLayout(768)).toBe(false);
  expect(settingsPhoneLayout(1024)).toBe(false);
  expect(settingsPhoneLayout(1280)).toBe(false);
});
