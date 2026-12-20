// Shared selectors for tests that drive the product shell through the pinned
// Solid Glass `NativeShell` (S2-A #528).
//
// NativeShell's nav rows expose no per-row testIDs: they carry the localized
// item title as accessibilityLabel/visible text. Tests therefore address the
// stable sg container IDs (`native-sidebar`, `native-mobile-nav`,
// `native-more-panel`) plus the localized labels from the one nav table.
import { t } from "nsh/i18n";

export type PrimaryNavTestId = "workspace" | "board" | "teams" | "settings";

export type ShellTestView = {
  shows(selector: string): boolean;
  press(selector: string): Promise<void>;
  waitFor(selector: string, options?: { timeout?: number }): Promise<void>;
};

export const primaryNavLabel = (id: PrimaryNavTestId): string => {
  switch (id) {
    case "workspace": return t("shell.chapter.workspace");
    case "board": return t("shell.chapter.board");
    case "teams": return t("shell.chapter.teams");
    case "settings": return t("shell.settings");
  }
};

export const sidebarItem = (id: PrimaryNavTestId): string =>
  `id:native-sidebar >> label:${primaryNavLabel(id)}`;

export const mobileItem = (id: PrimaryNavTestId): string =>
  `id:native-mobile-nav >> label:${primaryNavLabel(id)}`;

export const morePanelItem = (id: PrimaryNavTestId): string =>
  `id:native-more-panel >> label:${primaryNavLabel(id)}`;

export const moreButton = (): string => `id:native-mobile-nav >> label:${t("shell.native.more")}`;

export function phoneShell(view: ShellTestView): boolean {
  return view.shows("id:native-mobile-nav");
}

export async function openMoreSheet(view: ShellTestView): Promise<void> {
  await view.press(moreButton());
  await view.waitFor("id:native-more-panel");
}

export async function openPrimaryNav(view: ShellTestView, id: Exclude<PrimaryNavTestId, "settings">): Promise<void> {
  await view.press(phoneShell(view) ? mobileItem(id) : sidebarItem(id));
}

export async function openSettings(view: ShellTestView): Promise<void> {
  if (phoneShell(view)) {
    await openMoreSheet(view);
    await view.press(morePanelItem("settings"));
  } else {
    await view.press(sidebarItem("settings"));
  }
  await view.waitFor("id:settings-page");
}
