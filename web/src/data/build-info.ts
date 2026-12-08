// The build facts the About page reports.
//
// Product version:
//   · `appInfo().version` — the bundle's own metadata (`web/nsh.json`), read by
//     nsh on every host (web, TUI, native). It is the version the app was
//     packaged as, so a release build never needs a placeholder.
//   · `globalThis.__KEEL_VERSION__` — the same version injected into the page
//     by `scripts/inject-web-version.mjs` from `cmd/keel/main.go` (the version
//     `keel version` reports). The packaging step fails on drift, and the
//     injected value also covers a page whose bundle metadata is missing.
//
// NSH toolchain version:
//   · `globalThis.__KEEL_NSH_VERSION__` — the actual `nsh --version` that
//     produced the bundle, injected at packaging time. There is no runtime API
//     for the toolchain, so a build without the injected fact says so instead
//     of claiming "nightly".
//   · A development launch may carry `host.params.build` under
//     `host.params.fixture` (the TUI test plays a packaged page this way: the
//     terminal host has no index.html to inject).
//
// Readers are lazy: a packaged page sets the globals before any module runs,
// and the fixture launch carries the toolchain fact for the TUI test.
import { appInfo, host } from "nsh";

interface BuildGlobals {
  __KEEL_VERSION__?: unknown;
  __KEEL_NSH_VERSION__?: unknown;
}

interface BuildParams {
  fixture?: unknown;
  build?: { version?: unknown; nsh?: unknown };
}

const globals = globalThis as BuildGlobals;

const asText = (value: unknown): string => (typeof value === "string" ? value.trim() : "");

const fixtureBuild = (): { version: string; nsh: string } => {
  const params = host.params as BuildParams | undefined;
  if (params?.fixture !== true) return { version: "", nsh: "" };
  return { version: asText(params.build?.version), nsh: asText(params.build?.nsh) };
};

/** The version the app was packaged as (`web/nsh.json`), or "" when the host
 * reports none. Never a placeholder: a wrong number is worse than "—". */
export const bundleVersion = (): string => asText(appInfo().version);

/** The injected product version, or "" when the page (and its launch
 * parameters) carries none. */
export const injectedVersion = (): string => asText(globals.__KEEL_VERSION__) || fixtureBuild().version;

/** The injected NSH toolchain version, or "" when the page (and its launch
 * parameters) carries none. */
export const injectedNshVersion = (): string =>
  asText(globals.__KEEL_NSH_VERSION__) || fixtureBuild().nsh;

/** The About version row: the host's answer, then the bundle's own version,
 * then the injected page fact, then "—". A build without any of them must not
 * invent a version. */
export function versionLabel(hostVersion: unknown, bundle: string, injected: string): string {
  return asText(hostVersion) || bundle || injected || "—";
}

/** The About build badge: the real `NSH <toolchain>` or an honest "not
 * injected" for a build whose packaging step did not write the fact. */
export function buildLabel(nshVersion: unknown): string {
  const version = asText(nshVersion);
  return version ? `NSH ${version}` : "构建信息未注入";
}
