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

/** The base for the running app. */
export function apiBase(): string {
  return resolveApiBase({
    hostAvailable: host.available(),
    platformOs: platform.os,
    env: processEnv(),
  });
}

/** Fetch credentials mode for an API base.
 *
 * A native shell's document origin is the NSH bundle, not the loopback API:
 * `same-origin` would drop both auth cookies on every request, and the server
 * answers CSRF 403 on the first write. `include` is what the native runtime
 * needs; a browser page with a relative base keeps the same-origin default.
 */
export function requestCredentials(base = apiBase()): "same-origin" | "include" {
  return base && platform.os !== "web" ? "include" : "same-origin";
}
