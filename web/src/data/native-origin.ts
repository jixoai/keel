// Where the Harness API lives for this launch — change keel-native-shell,
// task 4.1.
//
// Three runtimes share this data layer:
//
//   · web page host   `keel serve` serves the page, the API and the event
//                     stream on one origin, so the base stays `""` and every
//                     `KeelHttp.url` is the path itself (same-origin, no CORS).
//   · TUI / tests     an embedding host answers `host.call`; they keep the
//                     relative base they always had.
//   · native shell    the packaged NSH app (`nsh package --target macos`) has
//                     no page and no `web/host.js`, so `host.available()` is
//                     false. Its `fetch` is NSURLSession and only takes
//                     absolute URLs (a path rejects with "unsupported URL
//                     scheme ``"). The launcher exports the kernel origin as
//                     `KEEL_AGENT_URL`, granted by `nsh.json`
//                     `capabilities.process.env`; the documented local
//                     default is `DEFAULT_NATIVE_API_BASE` below.
//
// The launcher's variable is also the native signal: a test or a headless run
// has no `KEEL_AGENT_URL`, so it keeps `""` even though no host answers. A
// browser build can never take the branch either — nsh's wasm runtime reports
// an empty `process.env`, and `platform.os` is `"web"` — so a page whose
// `host.js` failed to load stays same-origin instead of dialling the reader's
// loopback.
import { host, platform } from "nsh";

/** The documented local API origin (`cmd/keel`'s default listen address). */
export const DEFAULT_NATIVE_API_BASE = "http://127.0.0.1:13750";

/** The app-facing environment snapshot, `undefined` without a `process` shim. */
export function processEnv(): Record<string, string> | undefined {
  if (typeof process === "undefined") return undefined;
  try {
    const env = process.env;
    return env && typeof env === "object" ? env : undefined;
  } catch {
    return undefined;
  }
}

/** One absolute `http(s)` base, trailing slashes removed; `""` when the value
 * is not one (a relative value would defeat the point of this module). */
function httpBaseOf(value: string): string {
  const trimmed = value.trim().replace(/\/+$/, "");
  try {
    const url = new URL(trimmed);
    return url.protocol === "http:" || url.protocol === "https:" ? trimmed : "";
  } catch {
    return "";
  }
}

export interface ApiBaseInputs {
  /** `host.available()`: an embedding host answers calls (web page, TUI, test). */
  hostAvailable: boolean;
  /** `platform.os`; `"web"` is a browser page, never a native shell. */
  platformOs: string;
  /** `process.env` when the runtime exposes one. */
  env?: Record<string, string> | undefined;
}

/**
 * The base `KeelHttp` prepends to its paths; `""` means same-origin.
 *
 * Native is "clearly native" only when no host answers, the platform is not
 * the web, and the launcher's variable is readable (the environment names
 * `KEEL_AGENT_URL`). Its value wins; the loopback default covers a present but
 * empty or malformed value. With no such variable — TUI, a test, a headless
 * embed — the base stays relative, exactly as before.
 */
export function resolveApiBase({ hostAvailable, platformOs, env }: ApiBaseInputs): string {
  if (hostAvailable) return "";
  if (platformOs === "web") return "";
  if (!env || !("KEEL_AGENT_URL" in env)) return "";
  const configured = env.KEEL_AGENT_URL;
  return (typeof configured === "string" ? httpBaseOf(configured) : "") || DEFAULT_NATIVE_API_BASE;
}

/** The launch facts the running app exposes. Not user input: a page's query
 * string, `host.params` or a request header never reaches this resolver. */
export function launchInputs(): ApiBaseInputs {
  return {
    hostAvailable: host.available(),
    platformOs: platform.os,
    env: processEnv(),
  };
}

/** The base for the running app. */
export function apiBase(): string {
  return resolveApiBase(launchInputs());
}

/**
 * True when this launch is the packaged NSH native app, not a browser page or
 * an embedding host (`nsh test`, TUI).
 *
 * This is the existing launch-capability signal from `resolveApiBase`, reused
 * rather than a second switch: only the native app has no host module, a
 * desktop platform and the launcher's `KEEL_AGENT_URL` grant (`nsh.json`
 * `capabilities.process.env`). A browser page cannot acquire it — the wasm
 * runtime reports `platform.os === "web"` and no process environment — and a
 * query parameter, `host.params` or a request header is never an input.
 *
 * A native launch whose `KEEL_AGENT_URL` is missing is an unusable launch
 * (there is no address to call); it stays on the web path rather than being
 * guessed native from the platform alone (which would also catch TUI/tests).
 */
export function nativeShellFrom(inputs: ApiBaseInputs): boolean {
  return resolveApiBase(inputs) !== "";
}

/** Is this launch the NSH native app? */
export function isNativeShell(): boolean {
  return nativeShellFrom(launchInputs());
}

/** Fetch credentials mode for a request that still reads a scoped cookie
 * (the `/plugins/` WebView asset probe). API authentication is a bearer header
 * and does not depend on this option. */
export function requestCredentials(base = apiBase()): "same-origin" | "include" {
  return base && platform.os !== "web" ? "include" : "same-origin";
}
