// How the native test files tell a real macOS native target from a TUI or
// headless run (issue #207).
//
// nsh 0.11.0 does NOT expose `nsh test --target` to the test file: the file
// always executes in the headless engine (`platform.os === "ios"`,
// `host.available() === false`) and `nsh/test` exports no target. The app the
// file opens does expose target facts, though: `platform.idiom` is
// `"desktop"` on AppKit and `"terminal"` on the in-memory TUI, and
// `app.windowIds()` is `["main"]` on AppKit, `[]` on TUI, and throws
// headless. We probe those facts once per native test file.
import { open } from "nsh/test";

export interface NativeTarget {
  /** `platform.os` of the opened app (`"macos"`, `"web"`, `"ios"`, …). */
  os: string;
  /** `platform.idiom` (`"desktop"`, `"terminal"`, `"phone"`, …). */
  idiom: string;
  /** Native window ids; empty on TUI, unavailable headless. */
  windowIds: string[];
  /** The `nsh test --target macos` desktop host. */
  macos: boolean;
  /** A real native window exists; required before writing evidence. */
  nativeWindow: boolean;
}

interface ProbeFacts {
  os?: string;
  idiom?: string;
}

/** Open the tiny probe harness and read the target facts the test file itself
 * cannot see. Throws when the probe cannot report, so a broken probe fails the
 * test file instead of silently turning a macOS run into a skipped green. */
export async function probeNativeTarget(): Promise<NativeTarget> {
  const app = await open("./native-target-probe.harness.tsx");
  await app.waitFor("id:native-target-probe");

  // Fail closed: a probe that cannot report its platform must not silently
  // turn a macOS run into a skipped/0-passed green.
  const facts = JSON.parse(app.texts().join("\n")) as ProbeFacts;
  if (typeof facts.os !== "string" || typeof facts.idiom !== "string") {
    throw new Error("native target probe did not report platform facts");
  }
  let windowIds: string[] = [];
  try {
    windowIds = app.windowIds();
  } catch {
    // Headless has no windows of its own.
  }

  const os = facts.os;
  const idiom = facts.idiom;
  const macos = os === "macos" && idiom === "desktop";
  return { os, idiom, windowIds, macos, nativeWindow: macos && windowIds.length > 0 };
}

/** Write archived native evidence only from the real macOS native target. The
 * native suite is already target-gated; this is the second lock on the
 * screenshot call itself, so a TUI run can never dirty the archive. */
export async function writeNativeEvidence(
  app: { screenshot(path: string): Promise<unknown> },
  path: string,
  target: NativeTarget,
): Promise<void> {
  if (!target.macos || !target.nativeWindow) {
    throw new Error(`refusing to write native evidence outside the macOS native target: ${path}`);
  }
  await app.screenshot(path);
}
