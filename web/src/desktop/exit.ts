// The product exit: the tray "Quit Keel" must end the whole product, not only
// the window — change keel-desktop-exit (issue #75).
//
// The packaged app is two processes: the Go host (`keel start`) owns the
// server, storage and worker; this NSH client is its child and draws the
// window and the tray. Quitting the child used to leave the host running with
// no window: a listener, a worker and port 13750 that never went away.
//
// The fix is an explicit request before quitting. The launcher exports a
// per-launch capability (`KEEL_DESKTOP_EXIT_TOKEN`, granted by `nsh.json`
// `capabilities.process.env`); the client presents it on
// `POST /v1/runtime/shutdown`, the host starts its ordered teardown and
// answers 202. The client then quits. The request is bounded: a host that is
// already gone (or a developer run with no host at all) must not leave the app
// hanging on a dead socket. The host also watches this process, so an exit that
// raced the request is still noticed — the request is the fast path, not the
// only path.
import { Application } from "nsh/desktop";
import { host, platform } from "nsh";
import { processEnv, resolveApiBase } from "../data/native-origin";

/** The launcher's per-launch exit capability. Granted in `nsh.json`. */
export const EXIT_TOKEN_ENV = "KEEL_DESKTOP_EXIT_TOKEN";

/** The header the host verifies (internal/httpapi/desktop.go). Pinned here as
 * the client half of one wire contract. */
export const EXIT_TOKEN_HEADER = "X-Keel-Desktop-Token";

/** How long the client waits for the host's 202 before quitting anyway. The
 * host answers before it starts the teardown, so this only bounds a dead or
 * unreachable host; the exit must never feel like a hang. */
export const EXIT_REQUEST_TIMEOUT_MS = 1500;

export interface DesktopExitPlan {
  /** Absolute origin of the host that owns this launch. */
  base: string;
  /** Per-launch capability from the launcher's environment. */
  token: string;
  url: string;
}

export interface DesktopExitInputs {
  /** `host.available()`: an embedding host answers calls (web page, TUI). */
  hostAvailable: boolean;
  /** `platform.os`; a browser page can never take this branch. */
  platformOs: string;
  /** `process.env` when the runtime exposes one. */
  env?: Record<string, string> | undefined;
}

/** The host-exit request this launch can make, or null when there is none
 * (a browser page, a TUI, a hostless developer run). It is pure so the shape
 * is testable without a desktop. */
export function desktopExitPlan(inputs: DesktopExitInputs): DesktopExitPlan | null {
  if (inputs.hostAvailable || inputs.platformOs === "web") return null;
  const env = inputs.env;
  if (!env) return null;
  const token = (env[EXIT_TOKEN_ENV] ?? "").trim();
  if (!token) return null;
  const base = resolveApiBase(inputs);
  if (!base) return null;
  return { base, token, url: `${base}/v1/runtime/shutdown` };
}

/** The plan for the running app. */
export function desktopExit(): DesktopExitPlan | null {
  return desktopExitPlan({
    hostAvailable: host.available(),
    platformOs: platform.os,
    env: processEnv(),
  });
}

export type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;

/** Ask the host to exit. Resolves true only for the host's 202; every other
 * outcome (no plan, network error, non-202, timeout) is false and the caller
 * still quits. Never throws: the quit path has no one to catch it. */
export async function requestDesktopExit(
  plan: DesktopExitPlan | null,
  fetchImpl: FetchLike = (input, init) => fetch(input, init),
  timeoutMs = EXIT_REQUEST_TIMEOUT_MS,
): Promise<boolean> {
  if (!plan) return false;
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const response = await fetchImpl(plan.url, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        [EXIT_TOKEN_HEADER]: plan.token,
      },
      body: "{}",
      signal: controller.signal,
    });
    return response.status === 202;
  } catch {
    // A host already gone is the common failure here; the host's own child
    // watch is the backstop.
    return false;
  } finally {
    clearTimeout(timer);
  }
}

/** One quit: ask the host (bounded by requestDesktopExit), then quit whatever
 * the answer was. A failed or unanswered request is not a reason to keep a
 * window with no server behind it — the host's own child watch is the backstop.
 * The seams are injectable so the quit ordering is testable without a live
 * desktop runtime. */
export function quitAfterHostRequest(
  plan: DesktopExitPlan | null,
  deps: {
    request?: (plan: DesktopExitPlan | null) => Promise<boolean>;
    quit?: () => void;
  } = {},
): Promise<boolean> {
  const request = deps.request ?? requestDesktopExit;
  const quit = deps.quit ?? (() => Application.quit());
  return request(plan).then((answered) => {
    quit();
    return answered;
  });
}

/** Install the tray-quit protocol: the Quit item, the quit key and the Dock's
 * Quit reach the listener (NSH's explicit quit mode), the host is asked to
 * exit, and then the app quits. The tray interaction itself is unchanged, and
 * a repeated request while the first is in flight shares it (NSH's own
 * pending-request rule). */
export function installDesktopExit(): () => void {
  const plan = desktopExit();
  if (!plan) return () => {};
  let pending: Promise<void> | null = null;
  const offQuit = Application.on("quitRequest", () => {
    if (!pending) {
      // The host was asked (or could not be reached): the window goes away
      // either way. A failed request is not a reason to keep a window with no
      // server behind it — the host's own child watch is the backstop.
      pending = quitAfterHostRequest(plan).then(() => undefined);
    }
  });
  return offQuit;
}
