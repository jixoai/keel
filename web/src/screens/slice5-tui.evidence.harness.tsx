// TUI evidence entry (change keel-ui-overhaul-slice5): the real App root with
// the development fixture, mounted by a harness because `nsh test`'s app-entry
// mode cannot pass host launch parameters. The product entry still mounts
// itself; this file only sets the same `?fixture=1` search the browser uses
// before importing App, so every screenshot is the real shell + real screens.
import { mount } from "nsh";

const globals = globalThis as typeof globalThis & {
  __KEEL_APP_EMBEDDED__?: boolean;
  location?: { search?: string };
};
globals.__KEEL_APP_EMBEDDED__ = true;
try {
  globals.location = { search: "?fixture=1" };
} catch {
  // A frozen global still leaves the fixture flag to the host params; the
  // product screens below are identical either way.
}
const { App } = await import("../../App");
mount(App);
