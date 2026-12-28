// TUI harness · settings route-entry deep link (#672).
//
// The real App root, mounted with the development fixture, with the store's
// route already at `/settings/<section>` before the first render — the same
// state the app's `keel.route` boot applies for a `/settings/secrets`
// deep link (the URL table itself is pinned by `src/data/route.test.ts`).
// The harness mounts the real App so the route's section and the tree are the
// product's own, not a section in isolation.
import { host, mount } from "nsh";
import { setLocale } from "nsh/i18n";
import { store } from "../data/store";

const globals = globalThis as typeof globalThis & {
  __KEEL_APP_EMBEDDED__?: boolean;
  location?: { search?: string };
};
globals.__KEEL_APP_EMBEDDED__ = true;
try {
  globals.location = { search: "?fixture=1" };
} catch {
  // A frozen global still leaves the fixture flag to `host.params.fixture`.
}
setLocale("zh-CN");
const section = typeof host.params?.section === "string" ? host.params.section : "secrets";
const { App } = await import("../../App");
// Route entry before the app renders: `openSettingsSection` sets the same
// route state a `/settings/<section>` deep link's boot read does.
store.openSettingsSection(section);
mount(App);
